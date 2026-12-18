# Changelog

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
- Conformance suite with 20 checks, which the reference merchant passes.
- MCP server with nine buyer tools.
- 21 YAML scenarios and a runner.
