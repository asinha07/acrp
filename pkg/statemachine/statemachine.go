// Package statemachine enforces the transition, deadline and amount rules
// in spec/resolution.md. Every method validates first and only then changes
// the case, so a refused action leaves the case exactly as it was.
package statemachine

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/asinha07/acrp/pkg/model"
)

// Error codes from section 11 of the spec.
const (
	CodeInvalidTransition  = "invalid_transition"
	CodeUnsupportedReason  = "unsupported_reason"
	CodeUnsupportedOutcome = "unsupported_outcome"
	CodeOutsideWindow      = "outside_window"
	CodeOfferExpired       = "offer_expired"
	CodeStaleOffer         = "stale_offer"
	CodeCounterLimit       = "counter_limit"
	CodeInvalidAmount      = "invalid_amount"
	CodeMissingReference   = "missing_reference"
	CodeMissingNote        = "missing_note"
	CodeInvalidInput       = "invalid_input"
)

// Error is a refusal with a spec error code.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Code + ": " + e.Msg }

func fail(code, format string, args ...any) error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// DefaultMaxCounterRounds applies when the profile leaves it unset.
const DefaultMaxCounterRounds = 2

// Machine applies actions to cases under one business's config.
type Machine struct {
	Cfg model.Config
}

// New returns a Machine, filling in spec defaults.
func New(cfg model.Config) *Machine {
	if cfg.MaxCounterRounds == 0 {
		cfg.MaxCounterRounds = DefaultMaxCounterRounds
	}
	return &Machine{Cfg: cfg}
}

// OpenInput is what a buyer agent sends to open a case.
type OpenInput struct {
	ID               string
	OrderID          string
	DeliveredAt      time.Time
	ReasonCode       model.ReasonCode
	RequestedOutcome model.Outcome
	Lines            []model.Line
	Currency         string
	Evidence         []model.Evidence
	MandateRef       string
}

// Open creates a case in the requested state.
func (m *Machine) Open(in OpenInput, now time.Time) (*model.Resolution, error) {
	if in.ID == "" || in.OrderID == "" || in.Currency == "" {
		return nil, fail(CodeInvalidInput, "id, order_id and currency are required")
	}
	if err := checkLines(in.Lines); err != nil {
		return nil, err
	}
	if err := checkEvidence(in.Evidence); err != nil {
		return nil, err
	}
	if !slices.Contains(m.Cfg.ReasonCodes, in.ReasonCode) {
		return nil, fail(CodeUnsupportedReason, "reason %q not in profile", in.ReasonCode)
	}
	if in.RequestedOutcome != "" && !slices.Contains(m.Cfg.Outcomes, in.RequestedOutcome) {
		return nil, fail(CodeUnsupportedOutcome, "outcome %q not in profile", in.RequestedOutcome)
	}
	if m.Cfg.WindowHours > 0 && now.After(in.DeliveredAt.Add(time.Duration(m.Cfg.WindowHours)*time.Hour)) {
		return nil, fail(CodeOutsideWindow, "case opened more than %d hours after delivery", m.Cfg.WindowHours)
	}
	r := &model.Resolution{
		ID:               in.ID,
		OrderID:          in.OrderID,
		ReasonCode:       in.ReasonCode,
		RequestedOutcome: in.RequestedOutcome,
		Lines:            slices.Clone(in.Lines),
		Currency:         in.Currency,
		Evidence:         slices.Clone(in.Evidence),
		MandateRef:       in.MandateRef,
		CreatedAt:        now,
	}
	m.move(r, model.ActionOpen, model.ActorBuyerAgent, model.StateRequested, "", now)
	return r, nil
}

// AddEvidence attaches evidence. From info_needed it hands the case back to the business.
func (m *Machine) AddEvidence(r *model.Resolution, ev []model.Evidence, now time.Time) error {
	if err := m.allow(r, model.ActionAddEvidence, model.ActorBuyerAgent, model.StateRequested, model.StateInfoNeeded); err != nil {
		return err
	}
	if len(ev) == 0 {
		return fail(CodeInvalidInput, "at least one evidence item is required")
	}
	if err := checkEvidence(ev); err != nil {
		return err
	}
	r.Evidence = append(r.Evidence, ev...)
	if r.State == model.StateInfoNeeded {
		m.move(r, model.ActionAddEvidence, model.ActorBuyerAgent, model.StateRequested, "", now)
	} else {
		// Same state: record it, keep the business's deadline running.
		r.History = append(r.History, model.Event{Action: model.ActionAddEvidence, Actor: model.ActorBuyerAgent, From: r.State, To: r.State, At: now})
		r.UpdatedAt = now
	}
	return nil
}

