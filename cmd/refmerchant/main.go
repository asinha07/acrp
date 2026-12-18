// Command refmerchant runs the ACRP reference merchant.
//
//	refmerchant -addr :8080 -sandbox
//
// With -sandbox the server starts on a fake clock and serves the sandbox
// contract from spec section 14. Demo bearer tokens are listed by
// GET /_sandbox/fixtures; test_buyer_alice works for every demo order except
// ord_bob.
package main

import (
	"flag"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/asinha07/acrp/pkg/httpsig"
	"github.com/asinha07/acrp/pkg/refmerchant"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	sandbox := flag.Bool("sandbox", false, "fake clock and /_sandbox endpoints")
	start := flag.String("start", "2026-12-18T09:00:00Z", "fake clock start time (with -sandbox)")
	hooks := flag.String("webhooks", "", "comma-separated URLs that receive signed resolution.<state> events")
	keyPath := flag.String("signing-key", "", "PEM file for the webhook signing key; created if missing (default: a new key each start)")
	keyID := flag.String("key-id", "refmerchant-1", "key id published in the profile")
	flag.Parse()

	opt := refmerchant.Options{Sandbox: *sandbox}
	if *sandbox {
		t, err := time.Parse(time.RFC3339, *start)
		if err != nil {
			log.Fatalf("bad -start: %v", err)
		}
		opt.Clock = refmerchant.NewFakeClock(t)
	}
	if *hooks != "" {
		opt.Webhooks = strings.Split(*hooks, ",")
	}
	if *keyPath != "" {
		k, err := httpsig.LoadOrCreateKey(*keyPath, *keyID)
		if err != nil {
			log.Fatalf("signing key: %v", err)
		}
		opt.SigningKey = k
	}
	s, err := refmerchant.New(opt)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("ACRP reference merchant on %s (sandbox=%v)", *addr, *sandbox)
	log.Fatal(http.ListenAndServe(*addr, s))
}
