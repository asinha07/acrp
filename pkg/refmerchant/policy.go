package refmerchant

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/asinha07/acrp/pkg/model"
	"github.com/asinha07/acrp/pkg/tolerance"
)

// Policy is the reference merchant's decision logic: a generic set of rules
// for perishable D2C groceries. A real business plugs in its own. The rules
// are written out in docs/refmerchant-policy.md.
type Policy struct {
	WeightTolerance float64       // shortfall at or under this fraction is rejected
	LateGrace       time.Duration // lateness at or under this is rejected
	LateSevere      time.Duration // lateness over this earns the higher credit
	LateCredit      float64       // store credit as a fraction of the order total
	LateCreditHigh  float64
	CounterUplift   float64 // how far above its last offer the business will go
	OfferTTL        time.Duration
}

// DefaultPolicy returns the rules used by the reference merchant.
func DefaultPolicy() Policy {
	return Policy{
		WeightTolerance: 0.05,
		LateGrace:       30 * time.Minute,
		LateSevere:      2 * time.Hour,
		LateCredit:      0.10,
		LateCreditHigh:  0.25,
		CounterUplift:   0.25,
		OfferTTL:        12 * time.Hour,
	}
}

// MoveKind says what the business does next.
type MoveKind int

const (
	MoveNone MoveKind = iota
	MoveOffer
	MoveRequestInfo
	MoveReject
)

// Move is the business's next action on a case.
type Move struct {
	Kind       MoveKind
	Offer      model.Offer
	LinesTotal int64
	Note       string
}

func offerMove(o model.Outcome, amount, linesTotal int64, lines []model.Line, pickup bool, note string) Move {
	return Move{Kind: MoveOffer, LinesTotal: linesTotal, Offer: model.Offer{
		Outcome: o, Amount: amount, Lines: lines, PickupRequired: pickup, Note: note,
	}}
}

func infoMove(note string) Move   { return Move{Kind: MoveRequestInfo, Note: note} }
func rejectMove(note string) Move { return Move{Kind: MoveReject, Note: note} }

// LinesTotal is the paid total of the case's lines.
func LinesTotal(o *Order, lines []model.Line) int64 {
	var t int64
	for _, l := range lines {
		if ol, ok := o.Line(l.LineID); ok {
			t += ol.UnitPrice * int64(l.Quantity)
		}
	}
	return t
}

func hasEvidence(r *model.Resolution, types ...string) bool {
	for _, e := range r.Evidence {
		for _, t := range types {
			if e.Type == t {
				return true
			}
		}
	}
	return false
}

func weightReading(r *model.Resolution) *model.Measurement {
	for i := len(r.Evidence) - 1; i >= 0; i-- {
		e := r.Evidence[i]
		if e.Type == "weight_reading" && e.Measurement != nil && (e.Measurement.Unit == "g" || e.Measurement.Unit == "kg") {
			m := *e.Measurement
			if m.Unit == "kg" {
				m.Value *= 1000
				m.Unit = "g"
			}
			return &m
		}
	}
	return nil
}

func inr(minor int64) string { return fmt.Sprintf("₹%d.%02d", minor/100, minor%100) }

