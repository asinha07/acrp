# Roadmap

ACRP is a draft, maintained part-time. Dates are targets, not promises. The order of the stages matters more than the dates: each one is meant to be useful on its own.

Progress is tracked in [GitHub issues](https://github.com/asinha07/acrp/issues). Feedback on any stage is welcome.

## Done: 0.1 draft (December 2026)

- Resolution capability and substitution tolerance extension, with JSON Schemas
- Authorisation through UCP identity linking, RFC 9421 signed webhooks, sandbox contract
- Go state machine, tolerance checker, signing library and client
- Reference merchant with a perishable-grocery policy
- Conformance suite with 20 checks, which the reference merchant passes
- MCP server with nine buyer tools
- 21 end-to-end scenarios, CI on every push
- Specs, schemas and guides published at [acrp.dev](https://acrp.dev)
- Problem statement posted to UCP Discussions: [#1282](https://github.com/Universal-Commerce-Protocol/ucp/discussions/1282)

## 0.2: Align with UCP 2026-08-25 (target: January 2027)

UCP's 2026-08-25 order capability records post-purchase history as `adjustments` (refund, return, credit, price adjustment, dispute, cancellation) and reserves the `dev.ucp.shopping.order:manage` scope for cancellations and returns, but defines no operation that starts one. ACRP should fill that gap without duplicating what UCP now has.

- [ ] Depend on `dev.ucp.shopping.order` 2026-08-25 instead of 2026-04-08
- [ ] Every settlement adds an order `adjustments` entry, and the case and the adjustment reference each other
- [ ] Decide on scopes: use `dev.ucp.shopping.order:manage` for buyer actions, or keep ACRP's own scopes and explain why
- [ ] Add cancellation before dispatch as a case type, since UCP's scope names it
- [ ] Settle open question 1: a root capability, or an extension of `order`
- [ ] Take in feedback from [UCP discussion #1282](https://github.com/Universal-Commerce-Protocol/ucp/discussions/1282)

## 0.3: Test it against reality (target: February to March 2027)

- [ ] Replace the reference policy's placeholder numbers with real, generic perishable rules
- [ ] Replay a set of anonymised real complaints to check that the reason codes and states cover them
- [ ] Review the UCP Food checkout draft and line substitution tolerance up with it
- [ ] Guest buyers: a way to prove ownership of an order without identity linking
- [ ] Reference merchant: persistent storage, webhook retries with backoff, delivery per buyer
- [ ] Tag a release so `go install ...@v0.3.0` works, and publish `acrp-mcp` to the MCP registry

## 0.4: A second implementation (target: Q2 2027)

A standard is only proven when two independent implementations work together.

- [ ] A second implementation in another stack, such as Java Spring Boot or Node, written from the spec and schemas alone
- [ ] It passes the conformance suite, and the Go MCP server resolves a case against it
- [ ] Gaps found on the way go back into the spec
- [ ] An adapter pattern for businesses that keep their existing returns system

## 0.5: Upstream (target: mid 2027)

- [ ] Propose the resolution capability to UCP through its enhancement process, under whatever namespace the maintainers prefer
- [ ] Propose the sandbox contract as a general UCP testing convention
- [ ] Raise substitution limits on line items and a pointer to post-purchase resolution as ACP issues

## 1.0: Stable

- [ ] At least two independent implementations pass conformance
- [ ] Security review of authorisation, evidence handling and webhook signing
- [ ] Spec versioning and deprecation policy
- [ ] Stable Go module API

## Later, if there's demand

- [ ] A binding for UPI-based agent payments once NPCI publishes its agent protocol
- [ ] Disputes that reach card networks: evidence export in the format issuers expect
- [ ] Live substitution approval, where the business proposes a swap and waits briefly for the agent