// RequestInfo asks the buyer agent for more evidence.
func (m *Machine) RequestInfo(r *model.Resolution, note string, now time.Time) error {
	if err := m.allow(r, model.ActionRequestInfo, model.ActorBusiness, model.StateRequested); err != nil {
		return err
	}
	if note == "" {
		return fail(CodeMissingNote, "request_info must say what is missing")
	}
	m.move(r, model.ActionRequestInfo, model.ActorBusiness, model.StateInfoNeeded, note, now)
	return nil
}

// MakeOffer puts an offer on the table. linesTotal is the paid total of the
// offer's lines in minor units; the business is the source of truth for it.
func (m *Machine) MakeOffer(r *model.Resolution, o model.Offer, linesTotal int64, now time.Time) error {
	if err := m.allow(r, model.ActionOffer, model.ActorBusiness, model.StateRequested, model.StateCountered); err != nil {
		return err
	}
	if o.OfferID == "" {
		return fail(CodeInvalidInput, "offer_id is required")
	}
	if err := checkLines(o.Lines); err != nil {
		return err
	}
	if !slices.Contains(m.Cfg.Outcomes, o.Outcome) {
		return fail(CodeUnsupportedOutcome, "outcome %q not in profile", o.Outcome)
	}
	if !o.ExpiresAt.After(now) {
		return fail(CodeInvalidInput, "expires_at must be in the future")
	}
	if err := checkAmount(o.Outcome, o.Amount, linesTotal); err != nil {
		return err
	}
	o.Lines = slices.Clone(o.Lines)
	r.Offer = &o
	r.Counter = nil
	m.move(r, model.ActionOffer, model.ActorBusiness, model.StateOffered, o.Note, now)
	r.DeadlineAt = ptr(o.ExpiresAt)
	return nil
}

// Reject declines the case.
func (m *Machine) Reject(r *model.Resolution, note string, now time.Time) error {
	if err := m.allow(r, model.ActionReject, model.ActorBusiness, model.StateRequested, model.StateInfoNeeded, model.StateCountered); err != nil {
		return err
	}
	if note == "" {
		return fail(CodeMissingNote, "reject must give a reason")
	}
	m.move(r, model.ActionReject, model.ActorBusiness, model.StateRejected, note, now)
	return nil
}

// Accept takes the current offer.
func (m *Machine) Accept(r *model.Resolution, offerID string, now time.Time) error {
	if err := m.allow(r, model.ActionAccept, model.ActorBuyerAgent, model.StateOffered); err != nil {
		return err
	}
	if err := checkCurrentOffer(r, offerID, now); err != nil {
		return err
	}
	m.move(r, model.ActionAccept, model.ActorBuyerAgent, model.StateAccepted, "", now)
	return nil
}

// MakeCounter proposes another outcome to the business.
func (m *Machine) MakeCounter(r *model.Resolution, c model.Counter, now time.Time) error {
	if err := m.allow(r, model.ActionCounter, model.ActorBuyerAgent, model.StateOffered); err != nil {
		return err
	}
	if err := checkCurrentOffer(r, c.OfferID, now); err != nil {
		return err
	}
	if r.CounterRounds >= m.Cfg.MaxCounterRounds {
		return fail(CodeCounterLimit, "%d counter rounds already used", r.CounterRounds)
	}
	if !slices.Contains(m.Cfg.Outcomes, c.Outcome) {
		return fail(CodeUnsupportedOutcome, "outcome %q not in profile", c.Outcome)
	}
	if c.Amount < 0 {
		return fail(CodeInvalidAmount, "amount cannot be negative")
	}
	r.Counter = &c
	r.CounterRounds++
	m.move(r, model.ActionCounter, model.ActorBuyerAgent, model.StateCountered, c.Note, now)
	return nil
}

