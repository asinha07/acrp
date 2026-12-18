package schemas

import (
	"os"
	"testing"
)

func TestExamplesValidate(t *testing.T) {
	v, err := New()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("../examples/weight-short-settled.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Resolution(doc); err != nil {
		t.Fatalf("example should validate: %v", err)
	}
	if err := v.Resolution([]byte(`{"id":"x"}`)); err == nil {
		t.Fatal("incomplete case should fail")
	}
	if err := v.SubstitutionReport([]byte(`{"lines":[{"line_id":"l1","status":"swapped","quantity":1}]}`)); err == nil {
		t.Fatal("unknown status should fail")
	}
	if err := v.SubstitutionReport([]byte(`{"lines":[{"line_id":"l1","status":"substituted","quantity":1,"sku":"a"}]}`)); err != nil {
		t.Fatalf("valid report: %v", err)
	}
}
