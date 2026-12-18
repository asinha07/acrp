# Using ACRP with ACP

ACRP is written as a UCP capability and extension, but nothing in it depends on UCP's checkout. A merchant on the [Agentic Commerce Protocol](https://agenticcommerce.dev) can serve ACRP alongside its ACP endpoints. This page maps the pieces. ACP's own documents are the authority on ACP field names, so check them before relying on anything below.

## What maps to what

| ACRP | ACP | Notes |
| --- | --- | --- |
| Case `order_id` | The order created when an ACP checkout session completes | Use the merchant's own order id, the one ACP's order webhooks carry. |
| Resolution endpoints | No equivalent | Serve `/resolutions` next to the ACP checkout endpoints. ACP covers checkout and order updates, not post-purchase disputes. |
| Settlement `psp_reference` | The refund in the merchant's payment provider | ACP leaves the payment provider as the merchant's own. When a refund settles, the merchant also sends its usual ACP order update for the refund. |
| Webhooks | ACP order webhooks | Separate streams. ACRP events carry the full case; ACP events carry the order. A platform links them by order id. |
| Substitution tolerance | Extra fields on ACP checkout line items | ACP doesn't define substitution limits yet. Until it does, carry `substitution_tolerance` per line and `substitution_policy` on the session as merchant-namespaced fields, and expose the report on the order. |
| Identity and scopes | However the ACP integration authenticates the agent platform | ACRP needs to know which buyer is acting. Use the platform's existing buyer link and grant it the two ACRP scopes. |
| `mandate_ref` | The record of what the buyer approved at checkout | Point it at whatever the integration keeps as proof of purchase consent. |

## Discovery

ACP has no `/.well-known/ucp`. An ACP merchant can still publish one that lists only the ACRP capability, its config and its signing keys, so agents discover ACRP the same way whichever checkout protocol the merchant uses. The reference merchant's profile is a working example.

## What to propose to ACP

Two small additions would make this cleaner, and are worth raising as issues on the ACP repo:

1. A standard place on line items for substitution limits.
2. A pointer from ACP's order object to the post-purchase resolution endpoint, so agents don't need a second discovery step.
