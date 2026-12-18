# ACRP resolution capability

- **Status:** Draft 0.1, not yet proposed upstream
- **Capability name:** `dev.acrp.shopping.resolution`
- **Version:** `2026-12-18`
- **Depends on:** `dev.ucp.shopping.order`
- **License:** Apache 2.0

The key words MUST, MUST NOT, SHOULD and MAY are used as described in RFC 2119.

## 1. Purpose

UCP's order capability tells a platform what happened to an order. This capability lets the platform, acting for a buyer, do something about it: open a case against specific order lines, receive the business's offer, accept or counter it, and get a record of how it was settled.

The capability carries decisions and references only. Money moves through the business's existing payment service provider, and goods move through its existing logistics. A settlement points at those systems; it never replaces them.

## 2. Roles

| Role | In UCP terms | Can do |
| --- | --- | --- |
| Buyer agent | Platform | open, add_evidence, accept, counter, withdraw |
| Business | Business | request_info, offer, reject, begin_fulfilment, settle |
| Either side or the clock | n/a | escalate, expire |

## 3. Declaring support

A business declares the capability in its profile with a `config` block:

```json
"dev.acrp.shopping.resolution": [
  {
    "version": "2026-12-18",
    "spec": "https://acrp.dev/2026-12-18/specification/resolution",
    "schema": "https://acrp.dev/2026-12-18/schemas/shopping/resolution.json",
    "config": {
      "reason_codes": ["missing_item", "wrong_item", "damaged", "quality_issue", "weight_short", "late_delivery", "not_delivered"],
      "outcomes": ["refund_full", "refund_partial", "replacement", "store_credit"],
      "window_hours": 48,
      "max_counter_rounds": 2,
      "deadlines": { "respond_minutes": 240, "evidence_minutes": 1440, "fulfil_minutes": 4320 }
    }
  }
]
```

- `reason_codes`: the reasons this business accepts. A request with any other reason MUST be refused with `unsupported_reason`.
- `outcomes`: the outcomes this business may offer.
- `window_hours`: how long after delivery a case may be opened.
- `max_counter_rounds`: how many times the buyer agent may counter. Default 2.
- `deadlines`: see section 6.
- `environment`: `sandbox` or `production`. See section 14.

A platform MUST NOT use this capability unless `dev.ucp.shopping.order` is also active in the negotiated set.

## 4. States

| State | Meaning | Waiting on |
| --- | --- | --- |
| `requested` | A case is open | Business |
| `info_needed` | The business asked for evidence | Buyer agent |
| `offered` | An offer is on the table | Buyer agent |
| `countered` | The buyer agent proposed another outcome | Business |
| `accepted` | The buyer agent accepted an offer | Business |
| `fulfilling` | A pickup or replacement shipment is under way | Business |
| `settled` | Terminal. Money or goods have moved | Nobody |
| `rejected` | Terminal. The business declined | Nobody |
| `withdrawn` | Terminal. The buyer agent dropped the case | Nobody |
| `expired` | Terminal. The buyer side let a deadline pass | Nobody |
| `escalated_to_human` | Terminal for agents. A person on the business side takes over | Business staff |

## 5. Transitions

| Action | Actor | From | To | Rules |
| --- | --- | --- | --- | --- |
| `open` | Buyer agent | (none) | `requested` | At least one line. Reason in profile. Inside `window_hours`. |
| `add_evidence` | Buyer agent | `requested`, `info_needed` | `requested` | At least one evidence item. |
| `request_info` | Business | `requested` | `info_needed` | MUST name what is missing in `note`. |
| `offer` | Business | `requested`, `countered` | `offered` | Outcome in profile. `expires_at` in the future. Amount rules in 7. |
| `reject` | Business | `requested`, `info_needed`, `countered` | `rejected` | MUST give a `note`. |
| `accept` | Buyer agent | `offered` | `accepted` | Offer not expired. MUST quote the current `offer_id`. |
| `counter` | Buyer agent | `offered` | `countered` | Counter rounds used < `max_counter_rounds`. |
| `withdraw` | Buyer agent | `requested`, `info_needed`, `offered`, `countered` | `withdrawn` | None. |
| `begin_fulfilment` | Business | `accepted` | `fulfilling` | Required when the accepted offer has `pickup_required` or outcome `replacement`. |
| `settle` | Business | `accepted`, `fulfilling` | `settled` | From `accepted` only when fulfilment is not required. Reference rules in 8. |
| `escalate` | Either, or the clock | any non-terminal | `escalated_to_human` | MUST give a `note`. |
| `expire` | The clock | `offered`, `info_needed` | `expired` | See 6. |

Any other action in any other state MUST be refused with `invalid_transition`, and the case MUST NOT change.

## 6. Deadlines

Each waiting state has a deadline, set when the case enters it:

