package statemachine

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/asinha07/acrp/pkg/model"
)

var t0 = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

func cfg() model.Config {
	return model.Config{
		ReasonCodes: []model.ReasonCode{model.ReasonWeightShort, model.ReasonMissingItem, model.ReasonDamaged},
		Outcomes:    []model.Outcome{model.OutcomeRefundFull, model.OutcomeRefundPartial, model.OutcomeReplacement, model.OutcomeStoreCredit},
		WindowHours: 48,
		Deadlines:   model.Deadlines{RespondMinutes: 240, EvidenceMinutes: 1440, FulfilMinutes: 4320},
	}
}

func lines() []model.Line { return []model.Line{{LineID: "l1", Quantity: 1}} }

const goodHash = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

func open(t *testing.T, m *Machine) *model.Resolution {
	t.Helper()
	r, err := m.Open(OpenInput{
		ID: "res_1", OrderID: "ord_1", DeliveredAt: t0.Add(-2 * time.Hour),
		ReasonCode: model.ReasonWeightShort, RequestedOutcome: model.OutcomeRefundPartial,
		Lines: lines(), Currency: "INR",
	}, t0)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return r
}

func offer(id string, o model.Outcome, amt int64, exp time.Time) model.Offer {
	return model.Offer{OfferID: id, Outcome: o, Amount: amt, Lines: lines(), ExpiresAt: exp}
}

func code(t *testing.T, err error) string {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want *Error, got %v", err)
	}
	return e.Code
}

