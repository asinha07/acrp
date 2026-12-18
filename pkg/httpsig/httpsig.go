// Package httpsig signs and verifies HTTP requests with RFC 9421 HTTP Message
// Signatures, using ES256 keys published as JWKs, as UCP requires for
// business-to-platform webhooks. The body is covered through an RFC 9530
// Content-Digest header.
//
// It implements the subset ACRP needs: one signature labelled sig1, covering
// @method, @target-uri, content-digest and content-type, with created and
// keyid parameters.
package httpsig

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Components is the fixed list of covered components.
var Components = []string{"@method", "@target-uri", "content-digest", "content-type"}

// Errors map to UCP's signature error codes.
var (
	ErrSignatureMissing = errors.New("signature_missing")
	ErrSignatureInvalid = errors.New("signature_invalid")
	ErrKeyNotFound      = errors.New("key_not_found")
	ErrDigestMismatch   = errors.New("digest_mismatch")
	ErrExpired          = errors.New("signature_expired")
)

// JWK is an EC P-256 public key.
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	Kid string `json:"kid"`
	Use string `json:"use,omitempty"`
	Alg string `json:"alg,omitempty"`
}

// Key is a signing key with its id.
type Key struct {
	ID   string
	Priv *ecdsa.PrivateKey
}

// NewKey generates a fresh P-256 signing key.
func NewKey(id string) (*Key, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Key{ID: id, Priv: k}, nil
}

// LoadOrCreateKey reads a PEM-encoded EC P-256 private key from path, or
// creates one there (mode 0600) when the file doesn't exist. Keeping the key
// on disk means the key published in the profile survives restarts, so
// receivers that cache it keep verifying webhooks.
func LoadOrCreateKey(path, id string) (*Key, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		k, err := NewKey(id)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalECPrivateKey(k.Priv)
		if err != nil {
			return nil, err
		}
		pemBytes := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
		if err := os.WriteFile(path, pemBytes, 0o600); err != nil {
			return nil, err
		}
		return k, nil
	}
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, fmt.Errorf("%s: no PEM block", path)
	}
	priv, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if priv.Curve != elliptic.P256() {
		return nil, fmt.Errorf("%s: key must be P-256 for ES256", path)
	}
	return &Key{ID: id, Priv: priv}, nil
}

// PublicJWK returns the key in the form published in /.well-known/ucp.
func (k *Key) PublicJWK() JWK {
	b64 := base64.RawURLEncoding
	return JWK{
		Kty: "EC", Crv: "P-256", Kid: k.ID, Use: "sig", Alg: "ES256",
		X: b64.EncodeToString(pad32(k.Priv.X.Bytes())),
		Y: b64.EncodeToString(pad32(k.Priv.Y.Bytes())),
	}
}

func (j JWK) public() (*ecdsa.PublicKey, error) {
	if j.Kty != "EC" || j.Crv != "P-256" {
		return nil, fmt.Errorf("unsupported key %s/%s", j.Kty, j.Crv)
	}
	x, err1 := base64.RawURLEncoding.DecodeString(j.X)
	y, err2 := base64.RawURLEncoding.DecodeString(j.Y)
	if err1 != nil || err2 != nil {
		return nil, errors.New("bad JWK coordinates")
	}
	pub := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
	if !pub.Curve.IsOnCurve(pub.X, pub.Y) {
		return nil, errors.New("JWK point is not on P-256")
	}
	return pub, nil
}

// ContentDigest returns the RFC 9530 header value for body.
func ContentDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return "sha-256=:" + base64.StdEncoding.EncodeToString(sum[:]) + ":"
}

// Sign adds Content-Digest, Signature-Input and Signature to req. targetURI
// must be the full URL the receiver will see.
func Sign(req *http.Request, body []byte, targetURI string, key *Key, created time.Time) error {
	req.Header.Set("Content-Digest", ContentDigest(body))
	params := fmt.Sprintf(`(%s);created=%d;keyid="%s"`, quoteList(Components), created.Unix(), key.ID)
	base := signatureBase(req.Method, targetURI, req.Header, params)
	h := sha256.Sum256([]byte(base))
	r, s, err := ecdsa.Sign(rand.Reader, key.Priv, h[:])
	if err != nil {
		return err
	}
	sig := append(pad32(r.Bytes()), pad32(s.Bytes())...)
	req.Header.Set("Signature-Input", "sig1="+params)
	req.Header.Set("Signature", "sig1=:"+base64.StdEncoding.EncodeToString(sig)+":")
	return nil
}

