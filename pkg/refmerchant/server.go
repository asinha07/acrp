// Package refmerchant is a reference business that implements the ACRP
// resolution capability and the substitution extension over REST, with an
// in-memory store, mock perishable orders, bearer-token auth, signed webhooks,
// an automatic decision policy and the sandbox contract from spec section 14.
package refmerchant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/asinha07/acrp/pkg/httpsig"
	"github.com/asinha07/acrp/pkg/model"
	"github.com/asinha07/acrp/pkg/statemachine"
)

// Names and versions served in the profile.
const (
	CapabilityName  = "dev.acrp.shopping.resolution"
	ExtensionName   = "dev.acrp.shopping.substitution"
	ScopeRead       = CapabilityName + ":read"
	ScopeManage     = CapabilityName + ":manage"
	SpecVersion     = "2026-12-18"
	UCPVersion      = "2026-04-08"
	EnvSandbox      = "sandbox"
	EnvProduction   = "production"
	sandboxRefStart = "test_"
)

// Sandbox credentials for the demo buyers.
const (
	TokenAlice         = "test_buyer_alice"
	TokenAliceReadOnly = "test_readonly_alice"
	TokenBob           = "test_buyer_bob"
)

// Principal is who a bearer token acts for.
type Principal struct {
	Buyer  string
	Scopes []string
}

// DefaultConfig is the reference merchant's capability config.
func DefaultConfig() model.Config {
	return model.Config{
		ReasonCodes: []model.ReasonCode{
			model.ReasonMissingItem, model.ReasonWrongItem, model.ReasonDamaged, model.ReasonQualityIssue,
			model.ReasonWeightShort, model.ReasonLateDelivery, model.ReasonNotDelivered,
			model.ReasonSubstitutionOutOfTolerance,
		},
		Outcomes:         []model.Outcome{model.OutcomeRefundFull, model.OutcomeRefundPartial, model.OutcomeReplacement, model.OutcomeStoreCredit},
		WindowHours:      48,
		MaxCounterRounds: 2,
		Deadlines:        model.Deadlines{RespondMinutes: 240, EvidenceMinutes: 1440, FulfilMinutes: 4320},
	}
}

// SandboxTokens returns the demo credentials.
func SandboxTokens() map[string]Principal {
	return map[string]Principal{
		TokenAlice:         {Buyer: BuyerAlice, Scopes: []string{ScopeRead, ScopeManage}},
		TokenAliceReadOnly: {Buyer: BuyerAlice, Scopes: []string{ScopeRead}},
		TokenBob:           {Buyer: BuyerBob, Scopes: []string{ScopeRead, ScopeManage}},
	}
}

// Options configure a Server.
type Options struct {
	Config     model.Config
	Policy     Policy
	Clock      Clock
	Sandbox    bool                 // serve /_sandbox endpoints; needs a FakeClock to move time
	Tokens     map[string]Principal // bearer token -> buyer; defaults to SandboxTokens
	Webhooks   []string             // URLs that receive every event
	SigningKey *httpsig.Key         // generated when nil
	Logger     *log.Logger
}

// Server is the reference merchant.
type Server struct {
	opt        Options
	m          *statemachine.Machine
	key        *httpsig.Key
	mu         sync.Mutex
	orders     map[string]*Order
	cases      map[string]*model.Resolution
	owners     map[string]string // case id -> buyer
	hooks      []string
	autoDecide bool
	seq        int
	offerSeq   int
	eventSeq   int
	client     *http.Client
	mux        *http.ServeMux
}

// New builds a server with seeded orders.
func New(opt Options) (*Server, error) {
	if opt.Clock == nil {
		opt.Clock = RealClock{}
	}
	if opt.Logger == nil {
		opt.Logger = log.Default()
	}
	if opt.Config.ReasonCodes == nil {
		opt.Config = DefaultConfig()
	}
	if opt.Sandbox {
		opt.Config.Environment = EnvSandbox
	} else if opt.Config.Environment == "" {
		opt.Config.Environment = EnvProduction
	}
	if opt.Policy == (Policy{}) {
		opt.Policy = DefaultPolicy()
	}
	if opt.Tokens == nil {
		opt.Tokens = SandboxTokens()
	}
	key := opt.SigningKey
	if key == nil {
		var err error
		if key, err = httpsig.NewKey("refmerchant-1"); err != nil {
			return nil, err
		}
	}
	s := &Server{opt: opt, m: statemachine.New(opt.Config), key: key, client: &http.Client{Timeout: 2 * time.Second}}
	s.reset(true)
	s.routes()
	return s, nil
}

