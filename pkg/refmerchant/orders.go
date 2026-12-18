package refmerchant

import (
	"sync"
	"time"

	"github.com/asinha07/acrp/pkg/model"
)

// Clock lets tests and sandbox runs control time.
type Clock interface{ Now() time.Time }

// RealClock reads the system clock.
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now().UTC() }

// FakeClock only moves when told to.
type FakeClock struct {
	mu    sync.Mutex
	t     time.Time
	start time.Time
}

// NewFakeClock starts a fake clock at t.
func NewFakeClock(t time.Time) *FakeClock { return &FakeClock{t: t, start: t} }

// Reset returns the clock to where it started.
func (c *FakeClock) Reset() {
	c.mu.Lock()
	c.t = c.start
	c.mu.Unlock()
}

func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Advance moves the clock forward.
func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// Demo buyers.
const (
	BuyerAlice = "cust_alice"
	BuyerBob   = "cust_bob"
)

// Order is a mock order with the substitution extension's fields.
type Order struct {
	model.OrderView
	Customer string `json:"-"`
}

// Line finds an order line by id.
func (o *Order) Line(id string) (model.OrderedLine, bool) {
	for _, l := range o.Lines {
		if l.LineID == id {
			return l, true
		}
	}
	return model.OrderedLine{}, false
}

// Total is the paid total of the whole order.
func (o *Order) Total() int64 {
	var t int64
	for _, l := range o.Lines {
		t += l.UnitPrice * int64(l.Quantity)
	}
	return t
}

func ptr[T any](v T) *T { return &v }

// SeedOrders returns the demo orders, placed relative to now. Each one sets
// up a different post-purchase case for perishable D2C groceries.
func SeedOrders(now time.Time) map[string]*Order {
	at := func(d time.Duration) *time.Time { return ptr(now.Add(d)) }
	ln := func(id, sku, brand, name string, qty int, price int64, grams float64) model.OrderedLine {
		return model.OrderedLine{LineID: id, SKU: sku, Brand: brand, Name: name, Quantity: qty, UnitPrice: price, DeclaredGrams: grams}
	}
	mk := func(id, cust string, slotEnd time.Duration, delivered *time.Time, lines ...model.OrderedLine) *Order {
		return &Order{Customer: cust, OrderView: model.OrderView{ID: id, Currency: "INR", SlotEnd: now.Add(slotEnd), DeliveredAt: delivered, Lines: lines}}
	}

	subst := mk("ord_subst", BuyerAlice, -2*time.Hour, at(-2*time.Hour),
		ln("l1", "chk-breast-500", "FreshCo", "Chicken breast, boneless, 500 g", 1, 30000, 500),
		ln("l2", "prawn-250", "FreshCo", "Prawns, medium, 250 g", 1, 35000, 250),
		ln("l3", "eggs-6", "FreshCo", "Eggs, pack of 6", 3, 6000, 0),
	)
	subst.Lines[0].Tolerance = &model.LineTolerance{
		Alternates: []string{"chk-thigh-500"}, MaxPriceDelta: 4000, BrandLock: true,
		WeightBand: &model.WeightBand{MinPct: -5, MaxPct: 10}, OnUnavailable: model.OnUnavailableDropLine,
	}
	subst.Lines[1].Tolerance = &model.LineTolerance{Alternates: []string{"prawn-250-small"}, BrandLock: true}
	subst.Lines[2].Tolerance = &model.LineTolerance{QtyFloor: ptr(2), OnUnavailable: model.OnUnavailableDropLine}
	subst.Policy = &model.SubstitutionPolicy{MaxSubstitutedLines: ptr(2)}
	subst.Report = &model.SubstitutionReport{Total: ptr(int64(32000 + 35000 + 2*6000)), Lines: []model.ReportLine{
		{LineID: "l1", Status: model.LineSubstituted, SKU: "chk-thigh-500", Brand: "FreshCo", Quantity: 1, Grams: 520, UnitPrice: 32000, Rule: "approved alternate 1"},
		{LineID: "l2", Status: model.LineSubstituted, SKU: "prawn-250-farm", Brand: "OceanBest", Quantity: 1, Grams: 250, UnitPrice: 35000, Rule: "closest in stock"},
		{LineID: "l3", Status: model.LinePartial, SKU: "eggs-6", Brand: "FreshCo", Quantity: 2, UnitPrice: 6000, Rule: "quantity floor"},
	}}

	o := []*Order{
		mk("ord_weight", BuyerAlice, -2*time.Hour, at(-2*time.Hour),
			ln("l1", "chk-breast-500", "FreshCo", "Chicken breast, boneless, 500 g", 1, 30000, 500)),
		mk("ord_missing", BuyerAlice, -3*time.Hour, at(-3*time.Hour),
			ln("l1", "mtn-curry-500", "FreshCo", "Mutton curry cut, 500 g", 1, 45000, 500),
			ln("l2", "eggs-6", "FreshCo", "Eggs, pack of 6", 3, 6000, 0)),
		mk("ord_damaged", BuyerAlice, -1*time.Hour, at(-1*time.Hour),
			ln("l1", "prawn-250", "FreshCo", "Prawns, medium, 250 g", 1, 35000, 250)),
		mk("ord_wrong", BuyerAlice, -4*time.Hour, at(-4*time.Hour),
			ln("l1", "fish-fillet-300", "FreshCo", "Basa fillet, 300 g", 1, 28000, 300)),
		mk("ord_late", BuyerAlice, -5*time.Hour, at(-2*time.Hour),
			ln("l1", "chk-curry-500", "FreshCo", "Chicken curry cut, 500 g", 2, 20000, 500)),
		mk("ord_ontime", BuyerAlice, -3*time.Hour, at(-170*time.Minute),
			ln("l1", "chk-curry-500", "FreshCo", "Chicken curry cut, 500 g", 1, 20000, 500)),
		mk("ord_undelivered", BuyerAlice, -3*time.Hour, nil,
			ln("l1", "chk-keema-450", "FreshCo", "Chicken keema, 450 g", 1, 26000, 450)),
		mk("ord_old", BuyerAlice, -72*time.Hour, at(-72*time.Hour),
			ln("l1", "chk-breast-500", "FreshCo", "Chicken breast, boneless, 500 g", 1, 30000, 500)),
		mk("ord_bob", BuyerBob, -2*time.Hour, at(-2*time.Hour),
			ln("l1", "chk-breast-500", "FreshCo", "Chicken breast, boneless, 500 g", 1, 30000, 500)),
		subst,
	}
	m := make(map[string]*Order, len(o))
	for _, x := range o {
		m[x.ID] = x
	}
	return m
}
