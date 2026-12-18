package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func run(t *testing.T, s *Server, lines ...string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := s.Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var res []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad line %q", l)
		}
		res = append(res, m)
	}
	return res
}

func TestProtocol(t *testing.T) {
	s := &Server{Name: "t", Version: "1", Tools: []Tool{{
		Name: "echo", Description: "echo", InputSchema: map[string]any{"type": "object"},
		Handler: func(_ context.Context, args json.RawMessage) (*Result, error) {
			var a struct {
				X string `json:"x"`
			}
			if err := Decode(args, &a); err != nil {
				return nil, err
			}
			return &Result{Text: a.X, Structured: map[string]any{"x": a.X}}, nil
		},
	}}}
	res := run(t, s,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`,
		`not json`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":"a","method":"tools/call","params":{"name":"echo","arguments":{"x":"hi"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"y":1}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"ping"}`,
	)
	if len(res) != 5 {
		t.Fatalf("%d responses, want 5 (the notification gets none)", len(res))
	}
	if v := res[0]["result"].(map[string]any)["protocolVersion"]; v != SupportedVersions[0] {
		t.Fatalf("unknown version should get our newest, got %v", v)
	}
	if res[1]["error"].(map[string]any)["code"].(float64) != codeParse {
		t.Fatal("parse error")
	}
	call := res[2]["result"].(map[string]any)
	if res[2]["id"] != "a" || call["isError"] != false || call["structuredContent"].(map[string]any)["x"] != "hi" {
		t.Fatalf("call: %v", res[2])
	}
	if bad := res[3]["result"].(map[string]any); bad["isError"] != true {
		t.Fatalf("unknown argument should be a tool error: %v", bad)
	}
	if res[4]["error"] != nil {
		t.Fatal("ping")
	}
}
