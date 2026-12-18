// Package conform checks that a business's ACRP implementation follows the
// rules every implementation must share: transitions, error codes, deadlines,
// amounts, authorisation, schema shape and signed webhooks. It drives the
// business through the sandbox contract in spec section 14 with automatic
// decisions turned off, so the result doesn't depend on the business's own
// refund policy.
package conform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/asinha07/acrp/pkg/client"
	"github.com/asinha07/acrp/pkg/httpsig"
	"github.com/asinha07/acrp/pkg/model"
	"github.com/asinha07/acrp/spec/schemas"
)

// Status of one check.
type Status string

const (
	Pass Status = "PASS"
	Fail Status = "FAIL"
	Skip Status = "SKIP"
)

// Result of one check.
type Result struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status Status `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Options configure a run.
type Options struct {
	Base string
	HTTP *http.Client
	// WebhookListen and WebhookURL enable the webhook check: the suite
	// listens on WebhookListen and registers WebhookURL, which must reach it.
	WebhookListen string
	WebhookURL    string
	// Only, when set, runs just these check ids.
	Only []string
}

// Check is one conformance rule.
type Check struct {
	ID    string
	Title string
	Spec  string // spec section
	Run   func(ctx context.Context, e *env) (Status, string)
}

type fixtureOrder struct {
	Role    string              `json:"role"`
	OrderID string              `json:"order_id"`
	Lines   []model.OrderedLine `json:"lines"`
}

type fixtures struct {
	BuyerToken    string         `json:"buyer_token"`
	ReadOnlyToken string         `json:"read_only_token"`
	Orders        []fixtureOrder `json:"orders"`
}

type env struct {
	opt     Options
	sandbox *client.Client // no token
	buyer   *client.Client
	fx      fixtures
	profile *client.Profile
	cfg     model.Config
	schema  *schemas.Validator
}

// Checks returns the suite in run order.
func Checks() []Check { return checks }

// Run executes the suite and returns one result per check.
func Run(ctx context.Context, opt Options) ([]Result, error) {
	hc := opt.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	e := &env{opt: opt}
	e.sandbox = &client.Client{Base: strings.TrimRight(opt.Base, "/"), HTTP: hc}
	v, err := schemas.New()
	if err != nil {
		return nil, err
	}
	e.schema = v

	r, err := e.sandbox.Do(ctx, http.MethodGet, "/_sandbox/fixtures", nil)
	if err != nil {
		return nil, fmt.Errorf("reach sandbox: %w", err)
	}
	if r.Status != 200 {
		return nil, fmt.Errorf("GET /_sandbox/fixtures returned %d; is this a sandbox? (spec section 14)", r.Status)
	}
	if err := json.Unmarshal(r.Body, &e.fx); err != nil || e.fx.BuyerToken == "" {
		return nil, fmt.Errorf("fixtures need at least buyer_token and orders: %v", err)
	}
	if e.order("recent") == nil {
		return nil, errors.New("fixtures must include an order with role \"recent\"")
	}
	e.buyer = &client.Client{Base: e.sandbox.Base, Token: e.fx.BuyerToken, HTTP: hc}
	if e.profile, err = e.sandbox.Profile(ctx); err != nil {
		return nil, fmt.Errorf("profile: %w", err)
	}
	e.cfg, _, _ = e.profile.Resolution()
	if e.cfg.MaxCounterRounds == 0 {
		e.cfg.MaxCounterRounds = 2
	}

	var out []Result
	for _, c := range checks {
		if len(opt.Only) > 0 && !slices.Contains(opt.Only, c.ID) {
			continue
		}
		st, detail := Skip, ""
		if err := e.reset(ctx); err != nil {
			st, detail = Fail, "reset: "+err.Error()
		} else {
			st, detail = c.Run(ctx, e)
		}
		out = append(out, Result{ID: c.ID, Title: c.Title + " (" + c.Spec + ")", Status: st, Detail: detail})
	}
	return out, nil
}

// ---- helpers ----

func (e *env) order(role string) *fixtureOrder {
	for i := range e.fx.Orders {
		if e.fx.Orders[i].Role == role {
			return &e.fx.Orders[i]
		}
	}
	return nil
}

func (e *env) reset(ctx context.Context) error {
	r, err := e.sandbox.Do(ctx, http.MethodPost, "/_sandbox/reset", map[string]any{"auto_decide": false})
	if err != nil {
		return err
	}
	if r.Status != 200 {
		return fmt.Errorf("status %d", r.Status)
	}
	return nil
}

func (e *env) advance(ctx context.Context, d time.Duration) error {
	r, err := e.sandbox.Do(ctx, http.MethodPost, "/_sandbox/clock", map[string]any{"advance": d.String()})
	if err != nil {
		return err
	}
	if r.Status != 200 {
		return fmt.Errorf("advance clock: status %d", r.Status)
	}
	return nil
}

func (e *env) decide(ctx context.Context, id string, body map[string]any) (*model.Resolution, error) {
	r, err := e.sandbox.Do(ctx, http.MethodPost, "/_sandbox/resolutions/"+id+"/decide", body)
	if err != nil {
		return nil, err
	}
	if r.Status != 200 {
		return nil, fmt.Errorf("decide %v: status %d: %s", body["action"], r.Status, strings.TrimSpace(string(r.Body)))
	}
	var c model.Resolution
	if err := json.Unmarshal(r.Body, &c); err != nil {
		return nil, err
	}
	if err := e.schema.Resolution(r.Body); err != nil {
		return nil, fmt.Errorf("decide %v returned a case that fails the schema: %v", body["action"], err)
	}
	return &c, nil
}

func (e *env) reason() model.ReasonCode {
	if len(e.cfg.ReasonCodes) > 0 {
		return e.cfg.ReasonCodes[0]
	}
	return model.ReasonMissingItem
}

func (e *env) supports(o model.Outcome) bool { return slices.Contains(e.cfg.Outcomes, o) }

// openRecent opens a case on one unit of the first line of the recent order
// and checks the response against the schema.
func (e *env) openRecent(ctx context.Context) (*model.Resolution, *fixtureOrder, error) {
	o := e.order("recent")
	r, err := e.buyer.Do(ctx, http.MethodPost, "/resolutions", client.OpenRequest{
		OrderID: o.OrderID, ReasonCode: e.reason(), Lines: []model.Line{{LineID: o.Lines[0].LineID, Quantity: 1}},
	})
	if err != nil {
		return nil, nil, err
	}
	if r.Status != http.StatusCreated {
		return nil, nil, fmt.Errorf("open: status %d, want 201: %s", r.Status, strings.TrimSpace(string(r.Body)))
	}
	if err := e.schema.Resolution(r.Body); err != nil {
		return nil, nil, fmt.Errorf("opened case fails the schema: %v", err)
	}
	var c model.Resolution
	return &c, o, json.Unmarshal(r.Body, &c)
}

func linePrice(o *fixtureOrder) int64 { return o.Lines[0].UnitPrice }

// wantErr checks that err is an APIError with this status and code.
func wantErr(err error, status int, code string) (Status, string) {
	var ae *client.APIError
	if !errors.As(err, &ae) {
		if err == nil {
			return Fail, fmt.Sprintf("succeeded, want %d %s", status, code)
		}
		return Fail, err.Error()
	}
	if ae.Status != status || ae.Code != code {
		return Fail, fmt.Sprintf("got %d %s, want %d %s", ae.Status, ae.Code, status, code)
	}
	return Pass, ""
}

func wantState(c *model.Resolution, err error, s model.State) (Status, string) {
	if err != nil {
		return Fail, err.Error()
	}
	if c.State != s {
		return Fail, fmt.Sprintf("state %s, want %s", c.State, s)
	}
	return Pass, ""
}

func failf(format string, args ...any) (Status, string) { return Fail, fmt.Sprintf(format, args...) }

// offer puts a refund_partial offer of 1 minor unit (or the first supported
// money outcome) on the case.
func (e *env) offer(ctx context.Context, c *model.Resolution, expiresIn string) (*model.Resolution, error) {
	o := map[string]any{"outcome": model.OutcomeRefundPartial, "amount": 1, "expires_in": expiresIn}
	if !e.supports(model.OutcomeRefundPartial) {
		switch {
		case e.supports(model.OutcomeStoreCredit):
			o["outcome"] = model.OutcomeStoreCredit
		case e.supports(model.OutcomeReplacement):
			o = map[string]any{"outcome": model.OutcomeReplacement, "expires_in": expiresIn}
		default:
			return nil, errors.New("profile supports no outcome the suite can offer")
		}
	}
	return e.decide(ctx, c.ID, map[string]any{"action": "offer", "offer": o})
}

// ---- the checks ----

var checks = []Check{
	{"profile", "Profile declares the capability with a usable config", "3", func(ctx context.Context, e *env) (Status, string) {
		cfg, ver, ok := e.profile.Resolution()
		switch {
		case !ok:
			return failf("dev.acrp.shopping.resolution is missing from /.well-known/ucp")
		case ver == "":
			return failf("capability has no version")
		case len(e.profile.Capabilities["dev.ucp.shopping.order"]) == 0:
			return failf("dev.ucp.shopping.order must be declared too")
		case len(cfg.ReasonCodes) == 0 || len(cfg.Outcomes) == 0:
			return failf("config needs reason_codes and outcomes")
		case cfg.WindowHours <= 0:
			return failf("config needs window_hours > 0")
		case cfg.Deadlines.RespondMinutes <= 0 || cfg.Deadlines.EvidenceMinutes <= 0 || cfg.Deadlines.FulfilMinutes <= 0:
			return failf("config needs all three deadlines")
		case cfg.Environment != "sandbox":
			return failf("a sandbox must declare environment \"sandbox\", got %q", cfg.Environment)
		case len(e.profile.SigningKeys) == 0:
			return failf("profile publishes no signing_keys for webhooks")
		}
		return Pass, ""
	}},

	{"auth-required", "Requests without a token get 401 with a Bearer challenge", "12", func(ctx context.Context, e *env) (Status, string) {
		r, err := e.sandbox.Do(ctx, http.MethodGet, "/resolutions/res_does_not_matter", nil)
		if err != nil {
			return Fail, err.Error()
		}
		if r.Status != 401 || !strings.Contains(string(r.Body), "unauthenticated") {
			return failf("status %d body %s, want 401 unauthenticated", r.Status, strings.TrimSpace(string(r.Body)))
		}
		if !strings.HasPrefix(r.Header.Get("WWW-Authenticate"), "Bearer") {
			return failf("missing WWW-Authenticate: Bearer challenge")
		}
		return Pass, ""
	}},

	{"read-only-scope", "A read-only token can't act", "12", func(ctx context.Context, e *env) (Status, string) {
		if e.fx.ReadOnlyToken == "" {
			return Skip, "fixtures have no read_only_token"
		}
		ro := &client.Client{Base: e.buyer.Base, Token: e.fx.ReadOnlyToken, HTTP: e.buyer.HTTP}
		o := e.order("recent")
		_, err := ro.Open(ctx, client.OpenRequest{OrderID: o.OrderID, ReasonCode: e.reason(), Lines: []model.Line{{LineID: o.Lines[0].LineID, Quantity: 1}}})
		return wantErr(err, 403, "insufficient_scope")
	}},

	{"other-buyer-hidden", "Another buyer's order looks like it doesn't exist", "12", func(ctx context.Context, e *env) (Status, string) {
		o := e.order("other_buyer")
		if o == nil {
			return Skip, "fixtures have no other_buyer order"
		}
		_, err := e.buyer.Open(ctx, client.OpenRequest{OrderID: o.OrderID, ReasonCode: e.reason(), Lines: []model.Line{{LineID: o.Lines[0].LineID, Quantity: 1}}})
		return wantErr(err, 404, "not_found")
	}},

	{"open", "Opening a case starts it in requested with the respond deadline", "5, 6", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		if c.State != model.StateRequested {
			return failf("state %s, want requested (auto_decide is off)", c.State)
		}
		if len(c.History) != 1 || c.History[0].Action != model.ActionOpen {
			return failf("history should hold exactly the open event, got %d events", len(c.History))
		}
		want := c.CreatedAt.Add(time.Duration(e.cfg.Deadlines.RespondMinutes) * time.Minute)
		if c.DeadlineAt == nil || !c.DeadlineAt.Equal(want) {
			return failf("deadline_at %v, want %v", c.DeadlineAt, want)
		}
		got, err := e.buyer.Get(ctx, c.ID)
		return wantState(got, err, model.StateRequested)
	}},

	{"unsupported-reason", "A reason outside the profile is refused", "3", func(ctx context.Context, e *env) (Status, string) {
		all := []model.ReasonCode{model.ReasonMissingItem, model.ReasonWrongItem, model.ReasonDamaged, model.ReasonQualityIssue,
			model.ReasonWeightShort, model.ReasonLateDelivery, model.ReasonNotDelivered, model.ReasonChangedMind, model.ReasonSubstitutionOutOfTolerance}
		for _, rc := range all {
			if !slices.Contains(e.cfg.ReasonCodes, rc) {
				o := e.order("recent")
				_, err := e.buyer.Open(ctx, client.OpenRequest{OrderID: o.OrderID, ReasonCode: rc, Lines: []model.Line{{LineID: o.Lines[0].LineID, Quantity: 1}}})
				return wantErr(err, 422, "unsupported_reason")
			}
		}
		return Skip, "profile supports every reason code"
	}},

	{"outside-window", "A case opened after the window is refused", "3", func(ctx context.Context, e *env) (Status, string) {
		o := e.order("outside_window")
		if o == nil {
			return Skip, "fixtures have no outside_window order"
		}
		_, err := e.buyer.Open(ctx, client.OpenRequest{OrderID: o.OrderID, ReasonCode: e.reason(), Lines: []model.Line{{LineID: o.Lines[0].LineID, Quantity: 1}}})
		return wantErr(err, 422, "outside_window")
	}},

	{"invalid-input", "Repeated lines and malformed evidence are refused", "5, 9, 11", func(ctx context.Context, e *env) (Status, string) {
		o := e.order("recent")
		l := o.Lines[0]
		_, err := e.buyer.Open(ctx, client.OpenRequest{OrderID: o.OrderID, ReasonCode: e.reason(),
			Lines: []model.Line{{LineID: l.LineID, Quantity: 1}, {LineID: l.LineID, Quantity: 1}}})
		if st, d := wantErr(err, 422, "invalid_input"); st != Pass {
			return st, "the same line twice: " + d
		}
		_, err = e.buyer.Open(ctx, client.OpenRequest{OrderID: o.OrderID, ReasonCode: e.reason(),
			Lines:    []model.Line{{LineID: l.LineID, Quantity: 1}},
			Evidence: []model.Evidence{{Type: "photo", URI: "https://conformance.acrp.dev/e/1.jpg", SHA256: "not-a-hash", CapturedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}}})
		if st, d := wantErr(err, 422, "invalid_input"); st != Pass {
			return st, "evidence with a malformed sha256: " + d
		}
		return Pass, ""
	}},

	{"business-escalate", "The business can hand a case to a person", "5", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		if c, err = e.decide(ctx, c.ID, map[string]any{"action": "escalate", "note": "conformance: needs a person"}); err != nil {
			return Fail, err.Error()
		}
		if c.State != model.StateEscalatedToHuman {
			return failf("state %s, want escalated_to_human", c.State)
		}
		if last := c.History[len(c.History)-1]; last.Actor != model.ActorBusiness {
			return failf("escalation recorded with actor %s, want business", last.Actor)
		}
		return Pass, ""
	}},

	{"invalid-transition", "A refused action leaves the case unchanged", "5", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		before, _ := e.buyer.Get(ctx, c.ID)
		_, err = e.buyer.Accept(ctx, c.ID, "off_does_not_exist")
		if st, d := wantErr(err, 409, "invalid_transition"); st != Pass {
			return st, d
		}
		after, err := e.buyer.Get(ctx, c.ID)
		if err != nil {
			return Fail, err.Error()
		}
		if after.State != before.State || len(after.History) != len(before.History) || !after.UpdatedAt.Equal(before.UpdatedAt) {
			return failf("case changed after a refused action")
		}
		return Pass, ""
	}},

	{"offer-accept-settle", "Offer, stale offer, accept and settle", "5, 7, 8", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		if c, err = e.offer(ctx, c, "1h"); err != nil {
			return Fail, err.Error()
		}
		if c.State != model.StateOffered || c.Offer == nil {
			return failf("state %s after offer", c.State)
		}
		_, err = e.buyer.Accept(ctx, c.ID, c.Offer.OfferID+"_stale")
		if st, d := wantErr(err, 409, "stale_offer"); st != Pass {
			return st, "accepting a stale offer: " + d
		}
		c, err = e.buyer.Accept(ctx, c.ID, c.Offer.OfferID)
		if st, d := wantState(c, err, model.StateAccepted); st != Pass {
			return st, d
		}
		if c.Offer.NeedsFulfilment() {
			if c, err = e.decide(ctx, c.ID, map[string]any{"action": "begin_fulfilment"}); err != nil {
				return Fail, err.Error()
			}
		}
		if c, err = e.decide(ctx, c.ID, map[string]any{"action": "settle"}); err != nil {
			return Fail, err.Error()
		}
		if c.State != model.StateSettled || c.Settlement == nil {
			return failf("state %s after settle", c.State)
		}
		ref := c.Settlement.PSPReference + c.Settlement.CreditReference + c.Settlement.ShipmentReference
		if !strings.HasPrefix(ref, "test_") {
			return failf("sandbox settlement reference %q must start with test_", ref)
		}
		return Pass, ""
	}},

	{"amount-rules", "Offers that break the amount rules are refused", "7", func(ctx context.Context, e *env) (Status, string) {
		c, o, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		total := linePrice(o)
		bad := []struct {
			outcome model.Outcome
			amount  int64
		}{
			{model.OutcomeRefundPartial, total},
			{model.OutcomeRefundPartial, 0},
			{model.OutcomeRefundFull, total - 1},
			{model.OutcomeReplacement, 5},
			{model.OutcomeStoreCredit, 0},
		}
		tried := 0
		for _, b := range bad {
			if !e.supports(b.outcome) {
				continue
			}
			tried++
			r, err := e.sandbox.Do(ctx, http.MethodPost, "/_sandbox/resolutions/"+c.ID+"/decide",
				map[string]any{"action": "offer", "offer": map[string]any{"outcome": b.outcome, "amount": b.amount}})
			if err != nil {
				return Fail, err.Error()
			}
			if r.Status != 422 || !strings.Contains(string(r.Body), "invalid_amount") {
				return failf("%s with amount %d on a line worth %d: got %d, want 422 invalid_amount", b.outcome, b.amount, total, r.Status)
			}
		}
		if tried == 0 {
			return Skip, "profile supports none of the outcomes with amount rules"
		}
		return Pass, ""
	}},

	{"counter-limit", "Counters past max_counter_rounds are refused", "5", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		outcome := e.cfg.Outcomes[0]
		for i := 0; i <= e.cfg.MaxCounterRounds; i++ {
			if c, err = e.offer(ctx, c, "1h"); err != nil {
				return Fail, err.Error()
			}
			_, err = e.buyer.Counter(ctx, c.ID, model.Counter{OfferID: c.Offer.OfferID, Outcome: outcome, Amount: 2})
			if i < e.cfg.MaxCounterRounds {
				if err != nil {
					return failf("counter %d of %d refused: %v", i+1, e.cfg.MaxCounterRounds, err)
				}
				continue
			}
			return wantErr(err, 422, "counter_limit")
		}
		return Fail, "unreachable"
	}},

	{"offer-expiry", "An unanswered offer expires and can't be accepted", "6, 11", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		if c, err = e.offer(ctx, c, "1h"); err != nil {
			return Fail, err.Error()
		}
		if err := e.advance(ctx, 61*time.Minute); err != nil {
			return Fail, err.Error()
		}
		got, err := e.buyer.Get(ctx, c.ID)
		if st, d := wantState(got, err, model.StateExpired); st != Pass {
			return st, d
		}
		_, err = e.buyer.Accept(ctx, c.ID, c.Offer.OfferID)
		return wantErr(err, 422, "offer_expired")
	}},

	{"business-deadline", "Business silence escalates to a person", "6", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		if err := e.advance(ctx, time.Duration(e.cfg.Deadlines.RespondMinutes+1)*time.Minute); err != nil {
			return Fail, err.Error()
		}
		got, err := e.buyer.Get(ctx, c.ID)
		return wantState(got, err, model.StateEscalatedToHuman)
	}},

	{"evidence-deadline", "Buyer silence on an info request expires the case", "6", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		if _, err := e.decide(ctx, c.ID, map[string]any{"action": "request_info", "note": "conformance: send a photo"}); err != nil {
			return Fail, err.Error()
		}
		if err := e.advance(ctx, time.Duration(e.cfg.Deadlines.EvidenceMinutes+1)*time.Minute); err != nil {
			return Fail, err.Error()
		}
		got, err := e.buyer.Get(ctx, c.ID)
		return wantState(got, err, model.StateExpired)
	}},

	{"evidence-loop", "Evidence after an info request hands the case back", "5, 9", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		if _, err := e.decide(ctx, c.ID, map[string]any{"action": "request_info"}); err == nil {
			return failf("request_info without a note should be refused")
		}
		if _, err := e.decide(ctx, c.ID, map[string]any{"action": "request_info", "note": "conformance: send a photo"}); err != nil {
			return Fail, err.Error()
		}
		got, err := e.buyer.AddEvidence(ctx, c.ID, []model.Evidence{{
			Type: "photo", URI: "https://conformance.acrp.dev/e/1.jpg", CapturedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			SHA256: "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
		}})
		return wantState(got, err, model.StateRequested)
	}},

	{"withdraw", "Withdraw is terminal", "5", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		got, err := e.buyer.Withdraw(ctx, c.ID)
		if st, d := wantState(got, err, model.StateWithdrawn); st != Pass {
			return st, d
		}
		_, err = e.buyer.Withdraw(ctx, c.ID)
		return wantErr(err, 409, "invalid_transition")
	}},

	{"escalate", "Escalation needs a note and stops agent actions", "5", func(ctx context.Context, e *env) (Status, string) {
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		_, err = e.buyer.Escalate(ctx, c.ID, "")
		if st, d := wantErr(err, 422, "missing_note"); st != Pass {
			return st, "escalate without a note: " + d
		}
		got, err := e.buyer.Escalate(ctx, c.ID, "conformance: buyer asked for a person")
		return wantState(got, err, model.StateEscalatedToHuman)
	}},

	{"replacement-fulfilment", "A replacement must go through fulfilling", "5, 8", func(ctx context.Context, e *env) (Status, string) {
		if !e.supports(model.OutcomeReplacement) {
			return Skip, "profile doesn't offer replacements"
		}
		c, _, err := e.openRecent(ctx)
		if err != nil {
			return Fail, err.Error()
		}
		if c, err = e.decide(ctx, c.ID, map[string]any{"action": "offer", "offer": map[string]any{"outcome": "replacement"}}); err != nil {
			return Fail, err.Error()
		}
		if c, err = e.buyer.Accept(ctx, c.ID, c.Offer.OfferID); err != nil {
			return Fail, err.Error()
		}
		r, err := e.sandbox.Do(ctx, http.MethodPost, "/_sandbox/resolutions/"+c.ID+"/decide", map[string]any{"action": "settle"})
		if err != nil {
			return Fail, err.Error()
		}
		if r.Status != 409 {
			return failf("settling a replacement before fulfilment: got %d, want 409 invalid_transition", r.Status)
		}
		if _, err = e.decide(ctx, c.ID, map[string]any{"action": "begin_fulfilment"}); err != nil {
			return Fail, err.Error()
		}
		if c, err = e.decide(ctx, c.ID, map[string]any{"action": "settle"}); err != nil {
			return Fail, err.Error()
		}
		if c.State != model.StateSettled || !strings.HasPrefix(c.Settlement.ShipmentReference, "test_") {
			return failf("want settled with a test_ shipment_reference, got %s %+v", c.State, c.Settlement)
		}
		return Pass, ""
	}},

	{"order-view", "The buyer can read their order and its substitution report", "substitution 5", func(ctx context.Context, e *env) (Status, string) {
		o := e.order("recent")
		r, err := e.buyer.Do(ctx, http.MethodGet, "/orders/"+o.OrderID, nil)
		if err != nil {
			return Fail, err.Error()
		}
		if r.Status == 404 && len(e.profile.Capabilities["dev.acrp.shopping.substitution"]) == 0 {
			return Skip, "business doesn't serve orders and doesn't declare the substitution extension"
		}
		if r.Status != 200 {
			return failf("GET /orders/%s: status %d", o.OrderID, r.Status)
		}
		var view struct {
			Report json.RawMessage `json:"substitution_report"`
		}
		_ = json.Unmarshal(r.Body, &view)
		if len(view.Report) > 0 && string(view.Report) != "null" {
			if err := e.schema.SubstitutionReport(view.Report); err != nil {
				return failf("substitution_report fails the schema: %v", err)
			}
		}
		if other := e.order("other_buyer"); other != nil {
			if r, err := e.buyer.Do(ctx, http.MethodGet, "/orders/"+other.OrderID, nil); err != nil || r.Status != 404 {
				return failf("another buyer's order must be 404")
			}
		}
		return Pass, ""
	}},

	{"webhooks", "Every state change sends a signed event", "13", checkWebhooks},
}

func checkWebhooks(ctx context.Context, e *env) (Status, string) {
	if e.opt.WebhookListen == "" || e.opt.WebhookURL == "" {
		return Skip, "pass -webhook-listen and -webhook-url to test webhooks"
	}
	var keys []httpsig.JWK
	for _, raw := range e.profile.SigningKeys {
		var k httpsig.JWK
		if json.Unmarshal(raw, &k) == nil {
			keys = append(keys, k)
		}
	}
	type got struct {
		typ, id string
		err     error
	}
	events := make(chan got, 16)
	ln, err := net.Listen("tcp", e.opt.WebhookListen)
	if err != nil {
		return Fail, "listen: " + err.Error()
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		g := got{err: httpsig.Verify(r, body, e.opt.WebhookURL, keys, time.Now(), 5*time.Minute)}
		var ev struct {
			ID         string          `json:"id"`
			Type       string          `json:"type"`
			CreatedAt  string          `json:"created_at"`
			Resolution json.RawMessage `json:"resolution"`
		}
		if g.err == nil {
			if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" || ev.CreatedAt == "" {
				g.err = fmt.Errorf("event envelope needs id, type, created_at and resolution")
			} else if err := e.schema.Resolution(ev.Resolution); err != nil {
				g.err = fmt.Errorf("event resolution fails the schema: %v", err)
			}
		}
		g.typ, g.id = ev.Type, ev.ID
		select {
		case events <- g:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	})}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close(); wg.Wait() }()

	r, err := e.sandbox.Do(ctx, http.MethodPost, "/_sandbox/webhooks", map[string]any{"url": e.opt.WebhookURL})
	if err != nil || r.Status != 200 {
		return failf("register webhook: %v %v", err, r)
	}
	c, _, err := e.openRecent(ctx)
	if err != nil {
		return Fail, err.Error()
	}
	if _, err := e.buyer.Withdraw(ctx, c.ID); err != nil {
		return Fail, err.Error()
	}
	want := []string{"resolution.requested", "resolution.withdrawn"}
	var seen []string
	ids := map[string]bool{}
	timeout := time.After(10 * time.Second)
	for len(seen) < len(want) {
		select {
		case g := <-events:
			if g.err != nil {
				return failf("event %s: %v", g.typ, g.err)
			}
			if ids[g.id] {
				continue
			}
			ids[g.id] = true
			seen = append(seen, g.typ)
		case <-timeout:
			return failf("got events %v within 10s, want %v", seen, want)
		}
	}
	if !slices.Equal(seen, want) {
		return failf("events %v, want %v", seen, want)
	}
	return Pass, ""
}
