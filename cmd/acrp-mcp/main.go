// Command acrp-mcp is an MCP server, over stdio, that lets a buyer's agent
// resolve problems with delivered orders through a merchant's ACRP endpoints.
//
// Configure it with flags or environment variables:
//
//	ACRP_MERCHANT_URL  the merchant's base URL
//	ACRP_TOKEN         the buyer's bearer token from identity linking
//
// Example Claude Desktop entry:
//
//	"acrp": {
//	  "command": "acrp-mcp",
//	  "env": { "ACRP_MERCHANT_URL": "http://localhost:8080", "ACRP_TOKEN": "test_buyer_alice" }
//	}
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/asinha07/acrp/pkg/buyermcp"
	"github.com/asinha07/acrp/pkg/client"
)

func main() {
	base := flag.String("merchant", os.Getenv("ACRP_MERCHANT_URL"), "merchant base URL (or ACRP_MERCHANT_URL)")
	token := flag.String("token", os.Getenv("ACRP_TOKEN"), "buyer bearer token (or ACRP_TOKEN)")
	version := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *version {
		fmt.Println("acrp-mcp", buyermcp.Version)
		return
	}
	if *base == "" {
		fmt.Fprintln(os.Stderr, "acrp-mcp: set -merchant or ACRP_MERCHANT_URL")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	srv := buyermcp.New(client.New(*base, *token))
	if err := srv.Serve(ctx, os.Stdin, os.Stdout); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "acrp-mcp:", err)
		os.Exit(1)
	}
}
