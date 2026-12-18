# The ACRP MCP server

`acrp-mcp` gives any MCP client, such as Claude Desktop, Claude Code or another agent, nine tools for resolving problems with a delivered order. It talks to one merchant on behalf of one buyer, over stdio.

## Install

`acrp-mcp` is listed in the [official MCP registry](https://registry.modelcontextprotocol.io) as `dev.acrp/acrp-mcp`, so clients that read the registry can install it by name.

With Docker:

```
docker pull ghcr.io/asinha07/acrp-mcp:latest
```

With Go:

```
go install github.com/asinha07/acrp/cmd/acrp-mcp@latest
```

Or build from this repo with `make build` and use `bin/acrp-mcp`.

## Configure

| Setting | Flag | Environment variable |
| --- | --- | --- |
| Merchant base URL | `-merchant` | `ACRP_MERCHANT_URL` |
| Buyer bearer token | `-token` | `ACRP_TOKEN` |

For Claude Desktop, add this to `claude_desktop_config.json`, using the reference merchant's sandbox:

```json
{
  "mcpServers": {
    "acrp": {
      "command": "/path/to/acrp-mcp",
      "env": {
        "ACRP_MERCHANT_URL": "http://localhost:8080",
        "ACRP_TOKEN": "test_buyer_alice"
      }
    }
  }
}
```

Start the merchant first with `refmerchant -sandbox -addr :8080`.

To run the container instead, use `"command": "docker"` with `"args": ["run", "-i", "--rm", "-e", "ACRP_MERCHANT_URL", "-e", "ACRP_TOKEN", "ghcr.io/asinha07/acrp-mcp:latest"]` and the same `env`. Inside a container `localhost` is the container itself, so for a sandbox on your own machine use `http://host.docker.internal:8080`.

## Tools

| Tool | Does | Changes anything |
| --- | --- | --- |
| `acrp_merchant_info` | Reads the merchant's reasons, outcomes, window and deadlines | No |
| `acrp_check_order` | Reads an order and checks its substitutions against the user's limits | No |
| `resolution_open` | Opens a case | Yes |
| `resolution_get` | Reads a case | No |
| `resolution_add_evidence` | Sends evidence | Yes |
| `resolution_accept` | Accepts the current offer | Yes, ends the negotiation |
| `resolution_counter` | Proposes another outcome | Yes |
| `resolution_withdraw` | Drops the case | Yes, can't be undone |
| `resolution_escalate` | Hands the case to a person | Yes, can't be undone |

The tool annotations mark which ones are read-only and which are destructive. The server's instructions and the tool descriptions tell the model to get the user's explicit agreement before accepting, countering, withdrawing or escalating. A client that asks for approval on destructive tools will prompt for those.

Every result carries a short summary in plain words and the full case as structured content. Merchant refusals come back as tool errors with a hint the model can act on, such as "No counters left. The user can accept the current offer, withdraw, or escalate to a person."

## A demo conversation

With the sandbox running, ask Claude:

> My grocery order ord_subst came with different prawns than I ordered. Can you sort it out?

Claude should call `acrp_check_order`, find that line l2 was swapped for an unapproved brand, ask whether to open a case, open it, relay the full refund offer of INR 350.00, and accept only once you say yes.

## Protocol support

The server speaks MCP revisions 2025-11-25, 2025-06-18, 2025-03-26 and 2024-11-05, answering with the client's revision when it knows it. It implements `initialize`, `ping`, `tools/list` and `tools/call`.