// Verify checks the signature on a received request against the published
// keys. targetURI is the URL the request was sent to. maxSkew bounds how far
// the created time may be from now.
func Verify(req *http.Request, body []byte, targetURI string, keys []JWK, now time.Time, maxSkew time.Duration) error {
	input, sigHeader := req.Header.Get("Signature-Input"), req.Header.Get("Signature")
	if input == "" || sigHeader == "" {
		return ErrSignatureMissing
	}
	params, ok := strings.CutPrefix(input, "sig1=")
	if !ok {
		return fmt.Errorf("%w: no sig1 label", ErrSignatureInvalid)
	}
	comps, created, kid, err := parseParams(params)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrSignatureInvalid, err)
	}
	if strings.Join(comps, " ") != strings.Join(Components, " ") {
		return fmt.Errorf("%w: covered components must be %v", ErrSignatureInvalid, Components)
	}
	if d := now.Sub(time.Unix(created, 0)); d > maxSkew || d < -maxSkew {
		return ErrExpired
	}
	if req.Header.Get("Content-Digest") != ContentDigest(body) {
		return ErrDigestMismatch
	}
	var pub *ecdsa.PublicKey
	for _, k := range keys {
		if k.Kid == kid {
			if pub, err = k.public(); err != nil {
				return fmt.Errorf("%w: %v", ErrKeyNotFound, err)
			}
		}
	}
	if pub == nil {
		return ErrKeyNotFound
	}
	raw, ok := strings.CutPrefix(sigHeader, "sig1=:")
	raw, ok2 := strings.CutSuffix(raw, ":")
	if !ok || !ok2 {
		return fmt.Errorf("%w: malformed Signature header", ErrSignatureInvalid)
	}
	sig, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(sig) != 64 {
		return fmt.Errorf("%w: signature must be 64 bytes r||s", ErrSignatureInvalid)
	}
	h := sha256.Sum256([]byte(signatureBase(req.Method, targetURI, req.Header, params)))
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, h[:], r, s) {
		return ErrSignatureInvalid
	}
	return nil
}

func signatureBase(method, target string, h http.Header, params string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\"@method\": %s\n", strings.ToUpper(method))
	fmt.Fprintf(&b, "\"@target-uri\": %s\n", target)
	fmt.Fprintf(&b, "\"content-digest\": %s\n", strings.TrimSpace(h.Get("Content-Digest")))
	fmt.Fprintf(&b, "\"content-type\": %s\n", strings.TrimSpace(h.Get("Content-Type")))
	fmt.Fprintf(&b, "\"@signature-params\": %s", params)
	return b.String()
}

// parseParams reads `("a" "b");created=1;keyid="k"`.
func parseParams(p string) (comps []string, created int64, kid string, err error) {
	if !strings.HasPrefix(p, "(") {
		return nil, 0, "", errors.New("missing component list")
	}
	end := strings.Index(p, ")")
	if end < 0 {
		return nil, 0, "", errors.New("unterminated component list")
	}
	for _, c := range strings.Fields(p[1:end]) {
		comps = append(comps, strings.Trim(c, `"`))
	}
	for _, kv := range strings.Split(p[end+1:], ";") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		switch k {
		case "created":
			if created, err = strconv.ParseInt(v, 10, 64); err != nil {
				return nil, 0, "", errors.New("bad created")
			}
		case "keyid":
			kid = strings.Trim(v, `"`)
		case "alg":
			return nil, 0, "", errors.New("alg must not be sent; it comes from the key")
		}
	}
	if created == 0 || kid == "" {
		return nil, 0, "", errors.New("created and keyid are required")
	}
	return comps, created, kid, nil
}

func quoteList(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = `"` + x + `"`
	}
	return strings.Join(q, " ")
}

func pad32(b []byte) []byte {
	if len(b) >= 32 {
		return b
	}
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}
