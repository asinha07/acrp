package conform

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/asinha07/acrp/pkg/refmerchant"
)

func sandbox(t *testing.T, cfg func(*refmerchant.Options)) *httptest.Server {
	t.Helper()
	opt := refmerchant.Options{Sandbox: true, Clock: refmerchant.NewFakeClock(time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)), Logger: log.New(io.Discard, "", 0)}
	if cfg != nil {
		cfg(&opt)
	}
	m, err := refmerchant.New(opt)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return srv
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// The reference merchant must pass every check, webhooks included.
func TestReferenceMerchantConforms(t *testing.T) {
	srv := sandbox(t, nil)
	addr := freeAddr(t)
	res, err := Run(context.Background(), Options{Base: srv.URL, HTTP: srv.Client(), WebhookListen: addr, WebhookURL: "http://" + addr + "/acrp"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != len(Checks()) {
		t.Fatalf("ran %d of %d checks", len(res), len(Checks()))
	}
	for _, r := range res {
		if r.Status != Pass {
			t.Errorf("%s: %s %s", r.ID, r.Status, r.Detail)
		}
	}
}

// A merchant that breaks a rule must fail the matching check. Here the
// profile drops all deadlines, which breaks the profile check and the
// deadline checks.
func TestSuiteCatchesBrokenMerchant(t *testing.T) {
	srv := sandbox(t, func(o *refmerchant.Options) {
		o.Config = refmerchant.DefaultConfig()
		o.Config.Deadlines.RespondMinutes = 0
	})
	res, err := Run(context.Background(), Options{Base: srv.URL, HTTP: srv.Client(), Only: []string{"profile", "open", "business-deadline"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Status != Fail {
			t.Errorf("%s should fail against a merchant with no respond deadline, got %s", r.ID, r.Status)
		}
	}
}

// A server with no sandbox can't be tested, and the error says why.
func TestNeedsSandbox(t *testing.T) {
	m, _ := refmerchant.New(refmerchant.Options{Logger: log.New(io.Discard, "", 0)})
	srv := httptest.NewServer(m)
	defer srv.Close()
	_, err := Run(context.Background(), Options{Base: srv.URL, HTTP: srv.Client()})
	if err == nil || !strings.Contains(err.Error(), "sandbox") {
		t.Fatalf("want a sandbox error, got %v", err)
	}
	_ = http.StatusOK
}
