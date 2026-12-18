// Command acrp-conform checks a business's ACRP sandbox against the rules in
// the spec that every implementation must share.
//
//	acrp-conform -base https://sandbox.merchant.example
//	acrp-conform -base http://localhost:8080 -webhook-listen :9099 -webhook-url http://localhost:9099/acrp
//
// It exits 1 if any check fails.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/asinha07/acrp/pkg/conform"
)

func main() {
	base := flag.String("base", "http://localhost:8080", "sandbox base URL")
	listen := flag.String("webhook-listen", "", "address to receive webhooks on, such as :9099")
	hookURL := flag.String("webhook-url", "", "public URL that reaches -webhook-listen")
	only := flag.String("only", "", "comma-separated check ids to run")
	asJSON := flag.Bool("json", false, "print results as JSON")
	list := flag.Bool("list", false, "list the checks and exit")
	flag.Parse()

	if *list {
		for _, c := range conform.Checks() {
			fmt.Printf("%-24s %s (spec %s)\n", c.ID, c.Title, c.Spec)
		}
		return
	}
	opt := conform.Options{Base: *base, WebhookListen: *listen, WebhookURL: *hookURL}
	if *only != "" {
		opt.Only = strings.Split(*only, ",")
	}
	res, err := conform.Run(context.Background(), opt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "acrp-conform:", err)
		os.Exit(2)
	}
	failed := 0
	for _, r := range res {
		if r.Status == conform.Fail {
			failed++
		}
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		var pass, skip int
		for _, r := range res {
			fmt.Printf("%-4s  %-24s %s\n", r.Status, r.ID, r.Title)
			if r.Detail != "" {
				fmt.Printf("      %s\n", r.Detail)
			}
			switch r.Status {
			case conform.Pass:
				pass++
			case conform.Skip:
				skip++
			}
		}
		fmt.Printf("\n%d passed, %d failed, %d skipped\n", pass, failed, skip)
	}
	if failed > 0 {
		os.Exit(1)
	}
}
