// Package tolerance checks a substitution report against the tolerance the
// user approved, using the breach codes in spec/substitution.md section 6.
package tolerance

import (
	"fmt"
	"slices"

	"github.com/asinha07/acrp/pkg/model"
)

// Breach codes from the spec.
const (
	UnapprovedAlternate   = "unapproved_alternate"
	BrandChanged          = "brand_changed"
	PriceDeltaExceeded    = "price_delta_exceeded"
	WeightOutOfBand       = "weight_out_of_band"
	BelowQuantityFloor    = "below_quantity_floor"
	DroppedWithoutConsent = "dropped_without_consent"
	TooManySubstitutions  = "too_many_substitutions"
	OrderTotalExceeded    = "order_total_exceeded"
	SlotTooLate           = "slot_too_late"
	MissingFromReport     = "missing_from_report"
)

// Breach is one way the report falls outside the tolerance.
type Breach struct {
	LineID string           `json:"line_id,omitempty"` // empty for order-level breaches
	Code   string           `json:"code"`
	Detail string           `json:"detail"`
	Reason model.ReasonCode `json:"suggested_reason"`
}

// Lines returns the distinct line ids a set of breaches points at, in order.
func Lines(bs []Breach) []string {
	var out []string
	for _, b := range bs {
		if b.LineID != "" && !slices.Contains(out, b.LineID) {
			out = append(out, b.LineID)
		}
	}
	return out
}

// Check compares a report with what was ordered. It returns no breaches when
// every line and the order as a whole are inside the tolerance.
func Check(ordered []model.OrderedLine, policy *model.SubstitutionPolicy, rep *model.SubstitutionReport) []Breach {
	if rep == nil {
		return nil
	}
	byID := map[string]model.ReportLine{}
	for _, l := range rep.Lines {
		byID[l.LineID] = l
	}
	var out []Breach
	add := func(line, code string, reason model.ReasonCode, format string, args ...any) {
		out = append(out, Breach{LineID: line, Code: code, Reason: reason, Detail: fmt.Sprintf(format, args...)})
	}
	const sub = model.ReasonSubstitutionOutOfTolerance

	var substituted []string
	for _, o := range ordered {
		r, ok := byID[o.LineID]
		if !ok {
			add(o.LineID, MissingFromReport, sub, "line %s isn't in the substitution report", o.LineID)
			continue
		}
		t := model.LineTolerance{}
		if o.Tolerance != nil {
			t = *o.Tolerance
		}
		onUnavailable := t.OnUnavailable
		if onUnavailable == "" {
			onUnavailable = model.OnUnavailableAskUser
		}
		floor := o.Quantity
		if t.QtyFloor != nil {
			floor = *t.QtyFloor
		}

		if r.Status == model.LineDropped {
			if onUnavailable != model.OnUnavailableDropLine {
				add(o.LineID, DroppedWithoutConsent, sub, "line was dropped but the user chose %s", onUnavailable)
			}
			continue
		}
		if r.Status == model.LineSubstituted {
			substituted = append(substituted, o.LineID)
			if !slices.Contains(t.Alternates, r.SKU) {
				add(o.LineID, UnapprovedAlternate, sub, "sent %s, which isn't an approved alternate for %s", r.SKU, o.SKU)
			}
			if t.BrandLock && r.Brand != o.Brand {
				add(o.LineID, BrandChanged, sub, "brand changed from %s to %s", o.Brand, r.Brand)
			}
			if delta := r.UnitPrice - o.UnitPrice; delta > t.MaxPriceDelta {
				add(o.LineID, PriceDeltaExceeded, sub, "charged %d more per unit, above the approved %d", delta, t.MaxPriceDelta)
			}
		}
		if r.Quantity < floor {
			add(o.LineID, BelowQuantityFloor, sub, "sent %d units, below the floor of %d", r.Quantity, floor)
		}
		if t.WeightBand != nil && o.DeclaredGrams > 0 && r.Grams > 0 && r.Quantity > 0 {
			want := o.DeclaredGrams * float64(r.Quantity)
			lo := want * (1 + t.WeightBand.MinPct/100)
			hi := want * (1 + t.WeightBand.MaxPct/100)
			if r.Grams < lo || r.Grams > hi {
				add(o.LineID, WeightOutOfBand, sub, "delivered %.0f g, outside the approved %.0f to %.0f g", r.Grams, lo, hi)
			}
		}
	}

	if policy != nil {
		if policy.MaxSubstitutedLines != nil && len(substituted) > *policy.MaxSubstitutedLines {
			for _, id := range substituted {
				add(id, TooManySubstitutions, sub, "%d lines substituted, above the approved %d", len(substituted), *policy.MaxSubstitutedLines)
			}
		}
		if policy.MaxOrderTotal != nil && rep.Total != nil && *rep.Total > *policy.MaxOrderTotal {
			for _, id := range substituted {
				add(id, OrderTotalExceeded, sub, "order total %d is above the approved %d", *rep.Total, *policy.MaxOrderTotal)
			}
			if len(substituted) == 0 {
				add("", OrderTotalExceeded, sub, "order total %d is above the approved %d", *rep.Total, *policy.MaxOrderTotal)
			}
		}
		if policy.LatestSlotEnd != nil && rep.SlotEnd != nil && rep.SlotEnd.After(*policy.LatestSlotEnd) {
			add("", SlotTooLate, model.ReasonLateDelivery, "rebooked slot ends %s, after the approved %s",
				rep.SlotEnd.Format("2006-01-02 15:04"), policy.LatestSlotEnd.Format("2006-01-02 15:04"))
		}
	}
	return out
}
