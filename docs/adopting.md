# Adopting ACRP

ACRP has two sides. A business serves the endpoints and decides cases. A buyer's agent opens cases and acts on offers for the user. This guide covers both.

## For a business

### 1. Decide your rules

Write down, in plain terms, what you'll do for each kind of problem: which reasons you accept, what evidence you need, what you offer, how far you'll move on a counter, and how fast you answer. [`refmerchant-policy.md`](refmerchant-policy.md) is a worked example for perishable groceries. These rules stay yours. ACRP only standardises how they're asked for and answered.

### 2. Declare the capability

Add `dev.acrp.shopping.resolution` to `/.well-known/ucp`, with a `config` block giving your reason codes, outcomes, window and deadlines ([spec section 3](../spec/resolution.md#3-declaring-support)). Add the two ACRP scopes to your identity linking config ([section 12](../spec/resolution.md#12-authentication-and-authorisation)). If you substitute items, declare `dev.acrp.shopping.substitution` too.

### 3. Serve the endpoints

Pick whichever route fits your stack:

| Route | When it fits | Effort |
| --- | --- | --- |
| Import `pkg/statemachine` | Your returns service is in Go | Days. The library enforces every rule, so you write the HTTP layer and your policy. `pkg/refmerchant` shows both. |
| Build from the spec | Any other language | One to two weeks. Generate types from the JSON Schemas in `spec/schemas`, then implement sections 4 to 8. |
| Adapter in front of your systems | You don't want to touch your order or CX systems | One to two weeks. A small service that speaks ACRP outside and calls your existing refund, replacement and ticketing APIs inside. |

Whichever you pick:

- Store the full case, including history, and return it from every endpoint.
- Apply deadlines whenever a case is read, and on a schedule, so a case never sits past its deadline.
- Send a signed webhook on every state change ([section 13](../spec/resolution.md#13-webhooks)).
- Hand anything your rules can't decide to a person with `escalated_to_human`. Don't leave a case stuck.

### 4. Run a sandbox and pass conformance

Expose a sandbox that follows [section 14](../spec/resolution.md#14-sandbox), then run:

```
acrp-conform -base https://sandbox.yourstore.example \
  -webhook-listen :9099 -webhook-url https://your-tunnel.example/acrp
```

All 22 checks must pass. See [`conformance.md`](conformance.md) for what each one tests.

### 5. Go live

Point your production profile at the real endpoints, drop the sandbox endpoints, and set `environment` to `production`.

## For a buyer's agent

### With MCP

Run `acrp-mcp` with the merchant's URL and the buyer's token. Your agent gets nine tools. See [`mcp.md`](mcp.md).

### With the REST binding

Use `pkg/client`, or any HTTP client:

1. Read the merchant's `/.well-known/ucp` and check that `dev.acrp.shopping.resolution` is there.
2. Link the buyer's account through UCP identity linking with the ACRP scopes.
3. Open a case with the order, the lines, a reason code and any evidence.
4. Follow the case through webhooks, or by reading it, and act on offers only with the user's say-so.
5. Verify every webhook signature against the merchant's published keys before trusting it (`pkg/httpsig` does this).

### Rules an agent should keep

- Never accept, counter, withdraw or escalate without the user's go-ahead for that exact step.
- Show amounts in normal currency. The protocol uses minor units.
- Send real evidence only. A weight reading should carry a measurement, and every file should carry its SHA-256.
- When the merchant rejects a case, tell the user why and offer to escalate. Don't reopen the same case to try again.
