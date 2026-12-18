# Reference merchant policy

The reference merchant decides cases automatically, using a generic set of rules for perishable D2C groceries. These rules aren't part of the ACRP spec. They exist so the demo and the scenario files have realistic behaviour, and any real business replaces them with its own.

All amounts are in paise. The rules live in `pkg/refmerchant/policy.go`.

## Opening a case

| Reason | Evidence needed | Offer |
| --- | --- | --- |
| `missing_item` | None | Full refund of the missing lines |
| `not_delivered` | None if the order was never marked delivered; otherwise a photo or delivery proof | Full refund |
| `weight_short` | A `weight_reading` with a measurement in g or kg, one line per case | Partial refund in proportion to the shortfall. A shortfall of 5% or less is rejected as within tolerance. |
| `damaged`, `quality_issue` | A photo | Replacement with no pickup, because perishables aren't collected back |
| `wrong_item` | A photo | Replacement with pickup of the wrong item |
| `late_delivery` | None; lateness comes from the order's slot and delivery time | Up to 30 minutes late: rejected. 30 minutes to 2 hours: store credit of 10% of the order. Over 2 hours: 25%. |
| `substitution_out_of_tolerance` | None; the merchant checks its own substitution report against the user's limits | Full refund of every line in the case that breaks the limits. Rejected if none do. |
| `changed_mind` | n/a | Not in the profile, so the spec refuses it with `unsupported_reason` |

The business always measures a shortfall against its own declared weight, not the figure the buyer agent sends.

## Counters

- A counter for a replacement is always agreed.
- For damaged, poor-quality or wrong items, a counter for a refund up to the lines total is always agreed. The buyer can choose money over a replacement.
- For other reasons, the merchant agrees to a counter up to 25% above its last offer. Above that, it repeats its last offer with the note "This is our best offer."
- After two counters, the spec refuses a third with `counter_limit`.

## Timing

- Offers are valid for 12 hours.
- Accepted refunds and store credit settle at once, with references `rfnd_<case>` and `cred_<case>`.
- Replacements stay in `fulfilling` until the sandbox marks them delivered with `POST /_sandbox/resolutions/{id}/decide` and `{"action": "settle"}`. They then settle with `shp_<case>`.
- In a sandbox every reference starts with `test_`.
- Deadlines come from the profile: 4 hours for the business to respond, 24 hours for the buyer agent to send evidence, 72 hours to fulfil.

## Demo orders

| Order | Set up for |
| --- | --- |
| `ord_weight` | Chicken breast, 500 g declared |
| `ord_missing` | Mutton plus three egg packs |
| `ord_damaged` | Prawns, 250 g |
| `ord_wrong` | Basa fillet |
| `ord_late` | Delivered 3 hours after the slot |
| `ord_ontime` | Delivered 10 minutes after the slot |
| `ord_undelivered` | Never delivered |
| `ord_old` | Delivered 72 hours ago, outside the window |
| `ord_subst` | Three lines filled with substitutions: chicken thigh for breast (inside the limits), a different brand of prawns (outside them), and two of three egg packs (at the quantity floor) |
| `ord_bob` | Belongs to another buyer, for ownership checks |

## Demo credentials

| Token | Buyer | Scopes |
| --- | --- | --- |
| `test_buyer_alice` | Alice, who owns every order except `ord_bob` | read and manage |
| `test_readonly_alice` | Alice | read only |
| `test_buyer_bob` | Bob, who owns `ord_bob` | read and manage |

## To tune with real rules

These numbers are placeholders: the 5% weight tolerance, the 30-minute grace period, the 10% and 25% credits, the 25% counter ceiling, and no pickup for perishables. Swap in the real ones, in generic form, before the repo goes public.

## Limits of the reference merchant

It's built to demonstrate and test the protocol, not to run a shop:

- Everything is in memory and lost on restart.
- Webhook events go to every registered URL, not only the URLs of the buyer who owns the case.
- Webhooks are sent once, while the request is being handled, with no retries. Section 13 asks real businesses to retry for 24 hours.
- The business answers instantly. A real one would decide some cases later, which is what the respond deadline is for.
