// Package buyermcp turns ACRP into MCP tools for a buyer's agent: read the
// merchant's rules, check an order's substitutions, and open, follow and
// settle resolution cases.
package buyermcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/asinha07/acrp/pkg/client"
	"github.com/asinha07/acrp/pkg/mcp"
	"github.com/asinha07/acrp/pkg/model"
	"github.com/asinha07/acrp/pkg/tolerance"
)

// Version of the MCP server.
const Version = "0.1.1"

const instructions = `These tools let you resolve problems with a delivered order on the user's behalf, using the merchant's ACRP endpoints.

Work in this order: call acrp_merchant_info to learn which problems and outcomes the merchant handles, call acrp_check_order to see what was delivered and whether any substitution broke the user's limits, then open a case with resolution_open.

Amounts are integers in minor units (paise for INR, cents for USD). Show them to the user in normal currency.

Never accept, counter, withdraw or escalate without the user's explicit go-ahead for that exact step. Tell the user what the merchant offered, in plain words, before asking.`

// New builds the MCP server for one merchant and one buyer token.
func New(c *client.Client) *mcp.Server {
	h := &handlers{c: c}
	obj := func(props map[string]any, required ...string) map[string]any {
		s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	enum := func(desc string, vals ...string) map[string]any {
		return map[string]any{"type": "string", "description": desc, "enum": vals}
	}
	lines := map[string]any{
		"type": "array", "minItems": 1, "description": "Order lines the problem is about, with how many units.",
		"items": obj(map[string]any{
			"line_id":  str("Line id from acrp_check_order."),
			"quantity": map[string]any{"type": "integer", "minimum": 1},
		}, "line_id", "quantity"),
	}
	evidence := map[string]any{
		"type": "array", "description": "Evidence items. A weight_reading should carry a measurement.",
		"items": obj(map[string]any{
			"type":        enum("Kind of evidence.", "photo", "weight_reading", "delivery_proof", "chat_log", "other"),
			"uri":         str("Where the evidence file can be fetched."),
			"sha256":      str("Lowercase hex SHA-256 of the file."),
			"captured_at": str("RFC 3339 time the evidence was captured."),
			"description": str("What the evidence shows."),
			"measurement": obj(map[string]any{
				"value":          map[string]any{"type": "number", "minimum": 0},
				"unit":           enum("Unit of the reading.", "g", "kg", "ml", "l", "count", "minutes"),
				"declared_value": map[string]any{"type": "number", "minimum": 0},
			}, "value", "unit"),
		}, "type", "uri", "sha256", "captured_at"),
	}
	reasons := []string{"missing_item", "wrong_item", "damaged", "quality_issue", "weight_short", "late_delivery", "not_delivered", "changed_mind", "substitution_out_of_tolerance"}
	outcomes := []string{"refund_full", "refund_partial", "replacement", "store_credit"}
	id := str("Resolution case id, such as res_1.")
	readOnly := map[string]any{"readOnlyHint": true, "openWorldHint": true}
	acts := func(destructive bool) map[string]any {
		return map[string]any{"readOnlyHint": false, "destructiveHint": destructive, "idempotentHint": false, "openWorldHint": true}
	}

	return &mcp.Server{
		Name: "acrp", Version: Version, Instructions: instructions,
		Tools: []mcp.Tool{
			{Name: "acrp_merchant_info", Title: "Merchant resolution rules",
				Description: "Read which problems the merchant resolves, which outcomes it offers, how long after delivery a case can be opened, and its deadlines.",
				InputSchema: obj(map[string]any{}), Annotations: readOnly, Handler: h.info},
			{Name: "acrp_check_order", Title: "Check an order",
				Description: "Read an order's lines and, if the merchant substituted anything, check each substitution against the limits the user approved. Returns any breaches with the reason code to open a case with.",
				InputSchema: obj(map[string]any{"order_id": str("Order id.")}, "order_id"), Annotations: readOnly, Handler: h.checkOrder},
			{Name: "resolution_open", Title: "Open a resolution case",
				Description: "Open a case about a problem with specific order lines. The merchant may answer at once with an offer, a request for evidence, or a rejection. Confirm the problem with the user before opening.",
				InputSchema: obj(map[string]any{
					"order_id":          str("Order id."),
					"reason_code":       enum("What went wrong.", reasons...),
					"lines":             lines,
					"requested_outcome": enum("What the user would like, if they said.", outcomes...),
					"evidence":          evidence,
					"mandate_ref":       str("Pointer to the user's purchase approval record, if you have one."),
				}, "order_id", "reason_code", "lines"),
				Annotations: acts(false), Handler: h.open},
			{Name: "resolution_get", Title: "Read a case",
				Description: "Read a case's current state, offer, deadline and history.",
				InputSchema: obj(map[string]any{"resolution_id": id}, "resolution_id"), Annotations: readOnly, Handler: h.get},
			{Name: "resolution_add_evidence", Title: "Send evidence",
				Description: "Attach evidence to a case, usually after the merchant asked for it.",
				InputSchema: obj(map[string]any{"resolution_id": id, "evidence": evidence}, "resolution_id", "evidence"),
				Annotations: acts(false), Handler: h.evidence},
			{Name: "resolution_accept", Title: "Accept the offer",
				Description: "Accept the merchant's current offer. Only call this after the user has explicitly agreed to this exact offer. Accepting ends the negotiation.",
				InputSchema: obj(map[string]any{"resolution_id": id, "offer_id": str("The current offer's id.")}, "resolution_id", "offer_id"),
				Annotations: acts(true), Handler: h.accept},
			{Name: "resolution_counter", Title: "Counter the offer",
				Description: "Propose a different outcome to the merchant's current offer. The merchant allows a limited number of counters. Only call with the user's agreement to the counter.",
				InputSchema: obj(map[string]any{
					"resolution_id": id, "offer_id": str("The offer being countered."),
					"outcome": enum("Outcome the user wants instead.", outcomes...),
					"amount":  map[string]any{"type": "integer", "minimum": 0, "description": "Amount in minor units, for refunds and store credit."},
					"note":    str("Short reason for the merchant."),
				}, "resolution_id", "offer_id", "outcome"),
				Annotations: acts(false), Handler: h.counter},
			{Name: "resolution_withdraw", Title: "Withdraw the case",
				Description: "Drop the case. This can't be undone. Only call when the user asks to drop it.",
				InputSchema: obj(map[string]any{"resolution_id": id}, "resolution_id"), Annotations: acts(true), Handler: h.withdraw},
			{Name: "resolution_escalate", Title: "Hand to a person",
				Description: "Hand the case to a person at the merchant. Agent actions stop after this. Use when the user wants a human or the case is stuck.",
				InputSchema: obj(map[string]any{"resolution_id": id, "note": str("Why a person is needed.")}, "resolution_id", "note"),
				Annotations: acts(true), Handler: h.escalate},
		},
	}
}

type handlers struct{ c *client.Client }

func (h *handlers) info(ctx context.Context, _ json.RawMessage) (*mcp.Result, error) {
	p, err := h.c.Profile(ctx)
	if err != nil {
		return nil, describe(err)
	}
	cfg, ver, ok := p.Resolution()
	if !ok {
		return &mcp.Result{Text: "This merchant doesn't support ACRP resolution cases.", IsError: true}, nil
	}
	_, subst := p.Capabilities["dev.acrp.shopping.substitution"]
	rounds := cfg.MaxCounterRounds
	if rounds == 0 {
		rounds = 2 // spec default
	}
	text := fmt.Sprintf("The merchant handles %s, and can offer %s. Cases can be opened up to %d hours after delivery. The merchant answers within %d minutes, you have %d minutes to send evidence when asked, and up to %d counters are allowed.",
		joinCodes(cfg.ReasonCodes), joinOutcomes(cfg.Outcomes), cfg.WindowHours,
		cfg.Deadlines.RespondMinutes, cfg.Deadlines.EvidenceMinutes, rounds)
	if cfg.Environment == "sandbox" {
		text += " This is a sandbox: no real money moves."
	}
	return &mcp.Result{Text: text, Structured: map[string]any{"version": ver, "config": cfg, "substitution_extension": subst}}, nil
}

func (h *handlers) checkOrder(ctx context.Context, args json.RawMessage) (*mcp.Result, error) {
	var a struct {
		OrderID string `json:"order_id"`
	}
	if err := mcp.Decode(args, &a); err != nil {
		return nil, err
	}
	o, err := h.c.Order(ctx, a.OrderID)
	if err != nil {
		return nil, describe(err)
	}
	breaches := tolerance.Check(o.Lines, o.Policy, o.Report)
	var text string
	switch {
	case o.Report == nil:
		text = fmt.Sprintf("Order %s has %d lines and no substitution report.", o.ID, len(o.Lines))
	case len(breaches) == 0:
		text = fmt.Sprintf("Order %s: every line was filled inside the limits the user approved.", o.ID)
	default:
		var b strings.Builder
		fmt.Fprintf(&b, "Order %s has %d substitution problem(s):", o.ID, len(breaches))
		for _, x := range breaches {
			line := "whole order"
			if x.LineID != "" {
				line = "line " + x.LineID
			}
			fmt.Fprintf(&b, "\n- %s: %s (%s). Suggested reason: %s.", line, x.Detail, x.Code, x.Reason)
		}
		if ls := tolerance.Lines(breaches); len(ls) > 0 {
			fmt.Fprintf(&b, "\nAsk the user whether to open a substitution_out_of_tolerance case for %s.", strings.Join(ls, ", "))
		}
		text = b.String()
	}
	return &mcp.Result{Text: text, Structured: map[string]any{"order": o, "breaches": nonNil(breaches)}}, nil
}

func (h *handlers) open(ctx context.Context, args json.RawMessage) (*mcp.Result, error) {
	var a client.OpenRequest
	if err := mcp.Decode(args, &a); err != nil {
		return nil, err
	}
	return caseResult(h.c.Open(ctx, a))
}

type idArg struct {
	ResolutionID string `json:"resolution_id"`
}

func (h *handlers) get(ctx context.Context, args json.RawMessage) (*mcp.Result, error) {
	var a idArg
	if err := mcp.Decode(args, &a); err != nil {
		return nil, err
	}
	return caseResult(h.c.Get(ctx, a.ResolutionID))
}

func (h *handlers) evidence(ctx context.Context, args json.RawMessage) (*mcp.Result, error) {
	var a struct {
		ResolutionID string           `json:"resolution_id"`
		Evidence     []model.Evidence `json:"evidence"`
	}
	if err := mcp.Decode(args, &a); err != nil {
		return nil, err
	}
	return caseResult(h.c.AddEvidence(ctx, a.ResolutionID, a.Evidence))
}

func (h *handlers) accept(ctx context.Context, args json.RawMessage) (*mcp.Result, error) {
	var a struct {
		ResolutionID string `json:"resolution_id"`
		OfferID      string `json:"offer_id"`
	}
	if err := mcp.Decode(args, &a); err != nil {
		return nil, err
	}
	return caseResult(h.c.Accept(ctx, a.ResolutionID, a.OfferID))
}

func (h *handlers) counter(ctx context.Context, args json.RawMessage) (*mcp.Result, error) {
	var a struct {
		ResolutionID string        `json:"resolution_id"`
		OfferID      string        `json:"offer_id"`
		Outcome      model.Outcome `json:"outcome"`
		Amount       int64         `json:"amount"`
		Note         string        `json:"note"`
	}
	if err := mcp.Decode(args, &a); err != nil {
		return nil, err
	}
	return caseResult(h.c.Counter(ctx, a.ResolutionID, model.Counter{OfferID: a.OfferID, Outcome: a.Outcome, Amount: a.Amount, Note: a.Note}))
}

func (h *handlers) withdraw(ctx context.Context, args json.RawMessage) (*mcp.Result, error) {
	var a idArg
	if err := mcp.Decode(args, &a); err != nil {
		return nil, err
	}
	return caseResult(h.c.Withdraw(ctx, a.ResolutionID))
}

func (h *handlers) escalate(ctx context.Context, args json.RawMessage) (*mcp.Result, error) {
	var a struct {
		ResolutionID string `json:"resolution_id"`
		Note         string `json:"note"`
	}
	if err := mcp.Decode(args, &a); err != nil {
		return nil, err
	}
	return caseResult(h.c.Escalate(ctx, a.ResolutionID, a.Note))
}

// ---- formatting ----

func caseResult(c *model.Resolution, err error) (*mcp.Result, error) {
	if err != nil {
		return nil, describe(err)
	}
	return &mcp.Result{Text: Summary(c), Structured: c}, nil
}

// describe turns a merchant refusal into a sentence the model can act on.
func describe(err error) error {
	var ae *client.APIError
	if !errors.As(err, &ae) {
		return fmt.Errorf("couldn't reach the merchant: %v", err)
	}
	hint := map[string]string{
		"unauthenticated":     "The merchant didn't accept the buyer's credentials. The user needs to link their account again.",
		"insufficient_scope":  "The linked account can read cases but not act on them.",
		"not_found":           "No such order or case for this buyer.",
		"invalid_transition":  "That step isn't allowed in the case's current state. Read the case and check its state.",
		"stale_offer":         "That isn't the current offer. Read the case to get the latest offer id.",
		"offer_expired":       "The offer expired. The case is closed; the user can open a new one if still inside the window.",
		"counter_limit":       "No counters left. The user can accept the current offer, withdraw, or escalate to a person.",
		"outside_window":      "It's too late to open a case for this order.",
		"unsupported_reason":  "The merchant doesn't handle this kind of problem. Check acrp_merchant_info.",
		"unsupported_outcome": "The merchant doesn't offer that outcome. Check acrp_merchant_info.",
	}[ae.Code]
	msg := strings.TrimRight(ae.Message, ". ")
	if hint == "" {
		return fmt.Errorf("merchant refused (%s): %s.", ae.Code, msg)
	}
	return fmt.Errorf("merchant refused (%s): %s. %s", ae.Code, msg, hint)
}

// Money formats minor units with the currency code.
func Money(minor int64, currency string) string {
	return fmt.Sprintf("%s %d.%02d", currency, minor/100, minor%100)
}

// Summary describes a case in a sentence or two for the model to relay.
func Summary(c *model.Resolution) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Case %s on order %s is %s.", c.ID, c.OrderID, strings.ReplaceAll(string(c.State), "_", " "))
	switch c.State {
	case model.StateOffered:
		o := c.Offer
		fmt.Fprintf(&b, " Offer %s: %s", o.OfferID, describeOutcome(o.Outcome, o.Amount, c.Currency))
		if o.PickupRequired {
			b.WriteString(", with a pickup of the item")
		}
		fmt.Fprintf(&b, ", valid until %s.", o.ExpiresAt.Format("2 Jan 15:04 MST"))
		if o.Note != "" {
			fmt.Fprintf(&b, " Merchant's note: %q", o.Note)
		}
		b.WriteString(" Ask the user before accepting or countering.")
	case model.StateInfoNeeded:
		fmt.Fprintf(&b, " The merchant asks: %q", c.Note)
	case model.StateRejected:
		fmt.Fprintf(&b, " Reason: %q The user can escalate to a person if they disagree.", c.Note)
	case model.StateSettled:
		s := c.Settlement
		ref := s.PSPReference + s.CreditReference + s.ShipmentReference
		fmt.Fprintf(&b, " %s, reference %s.", capitalise(describeOutcome(s.Outcome, s.Amount, c.Currency)), ref)
	case model.StateFulfilling:
		b.WriteString(" The replacement or pickup is on its way.")
	case model.StateCountered, model.StateRequested:
		b.WriteString(" Waiting for the merchant.")
	}
	if c.DeadlineAt != nil && !c.State.Terminal() {
		fmt.Fprintf(&b, " Next deadline: %s.", c.DeadlineAt.Format("2 Jan 15:04 MST"))
	}
	return b.String()
}

func describeOutcome(o model.Outcome, amount int64, cur string) string {
	switch o {
	case model.OutcomeRefundFull:
		return "full refund of " + Money(amount, cur)
	case model.OutcomeRefundPartial:
		return "partial refund of " + Money(amount, cur)
	case model.OutcomeStoreCredit:
		return "store credit of " + Money(amount, cur)
	case model.OutcomeReplacement:
		return "a replacement"
	}
	return string(o)
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func joinCodes(rs []model.ReasonCode) string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = strings.ReplaceAll(string(r), "_", " ")
	}
	return strings.Join(out, ", ")
}

func joinOutcomes(os []model.Outcome) string {
	out := make([]string, len(os))
	for i, o := range os {
		out[i] = strings.ReplaceAll(string(o), "_", " ")
	}
	return strings.Join(out, ", ")
}

func nonNil(b []tolerance.Breach) []tolerance.Breach {
	if b == nil {
		return []tolerance.Breach{}
	}
	return b
}
