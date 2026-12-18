// Package model holds the Go types for the ACRP resolution capability.
// They mirror spec/schemas/resolution.json field for field.
package model

import "time"

// State is where a resolution case stands.
type State string

const (
	StateRequested        State = "requested"
	StateInfoNeeded       State = "info_needed"
	StateOffered          State = "offered"
	StateCountered        State = "countered"
	StateAccepted         State = "accepted"
	StateFulfilling       State = "fulfilling"
	StateSettled          State = "settled"
	StateRejected         State = "rejected"
	StateWithdrawn        State = "withdrawn"
	StateExpired          State = "expired"
	StateEscalatedToHuman State = "escalated_to_human"
)

// Terminal reports whether no agent action can move the case on.
func (s State) Terminal() bool {
	switch s {
	case StateSettled, StateRejected, StateWithdrawn, StateExpired, StateEscalatedToHuman:
		return true
	}
	return false
}

// ReasonCode says why the buyer opened the case.
type ReasonCode string

const (
	ReasonMissingItem                ReasonCode = "missing_item"
	ReasonWrongItem                  ReasonCode = "wrong_item"
	ReasonDamaged                    ReasonCode = "damaged"
	ReasonQualityIssue               ReasonCode = "quality_issue"
	ReasonWeightShort                ReasonCode = "weight_short"
	ReasonLateDelivery               ReasonCode = "late_delivery"
	ReasonNotDelivered               ReasonCode = "not_delivered"
	ReasonChangedMind                ReasonCode = "changed_mind"
	ReasonSubstitutionOutOfTolerance ReasonCode = "substitution_out_of_tolerance"
)

// Outcome is what the business gives back.
type Outcome string

const (
	OutcomeRefundFull    Outcome = "refund_full"
	OutcomeRefundPartial Outcome = "refund_partial"
	OutcomeReplacement   Outcome = "replacement"
	OutcomeStoreCredit   Outcome = "store_credit"
)

// Actor is who performed an action.
type Actor string

const (
	ActorBuyerAgent Actor = "buyer_agent"
	ActorBusiness   Actor = "business"
	ActorClock      Actor = "clock"
)

// Action names a transition.
type Action string

const (
	ActionOpen            Action = "open"
	ActionAddEvidence     Action = "add_evidence"
	ActionRequestInfo     Action = "request_info"
	ActionOffer           Action = "offer"
	ActionReject          Action = "reject"
	ActionAccept          Action = "accept"
	ActionCounter         Action = "counter"
	ActionWithdraw        Action = "withdraw"
	ActionBeginFulfilment Action = "begin_fulfilment"
	ActionSettle          Action = "settle"
	ActionEscalate        Action = "escalate"
	ActionExpire          Action = "expire"
)

// Line is an order line and how many units the case covers.
type Line struct {
	LineID   string `json:"line_id"`
	Quantity int    `json:"quantity"`
}

// Evidence is a hashed artefact supporting the case.
type Evidence struct {
	Type        string       `json:"type"`
	URI         string       `json:"uri"`
	SHA256      string       `json:"sha256"`
	CapturedAt  time.Time    `json:"captured_at"`
	Description string       `json:"description,omitempty"`
	Measurement *Measurement `json:"measurement,omitempty"`
}

// Measurement is a machine-readable reading, such as a scale weight.
type Measurement struct {
	Value         float64 `json:"value"`
	Unit          string  `json:"unit"`
	DeclaredValue float64 `json:"declared_value,omitempty"`
}

// Offer is the business's proposed outcome. Amounts are minor units.
type Offer struct {
	OfferID        string    `json:"offer_id"`
	Outcome        Outcome   `json:"outcome"`
	Amount         int64     `json:"amount,omitempty"`
	Lines          []Line    `json:"lines"`
	PickupRequired bool      `json:"pickup_required,omitempty"`
	ExpiresAt      time.Time `json:"expires_at"`
	Note           string    `json:"note,omitempty"`
}

// NeedsFulfilment reports whether goods must move before settlement.
func (o Offer) NeedsFulfilment() bool {
	return o.PickupRequired || o.Outcome == OutcomeReplacement
}

// Counter is the buyer agent's alternative to an offer.
type Counter struct {
	OfferID string  `json:"offer_id"`
	Outcome Outcome `json:"outcome"`
	Amount  int64   `json:"amount,omitempty"`
	Note    string  `json:"note,omitempty"`
}

// Settlement records how the case was closed out.
type Settlement struct {
	Outcome           Outcome   `json:"outcome"`
	Amount            int64     `json:"amount"`
	PSPReference      string    `json:"psp_reference,omitempty"`
	CreditReference   string    `json:"credit_reference,omitempty"`
	ShipmentReference string    `json:"shipment_reference,omitempty"`
	SettledAt         time.Time `json:"settled_at"`
}

// Event is one entry in the case history.
type Event struct {
	Action Action    `json:"action"`
	Actor  Actor     `json:"actor"`
	From   State     `json:"from"`
	To     State     `json:"to"`
	At     time.Time `json:"at"`
	Note   string    `json:"note,omitempty"`
}

// Resolution is a post-purchase case.
type Resolution struct {
	ID               string      `json:"id"`
	OrderID          string      `json:"order_id"`
	State            State       `json:"state"`
	ReasonCode       ReasonCode  `json:"reason_code"`
	RequestedOutcome Outcome     `json:"requested_outcome,omitempty"`
	Lines            []Line      `json:"lines"`
	Currency         string      `json:"currency"`
	Evidence         []Evidence  `json:"evidence,omitempty"`
	MandateRef       string      `json:"mandate_ref,omitempty"`
	Offer            *Offer      `json:"offer,omitempty"`
	Counter          *Counter    `json:"counter,omitempty"`
	CounterRounds    int         `json:"counter_rounds,omitempty"`
	Settlement       *Settlement `json:"settlement,omitempty"`
	Note             string      `json:"note,omitempty"`
	DeadlineAt       *time.Time  `json:"deadline_at,omitempty"`
	CreatedAt        time.Time   `json:"created_at"`
	UpdatedAt        time.Time   `json:"updated_at"`
	History          []Event     `json:"history,omitempty"`
}

// Deadlines are per-state time limits in minutes.
type Deadlines struct {
	RespondMinutes  int `json:"respond_minutes"`
	EvidenceMinutes int `json:"evidence_minutes"`
	FulfilMinutes   int `json:"fulfil_minutes"`
}

// Config is the capability's config block from a business profile.
type Config struct {
	ReasonCodes      []ReasonCode `json:"reason_codes"`
	Outcomes         []Outcome    `json:"outcomes"`
	WindowHours      int          `json:"window_hours"`
	MaxCounterRounds int          `json:"max_counter_rounds"`
	Deadlines        Deadlines    `json:"deadlines"`
	Environment      string       `json:"environment,omitempty"`
}