func (s *Server) reset(auto bool) {
	s.orders = SeedOrders(s.opt.Clock.Now())
	s.cases = map[string]*model.Resolution{}
	s.owners = map[string]string{}
	s.hooks = slices.Clone(s.opt.Webhooks)
	s.autoDecide = auto
	s.seq, s.offerSeq = 0, 0
}

// ServeHTTP makes Server an http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) routes() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/ucp", s.profile)
	mux.HandleFunc("GET /orders/{id}", s.auth(ScopeRead, s.getOrder))
	mux.HandleFunc("POST /resolutions", s.auth(ScopeManage, s.open))
	mux.HandleFunc("GET /resolutions/{id}", s.auth(ScopeRead, s.withCase(func(*model.Resolution, *http.Request) (int, error) { return http.StatusOK, nil })))
	mux.HandleFunc("POST /resolutions/{id}/evidence", s.auth(ScopeManage, s.withCase(s.addEvidence)))
	mux.HandleFunc("POST /resolutions/{id}/accept", s.auth(ScopeManage, s.withCase(s.accept)))
	mux.HandleFunc("POST /resolutions/{id}/counter", s.auth(ScopeManage, s.withCase(s.counter)))
	mux.HandleFunc("POST /resolutions/{id}/withdraw", s.auth(ScopeManage, s.withCase(s.withdraw)))
	mux.HandleFunc("POST /resolutions/{id}/escalate", s.auth(ScopeManage, s.withCase(s.escalate)))
	if s.opt.Sandbox {
		mux.HandleFunc("GET /_sandbox/fixtures", s.sbFixtures)
		mux.HandleFunc("POST /_sandbox/reset", s.sbReset)
		mux.HandleFunc("POST /_sandbox/clock", s.sbClock)
		mux.HandleFunc("POST /_sandbox/webhooks", s.sbWebhooks)
		mux.HandleFunc("POST /_sandbox/resolutions/{id}/decide", s.sbDecide)
	}
	s.mux = mux
}

// ---- auth ----

type ctxKey struct{}

func (s *Server) auth(scope string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		p, known := s.opt.Tokens[strings.TrimSpace(tok)]
		if !ok || !known {
			w.Header().Set("WWW-Authenticate", `Bearer realm="ucp"`)
			writeErr(w, http.StatusUnauthorized, "unauthenticated", "a valid bearer token is required")
			return
		}
		if !slices.Contains(p.Scopes, scope) {
			writeErr(w, http.StatusForbidden, "insufficient_scope", "this action needs "+scope)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	}
}

func buyer(r *http.Request) string { return r.Context().Value(ctxKey{}).(Principal).Buyer }

// ---- profile and orders ----

func (s *Server) profile(w http.ResponseWriter, _ *http.Request) {
	ucp := func(name string) map[string]any {
		return map[string]any{
			"version": UCPVersion,
			"spec":    "https://ucp.dev/" + UCPVersion + "/specification/" + name,
			"schema":  "https://ucp.dev/" + UCPVersion + "/schemas/shopping/" + name + ".json",
		}
	}
	idl := map[string]any{"version": UCPVersion, "config": map[string]any{"scopes": []string{ScopeRead, ScopeManage}}}
	writeJSON(w, http.StatusOK, map[string]any{
		"ucp":          map[string]any{"version": UCPVersion},
		"signing_keys": []httpsig.JWK{s.key.PublicJWK()},
		"capabilities": map[string]any{
			"dev.ucp.shopping.order":          []any{ucp("order")},
			"dev.ucp.common.identity_linking": []any{idl},
			CapabilityName: []any{map[string]any{
				"version": SpecVersion,
				"spec":    "https://acrp.dev/" + SpecVersion + "/specification/resolution",
				"schema":  "https://acrp.dev/" + SpecVersion + "/schemas/shopping/resolution.json",
				"config":  s.opt.Config,
			}},
			ExtensionName: []any{map[string]any{
				"version": SpecVersion,
				"spec":    "https://acrp.dev/" + SpecVersion + "/specification/substitution",
				"schema":  "https://acrp.dev/" + SpecVersion + "/schemas/shopping/substitution.json",
				"extends": []string{"dev.ucp.shopping.cart", "dev.ucp.shopping.checkout", "dev.ucp.shopping.order"},
			}},
		},
	})
}