func clone(t *testing.T, r *model.Resolution) *model.Resolution {
	t.Helper()
	b, _ := json.Marshal(r)
	var c model.Resolution
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

func TestPartialRefundWithCounter(t *testing.T) {
	m := New(cfg())
	r := open(t, m)
	if r.State != model.StateRequested || r.DeadlineAt == nil || !r.DeadlineAt.Equal(t0.Add(240*time.Minute)) {
		t.Fatalf("after open: state %s deadline %v", r.State, r.DeadlineAt)
	}
	must(t, m.MakeOffer(r, offer("off_1", model.OutcomeRefundPartial, 3000, t0.Add(12*time.Hour)), 30000, t0.Add(15*time.Minute)))
	must(t, m.MakeCounter(r, model.Counter{OfferID: "off_1", Outcome: model.OutcomeRefundPartial, Amount: 4200, Note: "14% under weight"}, t0.Add(17*time.Minute)))
	must(t, m.MakeOffer(r, offer("off_2", model.OutcomeRefundPartial, 4200, t0.Add(12*time.Hour)), 30000, t0.Add(35*time.Minute)))
	if code(t, m.Accept(r, "off_1", t0.Add(36*time.Minute))) != CodeStaleOffer {
		t.Fatal("old offer should be stale")
	}
	must(t, m.Accept(r, "off_2", t0.Add(36*time.Minute)))
	if code(t, m.BeginFulfilment(r, t0.Add(40*time.Minute))) != CodeInvalidTransition {
		t.Fatal("refund needs no fulfilment")
	}
	must(t, m.Settle(r, model.Settlement{Outcome: model.OutcomeRefundPartial, Amount: 4200, PSPReference: "rfnd_1"}, t0.Add(50*time.Minute)))

	if r.State != model.StateSettled || r.CounterRounds != 1 || len(r.History) != 6 || r.DeadlineAt != nil {
		t.Fatalf("end: state %s rounds %d history %d deadline %v", r.State, r.CounterRounds, len(r.History), r.DeadlineAt)
	}
	if p := os.Getenv("ACRP_DUMP"); p != "" {
		b, _ := json.MarshalIndent(r, "", "  ")
		must(t, os.WriteFile(p, b, 0o644))
	}
}

func TestReplacementGoesThroughFulfilment(t *testing.T) {
	m := New(cfg())
	r := open(t, m)
	must(t, m.MakeOffer(r, offer("off_1", model.OutcomeReplacement, 0, t0.Add(time.Hour)), 30000, t0))
	must(t, m.Accept(r, "off_1", t0.Add(time.Minute)))
	s := model.Settlement{Outcome: model.OutcomeReplacement, ShipmentReference: "shp_1"}
	if code(t, m.Settle(r, s, t0.Add(2*time.Minute))) != CodeInvalidTransition {
		t.Fatal("replacement must go through fulfilling")
	}
	must(t, m.BeginFulfilment(r, t0.Add(3*time.Minute)))
	if code(t, m.Settle(r, model.Settlement{Outcome: model.OutcomeReplacement}, t0.Add(4*time.Minute))) != CodeMissingReference {
		t.Fatal("shipment reference required")
	}
	must(t, m.Settle(r, s, t0.Add(5*time.Minute)))
	if r.State != model.StateSettled || r.Settlement.SettledAt.IsZero() {
		t.Fatalf("state %s", r.State)
	}
}

func TestOpenRules(t *testing.T) {
	m := New(cfg())
	base := OpenInput{ID: "r", OrderID: "o", DeliveredAt: t0, ReasonCode: model.ReasonDamaged, Lines: lines(), Currency: "INR"}
	cases := []struct {
		name string
		edit func(*OpenInput)
		now  time.Time
		want string
	}{
		{"unsupported reason", func(in *OpenInput) { in.ReasonCode = model.ReasonChangedMind }, t0, CodeUnsupportedReason},
		{"unsupported outcome", func(in *OpenInput) { in.RequestedOutcome = "cash" }, t0, CodeUnsupportedOutcome},
		{"outside window", func(in *OpenInput) {}, t0.Add(49 * time.Hour), CodeOutsideWindow},
		{"no lines", func(in *OpenInput) { in.Lines = nil }, t0, CodeInvalidInput},
		{"zero quantity", func(in *OpenInput) { in.Lines = []model.Line{{LineID: "l1"}} }, t0, CodeInvalidInput},
		{"duplicate line", func(in *OpenInput) { in.Lines = []model.Line{{LineID: "l1", Quantity: 1}, {LineID: "l1", Quantity: 1}} }, t0, CodeInvalidInput},
		{"unknown evidence type", func(in *OpenInput) {
			in.Evidence = []model.Evidence{{Type: "selfie", URI: "https://x/e.jpg", SHA256: goodHash, CapturedAt: t0}}
		}, t0, CodeInvalidInput},
		{"relative evidence uri", func(in *OpenInput) {
			in.Evidence = []model.Evidence{{Type: "photo", URI: "e.jpg", SHA256: goodHash, CapturedAt: t0}}
		}, t0, CodeInvalidInput},
		{"bad evidence hash", func(in *OpenInput) {
			in.Evidence = []model.Evidence{{Type: "photo", URI: "https://x/e.jpg", SHA256: "ab", CapturedAt: t0}}
		}, t0, CodeInvalidInput},
		{"evidence without time", func(in *OpenInput) {
			in.Evidence = []model.Evidence{{Type: "photo", URI: "https://x/e.jpg", SHA256: goodHash}}
		}, t0, CodeInvalidInput},
		{"bad measurement unit", func(in *OpenInput) {
			in.Evidence = []model.Evidence{{Type: "weight_reading", URI: "https://x/e.jpg", SHA256: goodHash, CapturedAt: t0, Measurement: &model.Measurement{Value: 400, Unit: "lbs"}}}
		}, t0, CodeInvalidInput},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := base
			c.edit(&in)
			_, err := m.Open(in, c.now)
			if got := code(t, err); got != c.want {
				t.Fatalf("got %s want %s", got, c.want)
			}
		})
	}
}

func TestAmountRules(t *testing.T) {
	cases := []struct {
		o   model.Outcome
		amt int64
		ok  bool
	}{
		{model.OutcomeRefundFull, 30000, true},
		{model.OutcomeRefundFull, 29999, false},
		{model.OutcomeRefundPartial, 1, true},
		{model.OutcomeRefundPartial, 0, false},
		{model.OutcomeRefundPartial, 30000, false},
		{model.OutcomeStoreCredit, 50000, true},
		{model.OutcomeStoreCredit, 0, false},
		{model.OutcomeReplacement, 0, true},
		{model.OutcomeReplacement, 100, false},
	}
	for _, c := range cases {
		m := New(cfg())
		r := open(t, m)
		err := m.MakeOffer(r, offer("off", c.o, c.amt, t0.Add(time.Hour)), 30000, t0)
		if c.ok && err != nil {
			t.Errorf("%s %d: unexpected %v", c.o, c.amt, err)
		}
		if !c.ok && code(t, err) != CodeInvalidAmount {
			t.Errorf("%s %d: want invalid_amount", c.o, c.amt)
		}
	}
}

