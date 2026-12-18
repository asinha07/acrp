# Proposal: a capability for post-purchase resolution (returns, refunds, replacements)

**Category:** Ideas / Capabilities

Hi all,

I run checkout, payments and CX engineering at a D2C food company in India, and I've been reading UCP with an eye on what happens after an agent places an order.

Checkout, cart and catalog are well covered. After the order, as far as I can tell from the 2026-04-08 spec, `dev.ucp.shopping.order` gives the platform webhook events for lifecycle changes such as shipped, delivered and returned. The flow only runs one way: merchant to platform.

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
4. Deadlines per state, with a missed deadline escalating to a human
5. No money movement in the protocol itself; settlement only references the PSP refund or shipment

There's a companion idea for an extension on cart and checkout: substitution tolerance, meaning the user approves alternates, a price delta or a weight band up front, so grocery and perishable orders can be filled without a second approval round. I'll raise that separately if this one gets traction.

**Questions for the maintainers**

- Is post-purchase resolution already on the roadmap, or being worked on somewhere I've missed?
- Would you rather see this as a root capability or as an extension of `order`?
- Is there a preferred process for community capabilities: publish under our own namespace first, then propose upstream?

I'm planning to write a draft spec with JSON Schemas and an Apache 2.0 Go reference implementation, and I'm happy to shape it to whatever fits UCP best.

Thanks,
Aman