// Withdraw drops the case on the buyer's side.
func (m *Machine) Withdraw(r *model.Resolution, now time.Time) error {
	if err := m.allow(r, model.ActionWithdraw, model.ActorBuyerAgent, model.StateRequested, model.StateInfoNeeded, model.StateOffered, model.StateCountered); err != nil {
		return err
	}
	m.move(r, model.ActionWithdraw, model.ActorBuyerAgent, model.StateWithdrawn, "", now)
	return nil
}

// BeginFulfilment starts a pickup or replacement shipment.
func (m *Machine) BeginFulfilment(r *model.Resolution, now time.Time) error {
	if err := m.allow(r, model.ActionBeginFulfilment, model.ActorBusiness, model.StateAccepted); err != nil {
		return err
	}
	if r.Offer == nil || !r.Offer.NeedsFulfilment() {
		return fail(CodeInvalidTransition, "accepted offer needs no fulfilment; settle directly")
	}
	m.move(r, model.ActionBeginFulfilment, model.ActorBusiness, model.StateFulfilling, "", now)
	return nil
}

// Settle closes the case with references to where money or goods moved.
func (m *Machine) Settle(r *model.Resolution, s model.Settlement, now time.Time) error {
	if err := m.allow(r, model.ActionSettle, model.ActorBusiness, model.StateAccepted, model.StateFulfilling); err != nil {
		return err
	}
	if r.State == model.StateAccepted && r.Offer.NeedsFulfilment() {
		return fail(CodeInvalidTransition, "this offer must go through fulfilling before settlement")
	}
	if s.Outcome != r.Offer.Outcome {
		return fail(CodeInvalidInput, "settlement outcome %q does not match accepted offer %q", s.Outcome, r.Offer.Outcome)
	}
	if s.Amount != r.Offer.Amount {
		return fail(CodeInvalidAmount, "settled amount %d does not match accepted offer %d", s.Amount, r.Offer.Amount)
	}
	if err := checkReference(s); err != nil {
		return err
	}
	if s.SettledAt.IsZero() {
		s.SettledAt = now
	}
	r.Settlement = &s
	m.move(r, model.ActionSettle, model.ActorBusiness, model.StateSettled, "", now)
	return nil
}

// Escalate hands the case to a person on the business side.
func (m *Machine) Escalate(r *model.Resolution, actor model.Actor, note string, now time.Time) error {
	if r.State.Terminal() {
		return fail(CodeInvalidTransition, "case is already %s", r.State)
	}
	if note == "" {
		return fail(CodeMissingNote, "escalate must give a reason")
	}
	m.move(r, model.ActionEscalate, actor, model.StateEscalatedToHuman, note, now)
	return nil
}

// Tick applies the deadline rules in section 6. Call it on a schedule or
// before reading a case. It reports whether the case changed.
func (m *Machine) Tick(r *model.Resolution, now time.Time) bool {
	if r.State.Terminal() || r.DeadlineAt == nil || now.Before(*r.DeadlineAt) {
		return false
	}
	switch r.State {
	case model.StateOffered, model.StateInfoNeeded:
		m.move(r, model.ActionExpire, model.ActorClock, model.StateExpired, "buyer deadline passed", now)
	default:
		m.move(r, model.ActionEscalate, model.ActorClock, model.StateEscalatedToHuman, "business deadline passed", now)
	}
	return true
}

func (m *Machine) allow(r *model.Resolution, a model.Action, actor model.Actor, from ...model.State) error {
	if r == nil {
		return fail(CodeInvalidInput, "nil case")
	}
	if !slices.Contains(from, r.State) {
		return fail(CodeInvalidTransition, "%s by %s is not allowed in state %s", a, actor, r.State)
	}
	return nil
}

func (m *Machine) move(r *model.Resolution, a model.Action, actor model.Actor, to model.State, note string, now time.Time) {
	r.History = append(r.History, model.Event{Action: a, Actor: actor, From: r.State, To: to, At: now, Note: note})
	r.State = to
	r.UpdatedAt = now
	if note != "" {
		r.Note = note
	}
	r.DeadlineAt = m.deadline(to, now)
}

