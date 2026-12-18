// Command scenarios runs ACRP scenario files against a sandbox merchant,
// resetting its state before each one.
//
//	scenarios -base http://localhost:8080 examples/scenarios/*.yaml
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/asinha07/acrp/pkg/scenario"
)

func main() {
	base := flag.String("base", "http://localhost:8080", "merchant base URL")
	token := flag.String("token", "test_buyer_alice", "buyer bearer token")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: scenarios -base URL FILE...")
		os.Exit(2)
	}
	r := &scenario.Runner{Base: *base, Token: *token, Reset: true}
	failed := 0
	for _, f := range flag.Args() {
		s, err := scenario.Load(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		res := r.Run(s)
		if res.Passed() {
			fmt.Printf("PASS  %s\n", s.Name)
			continue
		}
		failed++
		fmt.Printf("FAIL  %s\n", s.Name)
		for _, msg := range res.Failures {
			fmt.Printf("      %s\n", msg)
		}
	}
	fmt.Printf("\n%d of %d scenarios passed\n", flag.NArg()-failed, flag.NArg())
	if failed > 0 {
		os.Exit(1)
	}
}
