# Conformance

`acrp-conform` checks that an implementation follows the rules every ACRP business must share. It doesn't test refund policy: whether a 14% shortfall earns a 14% refund is the business's decision. It tests that the protocol behaves the same everywhere: transitions, error codes, deadlines, amounts, authorisation, schema shape and signed webhooks.

## How it works

1. It reads `GET /_sandbox/fixtures` to get test tokens and fixture orders ([spec section 14](../spec/resolution.md#14-sandbox)).
2. Before each check it calls `POST /_sandbox/reset` with `auto_decide: false`, so the business never acts on its own.
3. It plays the buyer through the normal REST endpoints and plays the business through `POST /_sandbox/resolutions/{id}/decide`, moving time with `POST /_sandbox/clock`.
4. It validates every case it receives against the JSON Schema.

## Running it

```
acrp-conform -base https://sandbox.merchant.example
acrp-conform -base http://localhost:8080 -webhook-listen :9099 -webhook-url http://localhost:9099/acrp
acrp-conform -list
acrp-conform -only open,offer-expiry -json
```

The webhook check needs a URL the business can reach. For a remote sandbox, put a tunnel in front of `-webhook-listen` and pass the tunnel's URL as `-webhook-url`. Without both flags, that check is skipped.

Exit codes: 0 when nothing failed, 1 when a check failed, 2 when the suite couldn't start (no sandbox, bad fixtures).

## The checks

| Id | Rule | Spec |
| --- | --- | --- |
| `profile` | Capability declared with reason codes, outcomes, window, all three deadlines, `environment: sandbox` and signing keys | 3, 13, 14 |
| `auth-required` | No token gets 401 `unauthenticated` with a Bearer challenge | 12 |
| `read-only-scope` | A `:read` token can't open a case: 403 `insufficient_scope` | 12 |
| `other-buyer-hidden` | Another buyer's order gets 404 `not_found` | 12 |
| `open` | A new case is `requested`, with one history event and `deadline_at` = created + `respond_minutes` | 5, 6 |
| `unsupported-reason` | A reason outside the profile gets 422 `unsupported_reason` | 3 |
| `outside-window` | An order past the window gets 422 `outside_window` | 3 |
| `invalid-input` | The same line listed twice, or evidence with a malformed hash, gets 422 `invalid_input` | 5, 9, 11 |
| `business-escalate` | The business can hand a case to a person, recorded with actor `business` | 5 |
| `invalid-transition` | Accepting with no offer gets 409 `invalid_transition` and the case doesn't change | 5 |
| `offer-accept-settle` | Offer, 409 `stale_offer` for an old id, accept, settle with a `test_` reference | 5, 7, 8 |
| `amount-rules` | Partial refund of 0 or the full total, full refund under the total, a replacement with an amount and zero store credit all get 422 `invalid_amount` | 7 |
| `counter-limit` | The counter after `max_counter_rounds` gets 422 `counter_limit` | 5 |
| `offer-expiry` | An offer left past `expires_at` expires, and accepting it gets 422 `offer_expired` | 6, 11 |
| `business-deadline` | A case the business ignores past `respond_minutes` goes to `escalated_to_human` | 6 |
| `evidence-deadline` | A case where the buyer ignores an info request past `evidence_minutes` expires | 6 |
| `evidence-loop` | `request_info` needs a note, and evidence sent afterwards returns the case to `requested` | 5, 9 |
| `withdraw` | Withdraw is terminal; withdrawing again gets 409 | 5 |
| `escalate` | Escalating without a note gets 422 `missing_note`; with one, the case is `escalated_to_human` | 5 |
| `replacement-fulfilment` | A replacement can't settle before `begin_fulfilment` | 5, 8 |
| `order-view` | The buyer can read their order, its substitution report passes the schema, and another buyer's order is 404 | substitution 5, 12 |
| `webhooks` | Each state change sends one event with a valid RFC 9421 signature from a published key, and a body that passes the schema | 13 |

## The reference merchant passes

`make conform` starts the reference merchant as a sandbox and runs the full suite against it. CI does the same on every push, and `pkg/conform`'s tests also check that a deliberately broken merchant fails.