func (m *Machine) deadline(s model.State, now time.Time) *time.Time {
	var mins int
	switch s {
	case model.StateRequested, model.StateCountered:
		mins = m.Cfg.Deadlines.RespondMinutes
	case model.StateInfoNeeded:
		mins = m.Cfg.Deadlines.EvidenceMinutes
	case model.StateAccepted, model.StateFulfilling:
		mins = m.Cfg.Deadlines.FulfilMinutes
	}
	if mins <= 0 {
		return nil
	}
	return ptr(now.Add(time.Duration(mins) * time.Minute))
}

func checkLines(lines []model.Line) error {
	if len(lines) == 0 {
		return fail(CodeInvalidInput, "at least one line is required")
	}
	seen := make(map[string]bool, len(lines))
	for _, l := range lines {
		if l.LineID == "" || l.Quantity < 1 {
			return fail(CodeInvalidInput, "each line needs a line_id and quantity of at least 1")
		}
		// A repeated line would let a case claim more units than were ordered.
		if seen[l.LineID] {
			return fail(CodeInvalidInput, "line %s appears more than once; give its total quantity once", l.LineID)
		}
		seen[l.LineID] = true
	}
	return nil
}

var (
	evidenceTypes    = []string{"photo", "weight_reading", "delivery_proof", "chat_log", "other"}
	measurementUnits = []string{"g", "kg", "ml", "l", "count", "minutes"}
	sha256Hex        = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// checkEvidence enforces the evidence rules in spec section 9 and the schema,
// so a business never stores evidence it couldn't later verify.
func checkEvidence(ev []model.Evidence) error {
	for i, e := range ev {
		if !slices.Contains(evidenceTypes, e.Type) {
			return fail(CodeInvalidInput, "evidence %d: type %q must be one of %v", i, e.Type, evidenceTypes)
		}
		u, err := url.Parse(e.URI)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fail(CodeInvalidInput, "evidence %d: uri must be an absolute URL", i)
		}
		if !sha256Hex.MatchString(e.SHA256) {
			return fail(CodeInvalidInput, "evidence %d: sha256 must be 64 lowercase hex characters", i)
		}
		if e.CapturedAt.IsZero() {
			return fail(CodeInvalidInput, "evidence %d: captured_at is required", i)
		}
		if m := e.Measurement; m != nil {
			if !slices.Contains(measurementUnits, m.Unit) || m.Value < 0 || m.DeclaredValue < 0 {
				return fail(CodeInvalidInput, "evidence %d: measurement needs a value of 0 or more and a unit in %v", i, measurementUnits)
			}
		}
	}
	return nil
}

func checkAmount(o model.Outcome, amount, linesTotal int64) error {
	switch o {
	case model.OutcomeRefundFull:
		if amount != linesTotal {
			return fail(CodeInvalidAmount, "refund_full must equal the lines total %d, got %d", linesTotal, amount)
		}
	case model.OutcomeRefundPartial:
		if amount <= 0 || amount >= linesTotal {
			return fail(CodeInvalidAmount, "refund_partial must be between 0 and %d exclusive, got %d", linesTotal, amount)
		}
	case model.OutcomeStoreCredit:
		if amount <= 0 {
			return fail(CodeInvalidAmount, "store_credit must be greater than 0")
		}
	case model.OutcomeReplacement:
		if amount != 0 {
			return fail(CodeInvalidAmount, "replacement carries no amount")
		}
	}
	return nil
}

func checkCurrentOffer(r *model.Resolution, offerID string, now time.Time) error {
	if r.Offer == nil || offerID != r.Offer.OfferID {
		return fail(CodeStaleOffer, "offer %q is not the current offer", offerID)
	}
	if !now.Before(r.Offer.ExpiresAt) {
		return fail(CodeOfferExpired, "offer expired at %s", r.Offer.ExpiresAt.Format(time.RFC3339))
	}
	return nil
}

func checkReference(s model.Settlement) error {
	var ok bool
	switch s.Outcome {
	case model.OutcomeRefundFull, model.OutcomeRefundPartial:
		ok = s.PSPReference != ""
	case model.OutcomeStoreCredit:
		ok = s.CreditReference != ""
	case model.OutcomeReplacement:
		ok = s.ShipmentReference != ""
	}
	if !ok {
		return fail(CodeMissingReference, "%s settlement needs its reference", s.Outcome)
	}
	return nil
}

func ptr[T any](v T) *T { return &v }