// OnRequested decides how the business answers a case waiting on it.
func (p Policy) OnRequested(r *model.Resolution, o *Order) Move {
	total := LinesTotal(o, r.Lines)
	switch r.ReasonCode {
	case model.ReasonMissingItem:
		return offerMove(model.OutcomeRefundFull, total, total, r.Lines, false, "Full refund for the missing items.")

	case model.ReasonNotDelivered:
		if o.DeliveredAt == nil || hasEvidence(r, "photo", "delivery_proof", "chat_log") {
			return offerMove(model.OutcomeRefundFull, total, total, r.Lines, false, "Full refund for the undelivered order.")
		}
		return infoMove("Our records show this order as delivered. Send a photo of the doorstep or any delivery proof you have.")

	case model.ReasonWeightShort:
		if len(r.Lines) != 1 {
			return rejectMove("Open one case per line for weight issues, so each reading matches one product.")
		}
		m := weightReading(r)
		if m == nil {
			return infoMove("Send a weight_reading with a measurement in grams, taken on a kitchen scale with the pack unopened.")
		}
		ol, _ := o.Line(r.Lines[0].LineID)
		declared := ol.DeclaredGrams * float64(r.Lines[0].Quantity)
		if declared <= 0 {
			return rejectMove("This product isn't sold by weight.")
		}
		short := (declared - m.Value) / declared
		if short <= p.WeightTolerance {
			return rejectMove(fmt.Sprintf("The reading is %.0f g against %.0f g declared, which is within our %.0f%% weight tolerance.", m.Value, declared, p.WeightTolerance*100))
		}
		amount := int64(math.Round(float64(total) * short))
		if amount >= total {
			return offerMove(model.OutcomeRefundFull, total, total, r.Lines, false, "Full refund: the pack was far under weight.")
		}
		return offerMove(model.OutcomeRefundPartial, amount, total, r.Lines, false,
			fmt.Sprintf("Refund of %s for a %.0f%% shortfall (%.0f g of %.0f g).", inr(amount), short*100, m.Value, declared))

	case model.ReasonDamaged, model.ReasonQualityIssue:
		if !hasEvidence(r, "photo") {
			return infoMove("Send a photo of the product and its packaging.")
		}
		// Perishables aren't collected back, so no pickup.
		return offerMove(model.OutcomeReplacement, 0, total, r.Lines, false, "We'll send a fresh replacement. Please discard the affected item.")

	case model.ReasonWrongItem:
		if !hasEvidence(r, "photo") {
			return infoMove("Send a photo of the item you received, with its label visible.")
		}
		return offerMove(model.OutcomeReplacement, 0, total, r.Lines, true, "We'll collect the wrong item and deliver the right one.")

	case model.ReasonSubstitutionOutOfTolerance:
		breached := tolerance.Lines(tolerance.Check(o.Lines, o.Policy, o.Report))
		var lines []model.Line
		var codes []string
		for _, l := range r.Lines {
			if slices.Contains(breached, l.LineID) {
				lines = append(lines, l)
			}
		}
		if len(lines) == 0 {
			return rejectMove("Our records show these lines were filled inside the substitution tolerance you set.")
		}
		for _, b := range tolerance.Check(o.Lines, o.Policy, o.Report) {
			for _, l := range lines {
				if b.LineID == l.LineID && !slices.Contains(codes, b.Code) {
					codes = append(codes, b.Code)
				}
			}
		}
		amount := LinesTotal(o, lines)
		return offerMove(model.OutcomeRefundFull, amount, amount, lines, false,
			fmt.Sprintf("Full refund for lines filled outside your tolerance (%s).", strings.Join(codes, ", ")))

	case model.ReasonLateDelivery:
		if o.DeliveredAt == nil {
			return rejectMove("This order hasn't been delivered yet. Open a not_delivered case instead.")
		}
		late := o.DeliveredAt.Sub(o.SlotEnd)
		if late <= p.LateGrace {
			return rejectMove(fmt.Sprintf("The order arrived %d minutes after the slot, inside our %d-minute grace period.", int(late.Minutes()), int(p.LateGrace.Minutes())))
		}
		share := p.LateCredit
		if late > p.LateSevere {
			share = p.LateCreditHigh
		}
		amount := max(int64(math.Round(float64(o.Total())*share)), 100)
		return offerMove(model.OutcomeStoreCredit, amount, total, r.Lines, false,
			fmt.Sprintf("Store credit of %s for a delivery %d minutes late.", inr(amount), int(late.Minutes())))
	}
	return rejectMove("We can't resolve this reason automatically.")
}

// OnCountered decides how the business answers a counter.
func (p Policy) OnCountered(r *model.Resolution, o *Order) Move {
	c, prev := r.Counter, r.Offer
	total := LinesTotal(o, r.Lines)
	pickup := r.ReasonCode == model.ReasonWrongItem
	bestOffer := func() Move {
		return offerMove(prev.Outcome, prev.Amount, total, prev.Lines, prev.PickupRequired, "This is our best offer.")
	}

	switch c.Outcome {
	case model.OutcomeReplacement:
		return offerMove(model.OutcomeReplacement, 0, total, r.Lines, pickup, "Replacement it is.")

	case model.OutcomeRefundFull, model.OutcomeRefundPartial:
		amount := c.Amount
		if c.Outcome == model.OutcomeRefundFull {
			amount = total
		}
		if amount <= 0 || amount > total {
			return bestOffer()
		}
		// Bad goods: a refund in place of a replacement is always fine.
		goodsProblem := r.ReasonCode == model.ReasonDamaged || r.ReasonCode == model.ReasonQualityIssue || r.ReasonCode == model.ReasonWrongItem
		if !goodsProblem && float64(amount) > float64(prev.Amount)*(1+p.CounterUplift) {
			return bestOffer()
		}
		if amount == total {
			return offerMove(model.OutcomeRefundFull, total, total, r.Lines, false, "Full refund agreed.")
		}
		return offerMove(model.OutcomeRefundPartial, amount, total, r.Lines, false, fmt.Sprintf("Refund of %s agreed.", inr(amount)))

	case model.OutcomeStoreCredit:
		if c.Amount > 0 && float64(c.Amount) <= float64(max(prev.Amount, 1))*(1+p.CounterUplift) {
			return offerMove(model.OutcomeStoreCredit, c.Amount, total, r.Lines, false, fmt.Sprintf("Store credit of %s agreed.", inr(c.Amount)))
		}
		return bestOffer()
	}
	return bestOffer()
}
