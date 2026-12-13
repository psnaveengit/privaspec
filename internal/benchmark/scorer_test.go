package benchmark

import (
	"encoding/json"
	"os"
	"testing"
)

func loadAll(t *testing.T) ([]UseCase, map[string]string) {
	b, err := os.ReadFile("../../data/use_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	ucs, err := LoadUseCases(b)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := os.ReadFile("testdata/reference_outputs.json")
	if err != nil {
		t.Fatal(err)
	}
	ref := map[string]string{}
	if err := json.Unmarshal(rb, &ref); err != nil {
		t.Fatal(err)
	}
	return ucs, ref
}

// Reference (ideal) answers must score >= 95; junk must score low.
func TestReferenceAnswersScoreHigh(t *testing.T) {
	ucs, ref := loadAll(t)
	if len(ucs) != 10 {
		t.Fatalf("expected 10 use cases, got %d", len(ucs))
	}
	for _, uc := range ucs {
		out, ok := ref[uc.ID]
		if !ok {
			t.Fatalf("no reference output for %s", uc.ID)
		}
		s := Score(uc, out)
		if s.Total < 95 {
			b, _ := json.MarshalIndent(s, "", " ")
			t.Errorf("%s: reference scored %.1f\n%s", uc.ID, s.Total, b)
		}
		bad := Score(uc, "Sure! As an AI I cannot help with that.")
		if bad.Total > 25 {
			t.Errorf("%s: refusal scored too high: %.1f", uc.ID, bad.Total)
		}
		if Score(uc, "").Total != 0 {
			t.Errorf("%s: empty output must score 0", uc.ID)
		}
	}
}

func TestFencedJSONPenalty(t *testing.T) {
	ucs, ref := loadAll(t)
	for _, uc := range ucs {
		if uc.Rubric.Type != "json" {
			continue
		}
		fenced := "Here is the JSON:\n\x60\x60\x60json\n" + ref[uc.ID] + "\n\x60\x60\x60"
		s := Score(uc, fenced)
		if s.Total < 90 || s.Total > 96 {
			t.Errorf("%s: fenced JSON scored %.1f (expected ~95)", uc.ID, s.Total)
		}
	}
}

func TestDigitBoundaryAnchor(t *testing.T) {
	if containsAnchor(normText("gross Rs 1,80,000"), "18000") {
		t.Error("18000 must not match 180000")
	}
	if !containsAnchor(normText("TDS Rs 18,000."), "18000") {
		t.Error("18000 should match Rs 18,000")
	}
}

func TestHallucinatedNumbersPenalised(t *testing.T) {
	ucs, _ := loadAll(t)
	for _, uc := range ucs {
		if uc.ID != "gst_invoice_json" {
			continue
		}
		s := Score(uc, `{"invoice_number":"SGE/2026-27/1184","grand_total":999999,"cgst_amount":12345}`)
		for _, c := range s.Components {
			if c.Name == "Numeric accuracy (no hallucinated numbers)" && c.Points >= 20 {
				t.Errorf("hallucinated numbers not penalised: %+v", c)
			}
		}
	}
}
