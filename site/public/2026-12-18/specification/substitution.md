# ACRP substitution tolerance extension

- **Status:** Draft 0.1, not yet proposed upstream
- **Extension name:** `dev.acrp.shopping.substitution`
- **Version:** `2026-12-18`
- **Extends:** `dev.ucp.shopping.cart`, `dev.ucp.shopping.checkout`, `dev.ucp.shopping.order`
- **License:** Apache 2.0

The key words MUST, MUST NOT, SHOULD and MAY are used as described in RFC 2119.

## 1. Purpose

Groceries and other perishables are often filled with what's in stock on the day. Today an agent either approves an exact cart, which then gets changed without asking, or the user is pinged again at packing time. This extension lets the user approve a range of outcomes up front. The business fills inside that range, reports what it actually sent, and the buyer agent checks the report.

When the report shows a line outside the range, the buyer agent opens an ACRP resolution with reason `substitution_out_of_tolerance`. That is the link between the two specs.

## 2. Where the fields go

| Parent capability | Field added | Set by |
| --- | --- | --- |
| cart, checkout | `substitution_tolerance` on each line, and `substitution_policy` on the cart or checkout | Platform, from the user's choices |
| order | `substitution_report` on the order | Business, once the order is packed |

The tolerance in force is the one on the completed checkout. It SHOULD be included in whatever record the user signed for the purchase (an AP2 mandate or similar), so the business can prove later that a substitution was approved.

## 3. Line tolerance

| Field | Type | Meaning | Default |
| --- | --- | --- | --- |
| `alternates` | array of SKU strings, best first | Products the user accepts in place of this one | none, so no substitution |
| `max_price_delta` | integer, minor units per unit | The most extra the user will pay per unit for an alternate | 0 |
| `weight_band` | `{ "min_pct": -5, "max_pct": 10 }` | Accepted delivered weight against declared weight, for variable-weight items | no check |
| `qty_floor` | integer | The fewest units the user still wants | the ordered quantity |
| `brand_lock` | boolean | Whether an alternate must be the same brand | false |
| `on_unavailable` | `drop_line`, `cancel_order` or `ask_user` | What to do when nothing acceptable is in stock | `ask_user` |

## 4. Order policy

| Field | Type | Meaning |
| --- | --- | --- |
| `latest_slot_end` | RFC 3339 time | The latest delivery slot the user accepts if the order is rescheduled |
| `max_order_total` | integer, minor units | Cap on the final charged total after substitutions |
| `max_substituted_lines` | integer | The most lines that may be substituted before the user must be asked |

## 5. Substitution report

The business adds a report to the order once it's packed. For each line:

| Field | Meaning |
| --- | --- |
| `line_id` | The ordered line |
| `status` | `fulfilled`, `substituted`, `partial` or `dropped` |
| `sku`, `brand` | What was actually sent |
| `quantity` | Units sent |
| `grams` | Total delivered weight, for variable-weight items |
| `unit_price` | Price charged per unit, in minor units |
| `rule` | Free text naming the tolerance rule the business relied on |

At order level, the report carries `slot_end` (the slot the order is now booked for) and `total` (the final charged total).

## 6. Checking a report

A buyer agent checks each line against its tolerance and the order against the policy. These breach codes are normative, so every agent reaches the same answer:

| Code | When |
| --- | --- |
| `unapproved_alternate` | `substituted` with a SKU not in `alternates` |
| `brand_changed` | `substituted`, `brand_lock` is true and the brand differs from the ordered one |
| `price_delta_exceeded` | `unit_price` minus the ordered unit price is more than `max_price_delta` |
| `weight_out_of_band` | `grams` falls outside `weight_band` applied to the ordered declared grams per unit × units sent |
| `below_quantity_floor` | `quantity` is below `qty_floor` on a `fulfilled`, `substituted` or `partial` line |
| `dropped_without_consent` | `dropped` while `on_unavailable` is not `drop_line` |
| `too_many_substitutions` | More `substituted` lines than `max_substituted_lines` |
| `order_total_exceeded` | `total` is above `max_order_total` |
| `slot_too_late` | `slot_end` is after `latest_slot_end` |
| `missing_from_report` | An ordered line has no entry in the report |

A line breach SHOULD lead to a resolution with reason `substitution_out_of_tolerance` on that line. `too_many_substitutions` and `order_total_exceeded` apply to every substituted line. `slot_too_late` is better raised as `late_delivery` once the order arrives.

The business SHOULD run the same check before shipping and ask the user, or follow `on_unavailable`, whenever a line would breach. A business that ships a breaching line SHOULD expect the full price of that line to be refunded.

## 7. Example

```json
"lines": [
  {
    "line_id": "l1",
    "sku": "chk-breast-500",
    "quantity": 1,
    "substitution_tolerance": {
      "alternates": ["chk-thigh-500", "chk-drumstick-500"],
      "max_price_delta": 4000,
      "weight_band": { "min_pct": -5, "max_pct": 10 },
      "brand_lock": true,
      "on_unavailable": "drop_line"
    }
  }
],
"substitution_policy": { "max_substituted_lines": 2, "max_order_total": 120000 }
```

## 8. Open questions

1. Should alternates be allowed as categories ("any boneless chicken") as well as SKUs?
2. Should the business be able to propose a substitution live and wait a short time for the agent to approve it, as a middle path between fixed tolerance and asking the user?