func (s *Server) getOrder(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.orders[r.PathValue("id")]
	if !ok || o.Customer != buyer(r) {
		writeErr(w, http.StatusNotFound, "not_found", "order not found")
		return
	}
	writeJSON(w, http.StatusOK, o.OrderView)
}

// ---- buyer actions ----

type openBody struct {
	OrderID          string           `json:"order_id"`
	ReasonCode       model.ReasonCode `json:"reason_code"`
	RequestedOutcome model.Outcome    `json:"requested_outcome"`
	Lines            []model.Line     `json:"lines"`
	Evidence         []model.Evidence `json:"evidence"`
	MandateRef       string           `json:"mandate_ref"`
}

func (s *Server) open(w http.ResponseWriter, r *http.Request) {
	var b openBody
	if !decode(w, r, &b) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.opt.Clock.Now()
	o, ok := s.orders[b.OrderID]
	if !ok || o.Customer != buyer(r) {
		writeErr(w, http.StatusNotFound, "not_found", "order not found")
		return
	}
	for _, l := range b.Lines {
		ol, ok := o.Line(l.LineID)
		if !ok || l.Quantity > ol.Quantity {
			writeErr(w, http.StatusUnprocessableEntity, statemachine.CodeInvalidInput, fmt.Sprintf("line %s: not on the order or quantity above %d", l.LineID, ol.Quantity))
			return
		}
	}
	delivered := o.SlotEnd
	if o.DeliveredAt != nil {
		delivered = *o.DeliveredAt
	}
	c, err := s.m.Open(statemachine.OpenInput{
		ID: fmt.Sprintf("res_%d", s.seq+1), OrderID: o.ID, DeliveredAt: delivered,
		ReasonCode: b.ReasonCode, RequestedOutcome: b.RequestedOutcome, Lines: b.Lines,
		Currency: o.Currency, Evidence: b.Evidence, MandateRef: b.MandateRef,
	}, now)
	if err != nil {
		writeMachineErr(w, err)
		return
	}
	s.seq++
	s.cases[c.ID] = c
	s.owners[c.ID] = buyer(r)
	s.notify(c)
	s.businessTurn(c, now)
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) addEvidence(c *model.Resolution, r *http.Request) (int, error) {
	var b struct {
		Evidence []model.Evidence `json:"evidence"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		return 0, badJSON(err)
	}
	now := s.opt.Clock.Now()
	wasInfo := c.State == model.StateInfoNeeded
	if err := s.m.AddEvidence(c, b.Evidence, now); err != nil {
		return 0, err
	}
	if wasInfo {
		s.notify(c)
		s.businessTurn(c, now)
	}
	return http.StatusOK, nil
}

func (s *Server) accept(c *model.Resolution, r *http.Request) (int, error) {
	var b struct {
		OfferID string `json:"offer_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		return 0, badJSON(err)
	}
	now := s.opt.Clock.Now()
	if c.State == model.StateExpired && c.Offer != nil && b.OfferID == c.Offer.OfferID {
		return 0, &statemachine.Error{Code: statemachine.CodeOfferExpired, Msg: "offer expired at " + c.Offer.ExpiresAt.Format(time.RFC3339)}
	}
	if err := s.m.Accept(c, b.OfferID, now); err != nil {
		return 0, err
	}
	s.notify(c)
	if s.autoDecide {
		s.fulfil(c, now)
	}
	return http.StatusOK, nil
}

