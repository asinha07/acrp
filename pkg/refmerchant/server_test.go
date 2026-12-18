package refmerchant

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/asinha07/acrp/pkg/httpsig"
)

func newSandbox(t *testing.T) *httptest.Server {
	t.Helper()
	m, err := New(Options{Sandbox: true, Clock: NewFakeClock(time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)), Logger: log.New(io.Discard, "", 0)})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return srv
}

func call(t *testing.T, srv *httptest.Server, method, path, token string, body any) (int, map[string]any, http.Header) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, srv.URL+path, rd)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, resp.Header
}

func TestWebhooksAreSignedAndVerifiable(t *testing.T) {
	srv := newSandbox(t)
	_, prof, _ := call(t, srv, http.MethodGet, "/.well-known/ucp", "", nil)
	raw, _ := json.Marshal(prof["signing_keys"])
	var keys []httpsig.JWK
	if err := json.Unmarshal(raw, &keys); err != nil || len(keys) != 1 {
		t.Fatalf("signing_keys: %v %v", keys, err)
	}

	var mu sync.Mutex
	var types []string
	var verifyErr error
	var hookURL string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if err := httpsig.Verify(r, body, hookURL, keys, time.Now(), 5*time.Minute); err != nil && verifyErr == nil {
			verifyErr = err
		}
		var ev Event
		_ = json.Unmarshal(body, &ev)
		types = append(types, ev.Type)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	hookURL = hook.URL + "/acrp"

	if st, _, _ := call(t, srv, http.MethodPost, "/_sandbox/webhooks", "", map[string]string{"url": hookURL}); st != 200 {
		t.Fatalf("register webhook: %d", st)
	}
	st, c, _ := call(t, srv, http.MethodPost, "/resolutions", TokenAlice, map[string]any{
		"order_id": "ord_missing", "reason_code": "missing_item", "lines": []map[string]any{{"line_id": "l2", "quantity": 1}},
	})
	if st != 201 {
		t.Fatalf("open: %d %v", st, c)
	}
	offer := c["offer"].(map[string]any)["offer_id"]
	if st, _, _ := call(t, srv, http.MethodPost, "/resolutions/"+c["id"].(string)+"/accept", TokenAlice, map[string]any{"offer_id": offer}); st != 200 {
		t.Fatalf("accept: %d", st)
	}
	mu.Lock()
	defer mu.Unlock()
	if verifyErr != nil {
		t.Fatalf("webhook signature: %v", verifyErr)
	}
	want := "resolution.requested resolution.offered resolution.accepted resolution.settled"
	if strings.Join(types, " ") != want {
		t.Fatalf("events %v", types)
	}
}

func TestUnauthenticatedHasChallenge(t *testing.T) {
	srv := newSandbox(t)
	st, body, h := call(t, srv, http.MethodGet, "/resolutions/res_1", "nope", nil)
	if st != 401 || body["code"] != "unauthenticated" || h.Get("WWW-Authenticate") != `Bearer realm="ucp"` {
		t.Fatalf("got %d %v %q", st, body, h.Get("WWW-Authenticate"))
	}
}

func TestSandboxDecideDrivesEveryStep(t *testing.T) {
	srv := newSandbox(t)
	call(t, srv, http.MethodPost, "/_sandbox/reset", "", map[string]any{"auto_decide": false})
	_, c, _ := call(t, srv, http.MethodPost, "/resolutions", TokenAlice, map[string]any{
		"order_id": "ord_wrong", "reason_code": "wrong_item", "lines": []map[string]any{{"line_id": "l1", "quantity": 1}},
	})
	id := c["id"].(string)
	if c["state"] != "requested" {
		t.Fatalf("with auto_decide off the case should wait: %v", c["state"])
	}
	step := func(body map[string]any, want string) map[string]any {
		t.Helper()
		st, out, _ := call(t, srv, http.MethodPost, "/_sandbox/resolutions/"+id+"/decide", "", body)
		if st != 200 || out["state"] != want {
			t.Fatalf("%v: %d %v", body["action"], st, out)
		}
		return out
	}
	out := step(map[string]any{"action": "offer", "offer": map[string]any{"outcome": "replacement", "pickup_required": true, "expires_in": "1h"}}, "offered")
	offer := out["offer"].(map[string]any)["offer_id"]
	if st, _, _ := call(t, srv, http.MethodPost, "/resolutions/"+id+"/accept", TokenAlice, map[string]any{"offer_id": offer}); st != 200 {
		t.Fatal("accept")
	}
	step(map[string]any{"action": "begin_fulfilment"}, "fulfilling")
	out = step(map[string]any{"action": "settle"}, "settled")
	if out["settlement"].(map[string]any)["shipment_reference"] != "test_shp_"+id {
		t.Fatalf("settlement %v", out["settlement"])
	}
	if st, _, _ := call(t, srv, http.MethodPost, "/_sandbox/resolutions/"+id+"/decide", "", map[string]any{"action": "fly"}); st != 400 {
		t.Fatal("unknown action should be a 400")
	}
}

func TestProductionHasNoSandbox(t *testing.T) {
	m, _ := New(Options{Logger: log.New(io.Discard, "", 0)})
	srv := httptest.NewServer(m)
	defer srv.Close()
	if st, _, _ := call(t, srv, http.MethodGet, "/_sandbox/fixtures", "", nil); st != 404 {
		t.Fatalf("sandbox endpoints must not exist in production: %d", st)
	}
	_, prof, _ := call(t, srv, http.MethodGet, "/.well-known/ucp", "", nil)
	cfg := prof["capabilities"].(map[string]any)[CapabilityName].([]any)[0].(map[string]any)["config"].(map[string]any)
	if cfg["environment"] != EnvProduction {
		t.Fatalf("environment %v", cfg["environment"])
	}
}
