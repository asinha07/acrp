# Proposal: a capability for post-purchase resolution (returns, refunds, replacements)

**Category:** Ideas / Capabilities

Hi all,

I've been reading UCP with an eye on what happens after an agent places an order.

Checkout, cart and catalog are well covered. After the order, the 2026-08-25 order capability gives the platform a read endpoint, webhook events, and an `adjustments` history that can record refunds, returns, credits and cancellations. It also reserves the `dev.ucp.shopping.order:manage` scope for cancellations and returns. As far as I can tell, though, there's no operation a platform can call to start one, so the flow still runs one way: merchant to platform.

So when a buyer's agent needs to raise a problem ("two of the three packs arrived", "this was 15% under the stated weight", "the slot was missed by four hours"), there is no standard way for it to:

- open a case against specific order lines with a reason and evidence
- receive an offer from the business (full or partial refund, replacement, store credit)
- accept, counter or withdraw within a deadline
- get a settlement record that points at the PSP refund or the replacement shipment

Today each platform would have to integrate this per business, which is exactly the fragmentation UCP is meant to remove. Disputes also get harder to defend when the evidence of what the user agreed to sits in one system and the resolution sits in another.

**What I'd like to propose**

A root capability, provisionally `dev.acrp.shopping.resolution` (working name ACRP, the Agentic Commerce Resolution Protocol), that requires `dev.ucp.shopping.order`. It would cover:

1. A small state machine: `requested → offered → accepted → fulfilling → settled`, with `info_needed` and `countered` loops and terminal `rejected`, `withdrawn`, `expired`, `escalated_to_human`
2. Reason codes the business declares in its profile (`missing_item`, `weight_short`, `damaged`, `late_delivery` and so on)
3. Evidence objects with a hash, plus an optional reference to the AP2 mandate or other intent record behind the purchase
4. Deadlines per state: a missed business deadline escalates to a human, and a missed buyer deadline expires the case
5. No money movement in the protocol itself; settlement only references the PSP refund or shipment
6. Every settlement adds an `adjustments` entry to the order, so the order stays the record of what happened

There's a companion extension on cart, checkout and order for substitution tolerance: the user approves alternates, a price delta or a weight band up front, so grocery and perishable orders can be filled without a second approval round (https://acrp.dev/2026-12-18/specification/substitution/). I'll raise that separately if this one gets traction.

**Questions for the maintainers**

- Is post-purchase resolution already on the roadmap, or being worked on somewhere I've missed?
- Would you rather see this as a root capability, an extension of `order`, or as the operations behind `dev.ucp.shopping.order:manage`?
- Is there a preferred process for community capabilities: publish under our own namespace first, then propose upstream?

I've written this up as a draft, so there's something concrete to react to: the spec is at https://acrp.dev/2026-12-18/specification/resolution/ and the code is at https://github.com/asinha07/acrp (Apache 2.0). It includes JSON Schemas, a Go state machine, a reference merchant, a 20-check conformance suite run through a sandbox contract, and an MCP server for buyer agents. The current draft was written against the 2026-04-08 order capability, so lining it up with `adjustments` and the `manage` scope is my next step. I'm happy to reshape any of it, including the namespace, to whatever fits UCP best.

Thanks,
Aman
