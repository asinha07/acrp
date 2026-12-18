# Changelog

## 0.1.1 (2026-12-18)

### Fixed

- A case could list the same order line more than once and so claim more units than were ordered; it is now refused with `invalid_input`.
- Evidence is now validated (type, absolute URI, SHA-256, capture time, measurement unit) instead of being stored as sent.
- The sandbox clock returns to its start on reset, so runs are repeatable.

### Added

- `escalate` as a sandbox `decide` action, since the spec lets the business escalate.
- `refmerchant -signing-key` keeps the webhook signing key across restarts.
- Conformance checks `invalid-input` and `business-escalate` (22 in all), and scenario 22.
- `acrp-mcp` container image at `ghcr.io/asinha07/acrp-mcp`, built on each version tag.
- `server.json` listing `acrp-mcp` in the official MCP registry as `dev.acrp/acrp-mcp`.

## 0.1.0 (draft, unreleased)

### Specs

- Resolution capability `dev.acrp.shopping.resolution`: states, transitions, deadlines, amount and settlement rules, evidence with measurements, REST and MCP bindings, error codes.
- Authorisation through UCP identity linking, with `:read` and `:manage` scopes and ownership rules.
- Webhook events signed with RFC 9421 and ES256, as UCP requires.
- Sandbox contract so any implementation can be tested the same way.
- Substitution tolerance extension `dev.acrp.shopping.substitution`, with normative breach codes.
- JSON Schemas for both, embedded in Go under `spec/schemas`.

### Code

- `pkg/statemachine`, `pkg/tolerance`, `pkg/httpsig`, `pkg/client`.
- Reference merchant with auth, signed webhooks, sandbox and a perishable-grocery policy.
- Conformance suite with 22 checks, which the reference merchant passes.
- MCP server with nine buyer tools.
- 22 YAML scenarios and a runner.
