package buyermcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/asinha07/acrp/pkg/client"
	"github.com/asinha07/acrp/pkg/refmerchant"
)

// session runs the MCP server over pipes, like a real stdio client would.
type session struct {
	t   *testing.T
	in  *io.PipeWriter
	out *bufio.Scanner
	id  int
}

func start(t *testing.T) *session {
	t.Helper()
	m, err := refmerchant.New(refmerchant.Options{Sandbox: true, Clock: refmerchant.NewFakeClock(time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)), Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	c := client.New(srv.URL, refmerchant.TokenAlice)
	c.HTTP = srv.Client()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = New(c).Serve(ctx, inR, outW); outW.Close() }()
	t.Cleanup(func() { cancel(); inW.Close() })
	return &session{t: t, in: inW, out: bufio.NewScanner(outR)}
}

func (s *session) send(method string, params any) map[string]any {
	s.t.Helper()
	s.id++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": s.id, "method": method, "params": params})
	if _, err := s.in.Write(append(b, '\n')); err != nil {
		s.t.Fatal(err)
	}
	if !s.out.Scan() {
		s.t.Fatal("no response")
	}
	var resp map[string]any
	if err := json.Unmarshal(s.out.Bytes(), &resp); err != nil {
		s.t.Fatal(err)
	}
	if resp["id"].(float64) != float64(s.id) {
		s.t.Fatalf("response id %v, want %d", resp["id"], s.id)
	}
	return resp
}

func (s *session) call(tool string, args any) (text string, structured map[string]any, isErr bool) {
	s.t.Helper()
	resp := s.send("tools/call", map[string]any{"name": tool, "arguments": args})
	if resp["error"] != nil {
		s.t.Fatalf("%s: protocol error %v", tool, resp["error"])
	}
	res := resp["result"].(map[string]any)
	text = res["content"].([]any)[0].(map[string]any)["text"].(string)
	structured, _ = res["structuredContent"].(map[string]any)
	return text, structured, res["isError"].(bool)
}

func TestHandshakeAndTools(t *testing.T) {
	s := start(t)
	init := s.send("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	r := init["result"].(map[string]any)
	if r["protocolVersion"] != "2025-06-18" || r["serverInfo"].(map[string]any)["name"] != "acrp" || r["instructions"] == "" {
		t.Fatalf("initialize: %v", r)
	}
	// A notification gets no response; the next request still lines up.
	_, _ = s.in.Write([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"))
	tools := s.send("tools/list", map[string]any{})["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 9 {
		t.Fatalf("%d tools", len(tools))
	}
	for _, x := range tools {
		tool := x.(map[string]any)
		if tool["inputSchema"].(map[string]any)["type"] != "object" || tool["description"] == "" {
			t.Fatalf("tool %v is missing a schema or description", tool["name"])
		}
	}
	if e := s.send("nope/method", nil)["error"]; e == nil {
		t.Fatal("unknown method should be an error")
	}
	if e := s.send("tools/call", map[string]any{"name": "no_such_tool"})["error"]; e == nil {
		t.Fatal("unknown tool should be a protocol error")
	}
}

func TestSubstitutionToRefund(t *testing.T) {
	s := start(t)
	text, _, isErr := s.call("acrp_merchant_info", map[string]any{})
	if isErr || !strings.Contains(text, "sandbox") {
		t.Fatalf("info: %s", text)
	}
	text, st, isErr := s.call("acrp_check_order", map[string]any{"order_id": "ord_subst"})
	if isErr || !strings.Contains(text, "unapproved_alternate") || !strings.Contains(text, "brand_changed") || !strings.Contains(text, "for l2") {
		t.Fatalf("check: %s", text)
	}
	if n := len(st["breaches"].([]any)); n != 2 {
		t.Fatalf("%d breaches", n)
	}
	text, st, isErr = s.call("resolution_open", map[string]any{
		"order_id": "ord_subst", "reason_code": "substitution_out_of_tolerance", "lines": []map[string]any{{"line_id": "l2", "quantity": 1}},
	})
	if isErr || st["state"] != "offered" || !strings.Contains(text, "full refund of INR 350.00") {
		t.Fatalf("open: %s", text)
	}
	offer := st["offer"].(map[string]any)["offer_id"]
	text, st, isErr = s.call("resolution_accept", map[string]any{"resolution_id": st["id"], "offer_id": offer})
	if isErr || st["state"] != "settled" || !strings.Contains(text, "reference test_rfnd_res_1") {
		t.Fatalf("accept: %s", text)
	}
}

func TestRefusalsAreReadable(t *testing.T) {
	s := start(t)
	text, _, isErr := s.call("resolution_open", map[string]any{
		"order_id": "ord_old", "reason_code": "missing_item", "lines": []map[string]any{{"line_id": "l1", "quantity": 1}},
	})
	if !isErr || !strings.Contains(text, "outside_window") || !strings.Contains(text, "too late") {
		t.Fatalf("outside window: %s", text)
	}
	text, _, isErr = s.call("resolution_get", map[string]any{"resolution_id": "res_1", "typo": true})
	if !isErr || !strings.Contains(text, "invalid arguments") {
		t.Fatalf("unknown argument should be reported: %s", text)
	}
	text, _, isErr = s.call("acrp_check_order", map[string]any{"order_id": "ord_bob"})
	if !isErr || !strings.Contains(text, "not_found") {
		t.Fatalf("other buyer's order: %s", text)
	}
}
