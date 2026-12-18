package model

import "time"

// WeightBand is the accepted delivered weight relative to declared, in percent.
type WeightBand struct {
	MinPct float64 `json:"min_pct"`
	MaxPct float64 `json:"max_pct"`
}

// Unavailable actions for a line with nothing acceptable in stock.
const (
	OnUnavailableDropLine    = "drop_line"
	OnUnavailableCancelOrder = "cancel_order"
	OnUnavailableAskUser     = "ask_user"
)

// LineTolerance is what the user approved for one line in advance.
type LineTolerance struct {
	Alternates    []string    `json:"alternates,omitempty"`
	MaxPriceDelta int64       `json:"max_price_delta,omitempty"`
	WeightBand    *WeightBand `json:"weight_band,omitempty"`
	QtyFloor      *int        `json:"qty_floor,omitempty"`
	BrandLock     bool        `json:"brand_lock,omitempty"`
	OnUnavailable string      `json:"on_unavailable,omitempty"`
}

// SubstitutionPolicy is the order-level tolerance.
type SubstitutionPolicy struct {
	LatestSlotEnd       *time.Time `json:"latest_slot_end,omitempty"`
	MaxOrderTotal       *int64     `json:"max_order_total,omitempty"`
	MaxSubstitutedLines *int       `json:"max_substituted_lines,omitempty"`
}

// Report line statuses.
const (
	LineFulfilled   = "fulfilled"
	LineSubstituted = "substituted"
	LinePartial     = "partial"
	LineDropped     = "dropped"
)

// ReportLine is what the business actually sent for one ordered line.
type ReportLine struct {
	LineID    string  `json:"line_id"`
	Status    string  `json:"status"`
	SKU       string  `json:"sku,omitempty"`
	Brand     string  `json:"brand,omitempty"`
	Quantity  int     `json:"quantity"`
	Grams     float64 `json:"grams,omitempty"`
	UnitPrice int64   `json:"unit_price,omitempty"`
	Rule      string  `json:"rule,omitempty"`
}

// SubstitutionReport is attached to the order once it's packed.
type SubstitutionReport struct {
	Lines   []ReportLine `json:"lines"`
	SlotEnd *time.Time   `json:"slot_end,omitempty"`
	Total   *int64       `json:"total,omitempty"`
}

// OrderedLine is the buyer's view of a line as ordered, with its tolerance.
type OrderedLine struct {
	LineID        string         `json:"line_id"`
	SKU           string         `json:"sku"`
	Brand         string         `json:"brand,omitempty"`
	Name          string         `json:"name,omitempty"`
	Quantity      int            `json:"quantity"`
	UnitPrice     int64          `json:"unit_price"`
	DeclaredGrams float64        `json:"declared_grams,omitempty"`
	Tolerance     *LineTolerance `json:"substitution_tolerance,omitempty"`
}

// OrderView is what GET /orders/{id} returns in the reference merchant: the
// ordered lines with their tolerance, the order policy and the report.
type OrderView struct {
	ID          string              `json:"id"`
	Currency    string              `json:"currency"`
	Lines       []OrderedLine       `json:"lines"`
	SlotEnd     time.Time           `json:"slot_end"`
	DeliveredAt *time.Time          `json:"delivered_at,omitempty"`
	Policy      *SubstitutionPolicy `json:"substitution_policy,omitempty"`
	Report      *SubstitutionReport `json:"substitution_report,omitempty"`
}
