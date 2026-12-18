package tolerance

import (
	"slices"
	"testing"
	"time"

	"github.com/asinha07/acrp/pkg/model"
)

func ip(n int) *int             { return &n }
func i64(n int64) *int64        { return &n }
func tp(t time.Time) *time.Time { return &t }

func breast() model.OrderedLine {
	return model.OrderedLine{
		LineID: "l1", SKU: "chk-breast-500", Brand: "FreshCo", Quantity: 1, UnitPrice: 30000, DeclaredGrams: 500,
		Tolerance: &model.LineTolerance{
			Alternates: []string{"chk-thigh-500"}, MaxPriceDelta: 4000, BrandLock: true,
			WeightBand: &model.WeightBand{MinPct: -5, MaxPct: 10}, OnUnavailable: model.OnUnavailableDropLine,
		},
	}
}

func codes(bs []Breach) []string {
	var out []string
	for _, b := range bs {
		out = append(out, b.Code)
	}
	return out
}

func TestLineRules(t *testing.T) {
	ok := model.ReportLine{LineID: "l1", Status: model.LineSubstituted, SKU: "chk-thigh-500", Brand: "FreshCo", Quantity: 1, Grams: 520, UnitPrice: 32000}
	cases := []struct {
		name string
		edit func(*model.ReportLine, *model.OrderedLine)
		want []string
	}{
		{"inside every limit", func(*model.ReportLine, *model.OrderedLine) {}, nil},
		{"fulfilled as ordered", func(r *model.ReportLine, _ *model.OrderedLine) {
			r.Status, r.SKU, r.UnitPrice = model.LineFulfilled, "chk-breast-500", 30000
		}, nil},
		{"unapproved alternate", func(r *model.ReportLine, _ *model.OrderedLine) { r.SKU = "chk-wings-500" }, []string{UnapprovedAlternate}},
		{"brand changed", func(r *model.ReportLine, _ *model.OrderedLine) { r.Brand = "Other" }, []string{BrandChanged}},
		{"brand changed but not locked", func(r *model.ReportLine, o *model.OrderedLine) { r.Brand = "Other"; o.Tolerance.BrandLock = false }, nil},
		{"price delta exactly at limit", func(r *model.ReportLine, _ *model.OrderedLine) { r.UnitPrice = 34000 }, nil},
		{"price delta over limit", func(r *model.ReportLine, _ *model.OrderedLine) { r.UnitPrice = 34001 }, []string{PriceDeltaExceeded}},
		{"weight under band", func(r *model.ReportLine, _ *model.OrderedLine) { r.Grams = 474 }, []string{WeightOutOfBand}},
		{"weight at lower edge", func(r *model.ReportLine, _ *model.OrderedLine) { r.Grams = 475 }, nil},
		{"weight over band", func(r *model.ReportLine, _ *model.OrderedLine) { r.Grams = 551 }, []string{WeightOutOfBand}},
		{"dropped with consent", func(r *model.ReportLine, _ *model.OrderedLine) { r.Status, r.Quantity = model.LineDropped, 0 }, nil},
		{"dropped without consent", func(r *model.ReportLine, o *model.OrderedLine) {
			r.Status, r.Quantity = model.LineDropped, 0
			o.Tolerance.OnUnavailable = ""
		}, []string{DroppedWithoutConsent}},
		{"no tolerance means no substitution", func(r *model.ReportLine, o *model.OrderedLine) { o.Tolerance = nil }, []string{UnapprovedAlternate, PriceDeltaExceeded}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, o := ok, breast()
			c.edit(&r, &o)
			got := codes(Check([]model.OrderedLine{o}, nil, &model.SubstitutionReport{Lines: []model.ReportLine{r}}))
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %v want %v", got, c.want)
			}
		})
	}
}

func TestQuantityFloor(t *testing.T) {
	eggs := model.OrderedLine{LineID: "l3", SKU: "eggs-6", Quantity: 3, UnitPrice: 6000, Tolerance: &model.LineTolerance{QtyFloor: ip(2)}}
	rep := func(q int) *model.SubstitutionReport {
		return &model.SubstitutionReport{Lines: []model.ReportLine{{LineID: "l3", Status: model.LinePartial, SKU: "eggs-6", Quantity: q}}}
	}
	if b := Check([]model.OrderedLine{eggs}, nil, rep(2)); len(b) != 0 {
		t.Fatalf("2 of 3 is at the floor: %v", b)
	}
	if got := codes(Check([]model.OrderedLine{eggs}, nil, rep(1))); !slices.Equal(got, []string{BelowQuantityFloor}) {
		t.Fatalf("got %v", got)
	}
	eggs.Tolerance = nil // floor defaults to the ordered quantity
	if got := codes(Check([]model.OrderedLine{eggs}, nil, rep(2))); !slices.Equal(got, []string{BelowQuantityFloor}) {
		t.Fatalf("default floor: got %v", got)
	}
}

func TestOrderRules(t *testing.T) {
	a, b := breast(), breast()
	b.LineID = "l2"
	sub := func(id string) model.ReportLine {
		return model.ReportLine{LineID: id, Status: model.LineSubstituted, SKU: "chk-thigh-500", Brand: "FreshCo", Quantity: 1, UnitPrice: 30000}
	}
	slot := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	rep := &model.SubstitutionReport{Lines: []model.ReportLine{sub("l1"), sub("l2")}, Total: i64(60000), SlotEnd: tp(slot.Add(time.Hour))}
	pol := &model.SubstitutionPolicy{MaxSubstitutedLines: ip(1), MaxOrderTotal: i64(59999), LatestSlotEnd: tp(slot)}
	got := Check([]model.OrderedLine{a, b}, pol, rep)
	want := []string{TooManySubstitutions, TooManySubstitutions, OrderTotalExceeded, OrderTotalExceeded, SlotTooLate}
	if !slices.Equal(codes(got), want) {
		t.Fatalf("got %v want %v", codes(got), want)
	}
	if got[4].Reason != model.ReasonLateDelivery || got[4].LineID != "" {
		t.Fatalf("slot breach should be order-level late_delivery: %+v", got[4])
	}
	if !slices.Equal(Lines(got), []string{"l1", "l2"}) {
		t.Fatalf("lines %v", Lines(got))
	}
}

func TestMissingAndNilReport(t *testing.T) {
	if Check([]model.OrderedLine{breast()}, nil, nil) != nil {
		t.Fatal("no report, nothing to check")
	}
	got := codes(Check([]model.OrderedLine{breast()}, nil, &model.SubstitutionReport{}))
	if !slices.Equal(got, []string{MissingFromReport}) {
		t.Fatalf("got %v", got)
	}
}
