// Package scenario runs YAML scenario files against an ACRP merchant over
// HTTP. Scenarios use the sandbox contract (spec section 14) to reset state,
// move the clock and settle replacements, so they need a sandbox merchant
// whose own decision logic is on.
package scenario

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Scenario is one end-to-end case.
type Scenario struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Steps       []Step `yaml:"steps"`
	File        string `yaml:"-"`
}

// Step is one call and what the response must contain.
//
// do is one of: open, get, evidence, accept, counter, withdraw, escalate,
// advance (needs duration), deliver, get_order (needs order). token, when
// set, replaces the runner's bearer token for that step; an empty string
// sends no token.
type Step struct {
	Do       string         `yaml:"do"`
	Body     map[string]any `yaml:"body"`
	Duration string         `yaml:"duration"`
	Order    string         `yaml:"order"`
	Token    *string        `yaml:"token"`
	Expect   map[string]any `yaml:"expect"`
}

// Load reads a scenario file.
func Load(path string) (*Scenario, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Scenario
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.Name == "" || len(s.Steps) == 0 {
		return nil, fmt.Errorf("%s: name and steps are required", path)
	}
	s.File = path
	return &s, nil
}

// Result is the outcome of one scenario.
type Result struct {
	Name     string
	File     string
	Failures []string
	Cases    []json.RawMessage // every resolution the merchant returned
}

// Passed reports whether every expectation held.
func (r Result) Passed() bool { return len(r.Failures) == 0 }

// Runner talks to one merchant.
type Runner struct {
	Base   string
	Token  string // bearer token for the buyer; scenarios can override per step
	Client *http.Client
	Reset  bool // POST /_sandbox/reset before each scenario
}

// Run executes a scenario and collects failures rather than stopping at the
// first one, unless a step can't be sent at all.
func (rn *Runner) Run(s *Scenario) Result {
	res := Result{Name: s.Name, File: s.File}
	client := rn.Client
	if client == nil {
		client = http.DefaultClient
	}
	if rn.Reset {
		if _, _, err := rn.call(client, http.MethodPost, "/_sandbox/reset", map[string]any{"auto_decide": true}, ""); err != nil {
			res.Failures = append(res.Failures, "reset: "+err.Error())
			return res
		}
	}
	var caseID, offerID string
	for i, st := range s.Steps {
		label := fmt.Sprintf("step %d (%s)", i+1, st.Do)
		body := substitute(st.Body, offerID)
		var method, path string
		defStatus := http.StatusOK
		switch st.Do {
		case "open":
			method, path, defStatus = http.MethodPost, "/resolutions", http.StatusCreated
		case "get":
			method, path = http.MethodGet, "/resolutions/"+caseID
		case "evidence", "withdraw", "escalate":
			method, path = http.MethodPost, "/resolutions/"+caseID+"/"+st.Do
		case "accept", "counter":
			method, path = http.MethodPost, "/resolutions/"+caseID+"/"+st.Do
			if body == nil {
				body = map[string]any{}
			}
			if _, ok := body["offer_id"]; !ok {
				body["offer_id"] = offerID
			}
		case "deliver":
			method, path, body = http.MethodPost, "/_sandbox/resolutions/"+caseID+"/decide", map[string]any{"action": "settle"}
		case "get_order":
			method, path = http.MethodGet, "/orders/"+st.Order
		case "advance":
			if _, _, err := rn.call(client, http.MethodPost, "/_sandbox/clock", map[string]any{"advance": st.Duration}, ""); err != nil {
				res.Failures = append(res.Failures, label+": "+err.Error())
				return res
			}
			if len(st.Expect) == 0 {
				continue
			}
			method, path = http.MethodGet, "/resolutions/"+caseID
		default:
			res.Failures = append(res.Failures, label+": unknown action")
			return res
		}
		if body == nil && method == http.MethodPost {
			body = map[string]any{}
		}
		if method == http.MethodGet {
			body = nil
		}
		tok := rn.Token
		if st.Token != nil {
			tok = *st.Token
		}
		status, raw, err := rn.call(client, method, path, body, tok)
		if err != nil {
			res.Failures = append(res.Failures, label+": "+err.Error())
			return res
		}
		var got map[string]any
		_ = json.Unmarshal(raw, &got)
		if id, ok := got["id"].(string); ok && st.Do != "get_order" {
			caseID = id
			res.Cases = append(res.Cases, raw)
			if o, ok := got["offer"].(map[string]any); ok {
				offerID, _ = o["offer_id"].(string)
			}
		}
		res.Failures = append(res.Failures, check(label, st.Expect, status, defStatus, got)...)
	}
	return res
}