func (s *Server) counter(c *model.Resolution, r *http.Request) (int, error) {
	var b model.Counter
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		return 0, badJSON(err)
	}
	now := s.opt.Clock.Now()
	if err := s.m.MakeCounter(c, b, now); err != nil {
		return 0, err
	}
	s.notify(c)
	s.businessTurn(c, now)
	return http.StatusOK, nil
}

func (s *Server) withdraw(c *model.Resolution, _ *http.Request) (int, error) {
	if err := s.m.Withdraw(c, s.opt.Clock.Now()); err != nil {
		return 0, err
	}
	s.notify(c)
	return http.StatusOK, nil
}

func (s *Server) escalate(c *model.Resolution, r *http.Request) (int, error) {
	var b struct {
		Note string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		return 0, badJSON(err)
	}
	if err := s.m.Escalate(c, model.ActorBuyerAgent, b.Note, s.opt.Clock.Now()); err != nil {
		return 0, err
	}
	s.notify(c)
	return http.StatusOK, nil
}

// ---- business side ----

// businessTurn lets the policy answer a case that is waiting on the business.
func (s *Server) businessTurn(c *model.Resolution, now time.Time) {
	if !s.autoDecide {
		return
	}
	o := s.orders[c.OrderID]
	var mv Move
	switch c.State {
	case model.StateRequested:
		mv = s.opt.Policy.OnRequested(c, o)
	case model.StateCountered:
		mv = s.opt.Policy.OnCountered(c, o)
	default:
		return
	}
	var err error
	switch mv.Kind {
	case MoveOffer:
		err = s.makeOffer(c, mv.Offer, mv.LinesTotal, s.opt.Policy.OfferTTL, now)
	case MoveRequestInfo:
		err = s.m.RequestInfo(c, mv.Note, now)
	case MoveReject:
		err = s.m.Reject(c, mv.Note, now)
	default:
		return
	}
	if err != nil {
		// A policy bug must never leave a case stuck: hand it to a person.
		s.opt.Logger.Printf("policy move on %s refused: %v", c.ID, err)
		_ = s.m.Escalate(c, model.ActorBusiness, "Automatic decision failed: "+err.Error(), now)
	}
	s.notify(c)
}

func (s *Server) makeOffer(c *model.Resolution, o model.Offer, linesTotal int64, ttl time.Duration, now time.Time) error {
	s.offerSeq++
	o.OfferID = fmt.Sprintf("off_%d", s.offerSeq)
	o.ExpiresAt = now.Add(ttl)
	return s.m.MakeOffer(c, o, linesTotal, now)
}

func (s *Server) ref(prefix, id string) string {
	if s.opt.Sandbox {
		return sandboxRefStart + prefix + "_" + id
	}
	return prefix + "_" + id
}

// settlement builds the settlement for the accepted offer, with the
// reference its outcome needs.
func (s *Server) settlement(c *model.Resolution, now time.Time) model.Settlement {
	st := model.Settlement{Outcome: c.Offer.Outcome, Amount: c.Offer.Amount, SettledAt: now}
	switch c.Offer.Outcome {
	case model.OutcomeStoreCredit:
		st.CreditReference = s.ref("cred", c.ID)
	case model.OutcomeReplacement:
		st.ShipmentReference = s.ref("shp", c.ID)
	default:
		st.PSPReference = s.ref("rfnd", c.ID)
	}
	return st
}

// fulfil settles money outcomes at once and starts shipments for
// replacements; a replacement settles when the sandbox marks it delivered.
func (s *Server) fulfil(c *model.Resolution, now time.Time) {
	var err error
	if c.Offer.NeedsFulfilment() {
		err = s.m.BeginFulfilment(c, now)
	} else {
		err = s.m.Settle(c, s.settlement(c, now), now)
	}
	if err != nil {
		s.opt.Logger.Printf("fulfil %s: %v", c.ID, err)
		return
	}
	s.notify(c)
}

// ---- sandbox ----

// FixtureOrder is an order the conformance suite can use, tagged by role.
type FixtureOrder struct {
	Role    string              `json:"role"`
	OrderID string              `json:"order_id"`
	Lines   []model.OrderedLine `json:"lines"`
}

