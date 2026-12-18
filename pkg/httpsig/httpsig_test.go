package httpsig

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

const target = "https://platform.example/hooks/acrp"

func signed(t *testing.T, k *Key, body []byte, at time.Time) *http.Request {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if err := Sign(req, body, target, k, at); err != nil {
		t.Fatal(err)
	}
	return req
}

func TestRoundTripAndTampering(t *testing.T) {
	k, _ := NewKey("k1")
	keys := []JWK{k.PublicJWK()}
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"type":"resolution.offered"}`)

	if err := Verify(signed(t, k, body, now), body, target, keys, now, 5*time.Minute); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	cases := []struct {
		name string
		mut  func(*http.Request) ([]byte, string, []JWK, time.Time)
		want error
	}{
		{"body changed", func(r *http.Request) ([]byte, string, []JWK, time.Time) {
			return []byte(`{"type":"resolution.settled"}`), target, keys, now
		}, ErrDigestMismatch},
		{"digest and body changed together", func(r *http.Request) ([]byte, string, []JWK, time.Time) {
			b := []byte(`{"x":1}`)
			r.Header.Set("Content-Digest", ContentDigest(b))
			return b, target, keys, now
		}, ErrSignatureInvalid},
		{"different target", func(r *http.Request) ([]byte, string, []JWK, time.Time) { return body, target + "x", keys, now }, ErrSignatureInvalid},
		{"content type changed", func(r *http.Request) ([]byte, string, []JWK, time.Time) {
			r.Header.Set("Content-Type", "text/plain")
			return body, target, keys, now
		}, ErrSignatureInvalid},
		{"unknown key", func(r *http.Request) ([]byte, string, []JWK, time.Time) {
			other, _ := NewKey("k2")
			return body, target, []JWK{other.PublicJWK()}, now
		}, ErrKeyNotFound},
		{"wrong key under same id", func(r *http.Request) ([]byte, string, []JWK, time.Time) {
			other, _ := NewKey("k1")
			return body, target, []JWK{other.PublicJWK()}, now
		}, ErrSignatureInvalid},
		{"too old", func(r *http.Request) ([]byte, string, []JWK, time.Time) {
			return body, target, keys, now.Add(6 * time.Minute)
		}, ErrExpired},
		{"missing", func(r *http.Request) ([]byte, string, []JWK, time.Time) {
			r.Header.Del("Signature")
			return body, target, keys, now
		}, ErrSignatureMissing},
		{"alg parameter present", func(r *http.Request) ([]byte, string, []JWK, time.Time) {
			r.Header.Set("Signature-Input", r.Header.Get("Signature-Input")+`;alg="ecdsa-p256-sha256"`)
			return body, target, keys, now
		}, ErrSignatureInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := signed(t, k, body, now)
			b, tg, ks, at := c.mut(req)
			err := Verify(req, b, tg, ks, at, 5*time.Minute)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestHeadersLookRight(t *testing.T) {
	k, _ := NewKey("refmerchant-1")
	req := signed(t, k, []byte("{}"), time.Unix(1_800_000_000, 0))
	in := req.Header.Get("Signature-Input")
	if in != `sig1=("@method" "@target-uri" "content-digest" "content-type");created=1800000000;keyid="refmerchant-1"` {
		t.Fatalf("Signature-Input %q", in)
	}
	if !strings.HasPrefix(req.Header.Get("Content-Digest"), "sha-256=:") {
		t.Fatal("Content-Digest")
	}
	j := k.PublicJWK()
	if j.Kty != "EC" || j.Crv != "P-256" || j.Alg != "ES256" || len(j.X) != 43 || len(j.Y) != 43 {
		t.Fatalf("JWK %+v", j)
	}
}

func TestLoadOrCreateKeyPersists(t *testing.T) {
	path := t.TempDir() + "/key.pem"
	a, err := LoadOrCreateKey(path, "k")
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadOrCreateKey(path, "k")
	if err != nil {
		t.Fatal(err)
	}
	if a.PublicJWK() != b.PublicJWK() {
		t.Fatal("reloaded key differs from the one created")
	}
	if _, err := LoadOrCreateKey(t.TempDir(), "k"); err == nil {
		t.Fatal("a directory is not a key file")
	}
}