func (rn *Runner) call(c *http.Client, method, path string, body any, token string) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, strings.TrimRight(rn.Base, "/")+path, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}

// substitute replaces the string "$offer_id" anywhere in a body.
func substitute(m map[string]any, offerID string) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = subValue(v, offerID)
	}
	return out
}

func subValue(v any, offerID string) any {
	switch x := v.(type) {
	case string:
		if x == "$offer_id" {
			return offerID
		}
		return x
	case map[string]any:
		return substitute(x, offerID)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = subValue(e, offerID)
		}
		return out
	}
	return v
}

// check compares expectations with the response. Keys are dotted paths into
// the JSON body, plus "status". A path ending in ".length" counts an array.
// The values "present" and "absent" test for existence only.
func check(label string, expect map[string]any, status, defStatus int, got map[string]any) []string {
	var fails []string
	want := defStatus
	if v, ok := expect["status"]; ok {
		n, _ := toFloat(v)
		want = int(n)
	} else if _, ok := expect["code"]; ok {
		want = 0 // any error status; the code is checked below
	}
	if want != 0 && status != want {
		fails = append(fails, fmt.Sprintf("%s: status %d, want %d (body %v)", label, status, want, compact(got)))
	}
	if want == 0 && status < 400 {
		fails = append(fails, fmt.Sprintf("%s: status %d, want an error", label, status))
	}
	keys := make([]string, 0, len(expect))
	for k := range expect {
		if k != "status" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		w := expect[k]
		v, found := lookup(got, k)
		switch w {
		case "present":
			if !found || v == nil || v == "" {
				fails = append(fails, fmt.Sprintf("%s: %s is missing", label, k))
			}
			continue
		case "absent":
			if found && v != nil {
				fails = append(fails, fmt.Sprintf("%s: %s should be absent, got %v", label, k, v))
			}
			continue
		}
		if !found {
			fails = append(fails, fmt.Sprintf("%s: %s is missing, want %v", label, k, w))
			continue
		}
		if !equal(v, w) {
			fails = append(fails, fmt.Sprintf("%s: %s = %v, want %v", label, k, v, w))
		}
	}
	return fails
}

func lookup(m map[string]any, path string) (any, bool) {
	var cur any = m
	parts := strings.Split(path, ".")
	for i, p := range parts {
		if p == "length" && i == len(parts)-1 {
			if arr, ok := cur.([]any); ok {
				return float64(len(arr)), true
			}
			return nil, false
		}
		switch c := cur.(type) {
		case map[string]any:
			v, ok := c[p]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 || n >= len(c) {
				return nil, false
			}
			cur = c[n]
		default:
			return nil, false
		}
	}
	return cur, true
}

func equal(got, want any) bool {
	if gf, ok := toFloat(got); ok {
		if wf, ok := toFloat(want); ok {
			return gf == wf
		}
	}
	return reflect.DeepEqual(got, want) || fmt.Sprint(got) == fmt.Sprint(want)
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	}
	return 0, false
}

func compact(m map[string]any) string {
	if c, ok := m["code"]; ok {
		return fmt.Sprintf("%v: %v", c, m["message"])
	}
	return fmt.Sprintf("state=%v", m["state"])
}