// Fixtures is the GET /_sandbox/fixtures response.
type Fixtures struct {
	BuyerToken    string         `json:"buyer_token"`
	ReadOnlyToken string         `json:"read_only_token"`
	Orders        []FixtureOrder `json:"orders"`
}

func (s *Server) sbFixtures(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := Fixtures{BuyerToken: TokenAlice, ReadOnlyToken: TokenAliceReadOnly}
	for _, x := range []struct{ role, id string }{{"recent", "ord_missing"}, {"outside_window", "ord_old"}, {"other_buyer", "ord_bob"}} {
		f.Orders = append(f.Orders, FixtureOrder{Role: x.role, OrderID: x.id, Lines: s.orders[x.id].Lines})
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) sbReset(w http.ResponseWriter, r *http.Request) {
	b := struct {
		AutoDecide *bool `json:"auto_decide"`
	}{}
	if r.ContentLength != 0 && !decode(w, r, &b) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Every run starts from the same moment, so scenarios and conformance
	// runs see the same dates however many ran before them.
	if fc, ok := s.opt.Clock.(*FakeClock); ok {
		fc.Reset()
	}
	s.reset(b.AutoDecide == nil || *b.AutoDecide)
	writeJSON(w, http.StatusOK, map[string]any{"now": s.opt.Clock.Now(), "auto_decide": s.autoDecide})
}

func (s *Server) sbClock(w http.ResponseWriter, r *http.Request) {
	fc, ok := s.opt.Clock.(*FakeClock)
	if !ok {
		writeErr(w, http.StatusConflict, "real_clock", "this sandbox is running on the real clock")
		return
	}
	var b struct {
		Advance string `json:"advance"`
	}
	if !decode(w, r, &b) {
		return
	}
	d, err := time.ParseDuration(b.Advance)
	if err != nil || d < 0 {
		writeErr(w, http.StatusBadRequest, "bad_duration", "advance must be a positive Go duration such as 5h or 30m")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fc.Advance(d)
	now := fc.Now()
	changed := []string{}
	for _, c := range s.sortedCases() {
		if s.m.Tick(c, now) {
			s.notify(c)
			changed = append(changed, c.ID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"now": now, "changed": changed})
}

func (s *Server) sbWebhooks(w http.ResponseWriter, r *http.Request) {
	var b struct {
		URL string `json:"url"`
	}
	if !decode(w, r, &b) {
		return
	}
	if !strings.HasPrefix(b.URL, "http://") && !strings.HasPrefix(b.URL, "https://") {
		writeErr(w, http.StatusBadRequest, "bad_url", "url must be http or https")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.hooks, b.URL) {
		s.hooks = append(s.hooks, b.URL)
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhooks": s.hooks})
}

// DecideBody is the POST /_sandbox/resolutions/{id}/decide request.
type DecideBody struct {
	Action string `json:"action"`
	Note   string `json:"note"`
	Offer  *struct {
		Outcome        model.Outcome `json:"outcome"`
		Amount         int64         `json:"amount"`
		Lines          []model.Line  `json:"lines"`
		PickupRequired bool          `json:"pickup_required"`
		ExpiresIn      string        `json:"expires_in"`
		Note           string        `json:"note"`
	} `json:"offer"`
}

func (s *Server) sbDecide(w http.ResponseWriter, r *http.Request) {
	var b DecideBody
	if !decode(w, r, &b) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.cases[r.PathValue("id")]
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "resolution not found")
		return
	}
	now := s.opt.Clock.Now()
	if s.m.Tick(c, now) {
		s.notify(c)
	}
	var err error
	switch b.Action {
	case "offer":
		if b.Offer == nil {
			writeErr(w, http.StatusBadRequest, "bad_json", "offer is required")
			return
		}
		ttl := 12 * time.Hour
		if b.Offer.ExpiresIn != "" {
			if ttl, err = time.ParseDuration(b.Offer.ExpiresIn); err != nil {
				writeErr(w, http.StatusBadRequest, "bad_duration", "expires_in must be a Go duration")
				return
			}
		}
		lines := b.Offer.Lines
		if len(lines) == 0 {
			lines = c.Lines
		}
		o := model.Offer{Outcome: b.Offer.Outcome, Amount: b.Offer.Amount, Lines: lines, PickupRequired: b.Offer.PickupRequired, Note: b.Offer.Note}
		err = s.makeOffer(c, o, LinesTotal(s.orders[c.OrderID], lines), ttl, now)
	case "request_info":
		err = s.m.RequestInfo(c, b.Note, now)
	case "reject":
		err = s.m.Reject(c, b.Note, now)
	case "begin_fulfilment":
		err = s.m.BeginFulfilment(c, now)
	case "escalate":
		err = s.m.Escalate(c, model.ActorBusiness, b.Note, now)
	case "settle":
		if c.Offer == nil {
			err = &statemachine.Error{Code: statemachine.CodeInvalidTransition, Msg: "no accepted offer to settle"}
			break
		}
		err = s.m.Settle(c, s.settlement(c, now), now)
	default:
		writeErr(w, http.StatusBadRequest, "bad_action", "action must be offer, request_info, reject, begin_fulfilment, settle or escalate")
		return
	}
	if err != nil {
		writeMachineErr(w, err)
		return
	}
	s.notify(c)
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) sortedCases() []*model.Resolution {
	ids := make([]string, 0, len(s.cases))
	for id := range s.cases {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*model.Resolution, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.cases[id])
	}
	return out
}

// ---- webhooks ----

// Event is the webhook body from spec section 13.
type Event struct {
	ID         string            `json:"id"`
	Type       string            `json:"type"`
	CreatedAt  time.Time         `json:"created_at"`
	Resolution *model.Resolution `json:"resolution"`
}

// notify sends a signed resolution.<state> event to every webhook URL.
// Delivery is best effort with no retries; spec section 13 asks real
// businesses to retry for 24 hours.
func (s *Server) notify(c *model.Resolution) {
	if len(s.hooks) == 0 {
		return
	}
	s.eventSeq++
	now := s.opt.Clock.Now()
	body, _ := json.Marshal(Event{ID: fmt.Sprintf("evt_%d", s.eventSeq), Type: "resolution." + string(c.State), CreatedAt: now, Resolution: c})
	for _, u := range s.hooks {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			// Signatures carry real time, so receivers can check freshness
			// even while the sandbox clock has been moved forward.
			if err = httpsig.Sign(req, body, u, s.key, time.Now()); err == nil {
				var resp *http.Response
				if resp, err = s.client.Do(req); err == nil {
					_, _ = io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
				}
			}
		}
		if err != nil {
			s.opt.Logger.Printf("webhook %s: %v", u, err)
		}
		cancel()
	}
}

