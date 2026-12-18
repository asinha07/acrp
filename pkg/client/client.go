// Package client is a Go client for the ACRP REST binding, used by buyer
// agents, the MCP server and the conformance suite.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/asinha07/acrp/pkg/model"
)

// Client talks to one business for one buyer.
type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

// New returns a client with a 15-second timeout.
func New(base, token string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), Token: token, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// APIError is a refusal from the business.
type APIError struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *APIError) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// Response is a raw response, for callers that need the exact bytes.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Do sends a JSON request and returns the raw response. A nil body sends none.
func (c *Client) Do(ctx context.Context, method, path string, body any) (*Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: raw}, nil
}

func (c *Client) json(ctx context.Context, method, path string, body, out any) error {
	r, err := c.Do(ctx, method, path, body)
	if err != nil {
		return err
	}
	if r.Status >= 400 {
		e := &APIError{Status: r.Status}
		if json.Unmarshal(r.Body, e) != nil || e.Code == "" {
			e.Code, e.Message = "http_error", strings.TrimSpace(string(r.Body))
		}
		return e
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(r.Body, out)
}

// Profile is the parts of /.well-known/ucp a buyer agent needs.
type Profile struct {
	UCP          map[string]any    `json:"ucp"`
	SigningKeys  []json.RawMessage `json:"signing_keys"`
	Capabilities map[string][]struct {
		Version string          `json:"version"`
		Spec    string          `json:"spec"`
		Schema  string          `json:"schema"`
		Extends any             `json:"extends,omitempty"`
		Config  json.RawMessage `json:"config,omitempty"`
	} `json:"capabilities"`
}

// Resolution returns the ACRP capability config, or false if the business
// doesn't declare it.
func (p *Profile) Resolution() (model.Config, string, bool) {
	entries := p.Capabilities["dev.acrp.shopping.resolution"]
	if len(entries) == 0 {
		return model.Config{}, "", false
	}
	var cfg model.Config
	_ = json.Unmarshal(entries[0].Config, &cfg)
	return cfg, entries[0].Version, true
}

// Profile fetches the business profile.
func (c *Client) Profile(ctx context.Context) (*Profile, error) {
	var p Profile
	return &p, c.json(ctx, http.MethodGet, "/.well-known/ucp", nil, &p)
}

// Order fetches an order with its substitution tolerance and report.
func (c *Client) Order(ctx context.Context, id string) (*model.OrderView, error) {
	var o model.OrderView
	return &o, c.json(ctx, http.MethodGet, "/orders/"+url.PathEscape(id), nil, &o)
}

// OpenRequest opens a case.
type OpenRequest struct {
	OrderID          string           `json:"order_id"`
	ReasonCode       model.ReasonCode `json:"reason_code"`
	RequestedOutcome model.Outcome    `json:"requested_outcome,omitempty"`
	Lines            []model.Line     `json:"lines"`
	Evidence         []model.Evidence `json:"evidence,omitempty"`
	MandateRef       string           `json:"mandate_ref,omitempty"`
}

func (c *Client) caseCall(ctx context.Context, method, path string, body any) (*model.Resolution, error) {
	var r model.Resolution
	if err := c.json(ctx, method, path, body, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func casePath(id, action string) string {
	p := "/resolutions/" + url.PathEscape(id)
	if action != "" {
		p += "/" + action
	}
	return p
}

// Open opens a case.
func (c *Client) Open(ctx context.Context, req OpenRequest) (*model.Resolution, error) {
	return c.caseCall(ctx, http.MethodPost, "/resolutions", req)
}

// Get reads a case.
func (c *Client) Get(ctx context.Context, id string) (*model.Resolution, error) {
	return c.caseCall(ctx, http.MethodGet, casePath(id, ""), nil)
}

// AddEvidence attaches evidence to a case.
func (c *Client) AddEvidence(ctx context.Context, id string, ev []model.Evidence) (*model.Resolution, error) {
	return c.caseCall(ctx, http.MethodPost, casePath(id, "evidence"), map[string]any{"evidence": ev})
}

// Accept accepts the current offer.
func (c *Client) Accept(ctx context.Context, id, offerID string) (*model.Resolution, error) {
	return c.caseCall(ctx, http.MethodPost, casePath(id, "accept"), map[string]any{"offer_id": offerID})
}

// Counter proposes another outcome.
func (c *Client) Counter(ctx context.Context, id string, counter model.Counter) (*model.Resolution, error) {
	return c.caseCall(ctx, http.MethodPost, casePath(id, "counter"), counter)
}

// Withdraw drops the case.
func (c *Client) Withdraw(ctx context.Context, id string) (*model.Resolution, error) {
	return c.caseCall(ctx, http.MethodPost, casePath(id, "withdraw"), map[string]any{})
}

// Escalate hands the case to a person on the business side.
func (c *Client) Escalate(ctx context.Context, id, note string) (*model.Resolution, error) {
	return c.caseCall(ctx, http.MethodPost, casePath(id, "escalate"), map[string]any{"note": note})
}