| State | Deadline | If missed |
| --- | --- | --- |
| `requested`, `countered` | `respond_minutes` | `escalated_to_human` |
| `info_needed` | `evidence_minutes` | `expired` |
| `offered` | the offer's `expires_at` | `expired` |
| `accepted`, `fulfilling` | `fulfil_minutes` | `escalated_to_human` |

A missed business deadline escalates, because the buyer should never lose a case to the business's silence. A missed buyer deadline expires the case. Either side MUST be able to read the current `deadline_at` on the case.

## 7. Offers and amounts

All amounts are integers in minor units with an ISO 4217 `currency`, as in the rest of UCP.

- `refund_full`: `amount` MUST equal the paid total of the named lines. The business is the source of truth for that total.
- `refund_partial`: `amount` MUST be greater than 0 and less than the paid total of the named lines.
- `store_credit`: `amount` MUST be greater than 0.
- `replacement`: `amount` MUST be 0 or absent. `lines` names what will be resent.

A new offer replaces the previous one. Only the latest `offer_id` can be accepted.

## 8. Settlement

A settlement MUST carry the outcome, the amount, the time, and at least one reference:

- `psp_reference` for `refund_full` and `refund_partial`
- `credit_reference` for `store_credit`
- `shipment_reference` for `replacement`

The business sends `resolution.settled` when the reference exists in its own system. A platform SHOULD treat a settlement as a claim it can show the user, and MAY check it against the payment rail when it has access.

## 9. Evidence

Evidence items carry a `type` (`photo`, `weight_reading`, `delivery_proof`, `chat_log`, `other`), a `uri`, a `sha256` of the content, and `captured_at`. The hash lets either side prove later that the evidence wasn't changed.

Evidence that breaks these rules MUST be refused with `invalid_input`, so nothing stored is unverifiable later.

An evidence item MAY carry a `measurement` with a `value`, a `unit` (`g`, `kg`, `ml`, `l`, `count`, `minutes`) and an optional `declared_value`. This lets a business act on a reading without a person looking at a photo. A `weight_reading` SHOULD carry one.

A case MAY carry `mandate_ref`, a pointer to the record of what the user approved at purchase (an AP2 mandate or a comparable intent record). Businesses SHOULD use it when judging `wrong_item` and substitution cases.

## 10. Bindings

**REST**

| Method and path | Action |
| --- | --- |
| `POST /resolutions` | open |
| `GET /resolutions/{id}` | read the case |
| `POST /resolutions/{id}/evidence` | add_evidence |
| `POST /resolutions/{id}/accept` | accept |
| `POST /resolutions/{id}/counter` | counter |
| `POST /resolutions/{id}/withdraw` | withdraw |
| `POST /resolutions/{id}/escalate` | escalate |

Business-side actions happen inside the business's own systems. The business notifies the platform of every state change with a webhook named `resolution.<state>`, carrying the full case.

**MCP**

The same buyer actions are exposed as tools named `resolution_open`, `resolution_get`, `resolution_add_evidence`, `resolution_accept`, `resolution_counter`, `resolution_withdraw` and `resolution_escalate`, with inputs matching the REST bodies.

## 11. Errors

| Code | When |
| --- | --- |
| `invalid_transition` | The action isn't allowed in the current state, or by this actor |
| `invalid_input` | Missing or malformed fields: no lines, a line repeated or above the ordered quantity, a zero quantity, or evidence that breaks section 9 |
| `unsupported_reason` | Reason code not in the profile |
| `unsupported_outcome` | Outcome not in the profile |
| `outside_window` | Case opened after `window_hours` |
| `offer_expired` | Accept after `expires_at` |
| `stale_offer` | Accept or counter quoting an older `offer_id` |
| `counter_limit` | Counter rounds exhausted |
| `invalid_amount` | Amount breaks the rules in 7 |
| `missing_reference` | Settlement without the reference required in 8 |
| `missing_note` | request_info, reject or escalate without a note |
| `unauthenticated` | No valid credential (HTTP 401) |
| `insufficient_scope` | Token lacks the scope for this action (HTTP 403) |
| `not_found` | No such case or order for this buyer (HTTP 404) |

## 12. Authentication and authorisation

ACRP adds no transport security of its own. A platform authenticates to the business exactly as UCP requires: API key, OAuth 2.0, mTLS or HTTP Message Signatures, with the platform named in the `UCP-Agent` header.

Acting for a particular buyer needs UCP identity linking (`dev.ucp.common.identity_linking`). ACRP defines two scopes, following UCP's `<capability>:<action>` pattern:

| Scope | Allows |
| --- | --- |
| `dev.acrp.shopping.resolution:read` | `GET /resolutions/{id}`, and reading the substitution report on the buyer's orders |
| `dev.acrp.shopping.resolution:manage` | Every buyer action in section 5 |