// ---- plumbing ----

type caseHandler func(c *model.Resolution, r *http.Request) (int, error)

// withCase loads the buyer's case, applies deadlines, runs h, and writes the
// case back. Another buyer's case is reported as not found.
func (s *Server) withCase(h caseHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		id := r.PathValue("id")
		c, ok := s.cases[id]
		if !ok || s.owners[id] != buyer(r) {
			writeErr(w, http.StatusNotFound, "not_found", "resolution not found")
			return
		}
		if s.m.Tick(c, s.opt.Clock.Now()) {
			s.notify(c)
		}
		status, err := h(c, r)
		if err != nil {
			writeMachineErr(w, err)
			return
		}
		writeJSON(w, status, c)
	}
}

type jsonErr struct{ err error }

func (e jsonErr) Error() string { return e.err.Error() }

func badJSON(err error) error { return jsonErr{err} }

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json", err.Error())
		return false
	}
	return true
}

func writeMachineErr(w http.ResponseWriter, err error) {
	var je jsonErr
	if errors.As(err, &je) {
		writeErr(w, http.StatusBadRequest, "bad_json", je.Error())
		return
	}
	var e *statemachine.Error
	if !errors.As(err, &e) {
		writeErr(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	status := http.StatusUnprocessableEntity
	if e.Code == statemachine.CodeInvalidTransition || e.Code == statemachine.CodeStaleOffer {
		status = http.StatusConflict
	}
	writeErr(w, status, e.Code, e.Msg)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"code": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