func TestCounterLimit(t *testing.T) {
	m := New(cfg()) // default 2 rounds
	r := open(t, m)
	exp := t0.Add(time.Hour)
	for i, id := range []string{"a", "b"} {
		must(t, m.MakeOffer(r, offer(id, model.OutcomeRefundPartial, 1000, exp), 30000, t0))
		must(t, m.MakeCounter(r, model.Counter{OfferID: id, Outcome: model.OutcomeRefundPartial, Amount: 2000}, t0))
		if r.CounterRounds != i+1 {
			t.Fatalf("rounds %d", r.CounterRounds)
		}
	}
	must(t, m.MakeOffer(r, offer("c", model.OutcomeRefundPartial, 1500, exp), 30000, t0))
	if code(t, m.MakeCounter(r, model.Counter{OfferID: "c", Outcome: model.OutcomeRefundPartial, Amount: 2000}, t0)) != CodeCounterLimit {
		t.Fatal("third counter should be refused")
	}
}

func TestInfoLoopAndNotes(t *testing.T) {
	m := New(cfg())
	r := open(t, m)
	if code(t, m.RequestInfo(r, "", t0)) != CodeMissingNote {
		t.Fatal("note required")
	}
	must(t, m.RequestInfo(r, "photo of the scale reading", t0))
	if !r.DeadlineAt.Equal(t0.Add(1440 * time.Minute)) {
		t.Fatalf("evidence deadline %v", r.DeadlineAt)
	}
	ev := model.Evidence{Type: "weight_reading", URI: "https://x/e.jpg", SHA256: goodHash, CapturedAt: t0}
	must(t, m.AddEvidence(r, []model.Evidence{ev}, t0.Add(time.Hour)))
	if r.State != model.StateRequested || len(r.Evidence) != 1 {
		t.Fatalf("state %s evidence %d", r.State, len(r.Evidence))
	}
	if code(t, m.Reject(r, "", t0)) != CodeMissingNote {
		t.Fatal("reject needs a note")
	}
}

func TestDeadlines(t *testing.T) {
	m := New(cfg())

	// Business silence escalates.
	r := open(t, m)
	if m.Tick(r, t0.Add(239*time.Minute)) {
		t.Fatal("too early")
	}
	if !m.Tick(r, t0.Add(240*time.Minute)) || r.State != model.StateEscalatedToHuman {
		t.Fatalf("want escalated, got %s", r.State)
	}

	// Buyer silence on an offer expires.
	r = open(t, m)
	must(t, m.MakeOffer(r, offer("o", model.OutcomeStoreCredit, 500, t0.Add(time.Hour)), 30000, t0))
	if code(t, m.Accept(r, "o", t0.Add(time.Hour))) != CodeOfferExpired {
		t.Fatal("accept at expiry should fail")
	}
	if !m.Tick(r, t0.Add(time.Hour)) || r.State != model.StateExpired {
		t.Fatalf("want expired, got %s", r.State)
	}

	// Buyer silence on an info request expires.
	r = open(t, m)
	must(t, m.RequestInfo(r, "need a photo", t0))
	m.Tick(r, t0.Add(25*time.Hour))
	if r.State != model.StateExpired {
		t.Fatalf("want expired, got %s", r.State)
	}
}

func TestRefusedActionsLeaveCaseUnchanged(t *testing.T) {
	m := New(cfg())
	r := open(t, m)
	before := clone(t, r)
	refused := []error{
		m.Accept(r, "nope", t0),
		m.MakeCounter(r, model.Counter{OfferID: "nope", Outcome: model.OutcomeRefundFull}, t0),
		m.BeginFulfilment(r, t0),
		m.Settle(r, model.Settlement{Outcome: model.OutcomeRefundFull, PSPReference: "x"}, t0),
		m.AddEvidence(r, nil, t0),
		m.MakeOffer(r, offer("o", "cash", 1, t0.Add(time.Hour)), 30000, t0),
		m.MakeOffer(r, offer("o", model.OutcomeRefundFull, 30000, t0), 30000, t0),
	}
	for i, err := range refused {
		if err == nil {
			t.Errorf("action %d should be refused", i)
		}
	}
	if !reflect.DeepEqual(before, clone(t, r)) {
		t.Fatal("refused actions changed the case")
	}
}

func TestTerminalStatesAcceptNothing(t *testing.T) {
	m := New(cfg())
	r := open(t, m)
	must(t, m.Withdraw(r, t0))
	if code(t, m.Escalate(r, model.ActorBuyerAgent, "help", t0)) != CodeInvalidTransition {
		t.Fatal("cannot escalate a withdrawn case")
	}
	if m.Tick(r, t0.Add(100*time.Hour)) {
		t.Fatal("terminal case should not tick")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
