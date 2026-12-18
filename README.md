# ACRP: Agentic Commerce Resolution Protocol

Open protocol extensions for what happens after an AI agent buys something.

Agentic commerce specs like [UCP](https://ucp.dev) and [ACP](https://agenticcommerce.dev) cover discovery, cart and checkout. After the order, a buyer's agent can watch lifecycle events, but it has no standard way to say "two of three packs arrived" or "this was 14% under weight", get an offer back and settle it. It also can't say up front which substitutions the user will accept. ACRP adds both:

- **Resolution** ([`spec/resolution.md`](spec/resolution.md)), capability `dev.acrp.shopping.resolution`. A two-way case between a buyer agent and a business, covering refunds, replacements, store credit and escalation to a person. Every step has a deadline. Authorisation goes through UCP identity linking, and webhooks are signed per RFC 9421. A sandbox contract lets anyone test an implementation.
- **Substitution tolerance** ([`spec/substitution.md`](spec/substitution.md)), extension `dev.acrp.shopping.substitution`. Limits the user approves at checkout: alternate SKUs, price delta, weight band, quantity floor, brand lock. The business reports what it actually sent, and anything outside the limits becomes a resolution case.

ACRP never moves money. A settlement points at the refund in the business's payment provider or at the replacement shipment.

## Status

Draft 0.1, namespace `dev.acrp`. The specs and schemas are published at [acrp.dev](https://acrp.dev). Not yet proposed upstream. Everything below runs and is tested.

## What's here

| Path | What it is |
| --- | --- |
| `spec/` | The two specs, JSON Schemas, an example profile and an example case |
| `pkg/statemachine` | Every transition, deadline and amount rule in the resolution spec |
| `pkg/tolerance` | Checks a substitution report against the user's limits |
| `pkg/httpsig` | RFC 9421 signing and verification with ES256 JWKs, for webhooks |
| `pkg/client` | Go client for the REST binding |
| `pkg/refmerchant`, `cmd/refmerchant` | Reference business: REST API, auth, signed webhooks, sandbox, a perishable-grocery decision policy |
| `pkg/conform`, `cmd/acrp-conform` | Conformance suite: 22 checks any implementation must pass |
| `pkg/buyermcp`, `cmd/acrp-mcp` | MCP server that gives Claude or any MCP client nine tools to resolve orders |
| `pkg/scenario`, `cmd/scenarios`, `examples/scenarios` | 22 end-to-end scenarios in YAML |
| `docs/` | How to adopt it, ACP mapping, conformance, MCP set-up, reference policy |

## Try it in two minutes

Start the reference merchant as a sandbox:

```
go run ./cmd/refmerchant -sandbox -addr :8080
```

Run the conformance suite against it, including signed webhooks:

```
go run ./cmd/acrp-conform -base http://localhost:8080 -webhook-listen :9099 -webhook-url http://localhost:9099/acrp
```

Run the scenarios:

```
go run ./cmd/scenarios -base http://localhost:8080 examples/scenarios/*.yaml
```

Open a case by hand. A 500 g pack that weighs 430 g gets a 14% refund offer straight back:

```
curl -s localhost:8080/resolutions -H 'Authorization: Bearer test_buyer_alice' -d '{
  "order_id": "ord_weight", "reason_code": "weight_short",
  "lines": [{"line_id": "l1", "quantity": 1}],
  "evidence": [{"type": "weight_reading", "uri": "https://example.com/s.jpg",
    "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
    "captured_at": "2026-12-18T08:50:00Z", "measurement": {"value": 430, "unit": "g"}}]
}'
```

Or point Claude at it through MCP. See [`docs/mcp.md`](docs/mcp.md).

## Using it

- **Businesses:** see [`docs/adopting.md`](docs/adopting.md). Declare the capability, serve the endpoints, plug in your decision policy, pass `acrp-conform`.
- **Agent builders:** run `acrp-mcp` (in the MCP registry as `dev.acrp/acrp-mcp`, or `docker pull ghcr.io/asinha07/acrp-mcp`), or call the REST binding with `pkg/client`.
- **ACP merchants:** see [`docs/acp-mapping.md`](docs/acp-mapping.md).

## Development

```
make test      # vet and run every test
make conform   # start a sandbox and run the conformance suite against it
```

Go 1.22 or later.

## Roadmap

See [ROADMAP.md](ROADMAP.md). Next up: aligning with UCP's 2026-08-25 order capability, which now records refunds and returns as order adjustments.

## License

Code and specifications: Apache 2.0, see [LICENSE](LICENSE) and [NOTICE](NOTICE). The ACRP name and logo are covered by the [trademark policy](TRADEMARKS.md).
