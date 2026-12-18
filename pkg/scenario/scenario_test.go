package scenario

import (
	"fmt"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/asinha07/acrp/pkg/refmerchant"
)

// TestScenarios runs every file in examples/scenarios against a fresh
// reference merchant on a fake clock. Set ACRP_DUMP_DIR to write every
// returned case to disk for schema validation.
func TestScenarios(t *testing.T) {
	files, err := filepath.Glob("../../examples/scenarios/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no scenarios found: %v", err)
	}
	dump := os.Getenv("ACRP_DUMP_DIR")
	for _, f := range files {
		s, err := Load(f)
		if err != nil {
			t.Fatal(err)
		}
		t.Run(filepath.Base(f), func(t *testing.T) {
			m, err := refmerchant.New(refmerchant.Options{
				Sandbox: true,
				Clock:   refmerchant.NewFakeClock(time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)),
				Logger:  log.New(io.Discard, "", 0),
			})
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(m)
			defer srv.Close()
			res := (&Runner{Base: srv.URL, Token: refmerchant.TokenAlice, Client: srv.Client()}).Run(s)
			for _, f := range res.Failures {
				t.Error(f)
			}
			if dump != "" {
				for i, c := range res.Cases {
					name := fmt.Sprintf("%s-%02d.json", filepath.Base(f), i)
					if err := os.WriteFile(filepath.Join(dump, name), c, 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}