A business that supports ACRP SHOULD list both scopes in its identity linking config.

Rules for the business:

- A request with no valid credential MUST get `401` with code `unauthenticated` and a `WWW-Authenticate: Bearer realm="ucp"` header.
- A request whose token lacks the scope MUST get `403` with code `insufficient_scope`.
- A case or order that doesn't belong to the linked buyer MUST get `404` with code `not_found`, exactly as if it didn't exist, so a platform can't probe for other people's orders.
- A business MAY accept a guest order proof in place of identity linking. How that proof is issued is out of scope for this draft.

## 13. Webhooks

Every state change MUST produce one event, sent to each webhook URL the platform registered for that buyer. The body is:

```json
{
  "id": "evt_8f2c",
  "type": "resolution.offered",
  "created_at": "2026-12-18T09:30:00Z",
  "resolution": { "...": "the full case, as GET /resolutions/{id} returns it" }
}
```

- `type` is `resolution.<state>`, for the state the case has just entered.
- `id` is unique per event. Platforms MUST treat a repeated `id` as a duplicate.
- Events can arrive out of order. A platform MUST keep whichever copy has the later `updated_at`, and MAY call `GET /resolutions/{id}` when in doubt.

**Signing.** UCP requires business-to-platform webhooks to be signed with RFC 9421 HTTP Message Signatures, using keys the business publishes as JWKs in its `/.well-known/ucp` profile. ACRP events follow those rules unchanged. The reference implementation signs with ES256, the algorithm UCP requires every verifier to support, and covers these components:

```
("@method" "@target-uri" "content-digest" "content-type");created=<unix>;keyid="<kid>"
```

`Content-Digest` is computed per RFC 9530 with `sha-256`. A platform MUST reject an event whose signature doesn't verify, whose digest doesn't match the body, or whose `created` time is more than 5 minutes off its own clock.

**Delivery.** The business SHOULD retry an event that doesn't get a `2xx` response, with exponential backoff, for at least 24 hours.

## 14. Sandbox

A business MAY run a sandbox so that platforms and the conformance suite can test against it. A sandbox declares `"environment": "sandbox"` in the capability config, and a production endpoint declares `"production"` or leaves the field out.

A sandbox MUST NOT move real money or goods. Settlement references in a sandbox MUST start with `test_`.

A sandbox MUST also serve these endpoints, which a production endpoint MUST NOT serve:

| Method and path | Does |
| --- | --- |
| `GET /_sandbox/fixtures` | Returns test credentials and fixture orders (below) |
| `POST /_sandbox/reset` | Clears all cases and returns the sandbox clock to its starting time. Body `{"auto_decide": true \| false}` turns the business's own decision logic on or off. |
| `POST /_sandbox/clock` | Body `{"advance": "5h"}` moves the sandbox clock forward and applies deadline rules |
| `POST /_sandbox/resolutions/{id}/decide` | Makes the business's next move by hand (below) |
| `POST /_sandbox/webhooks` | Body `{"url": "..."}` registers a webhook URL for the fixture buyer |

The fixtures response looks like this:

```json
{
  "buyer_token": "test_...",
  "read_only_token": "test_...",
  "orders": [
    { "role": "recent", "order_id": "...", "lines": [{ "line_id": "l1", "quantity": 3, "unit_price": 6000 }] },
    { "role": "outside_window", "order_id": "...", "lines": [...] },
    { "role": "other_buyer", "order_id": "...", "lines": [...] }
  ]
}
```

- `buyer_token` has both ACRP scopes for the fixture buyer. `read_only_token` has only `:read`.
- `recent` is delivered inside the window and belongs to the fixture buyer. `outside_window` belongs to the fixture buyer but was delivered too long ago. `other_buyer` belongs to someone else.

The `decide` body names one business action and its inputs:

```json
{ "action": "offer", "offer": { "outcome": "refund_partial", "amount": 100, "lines": [...], "expires_in": "1h" } }
{ "action": "request_info", "note": "..." }
{ "action": "reject", "note": "..." }
{ "action": "begin_fulfilment" }
{ "action": "settle" }
{ "action": "escalate", "note": "..." }
```

For `settle`, the sandbox fills in a `test_` reference of the right kind. With `auto_decide` off, the business never acts on its own, so a tester can drive every transition and check the rules in sections 5 to 8 whatever the business's real policy is.

## 15. Open questions

1. Root capability that requires `order`, or an extension of `order`? UCP's pruning rules cover extensions; how a root capability declares a dependency is not yet clear to us.
2. Should partial-line cases (one of three packs) be expressed by quantity on the line, as here, or by splitting lines?
3. Should the platform be able to see the business's internal reason for a rejection, or only a customer-facing note?
4. How should a guest buyer, with no linked identity, prove they own an order?
5. Should the sandbox contract move into UCP itself, so every capability can be tested the same way?
