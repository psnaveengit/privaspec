// Copyright (c) 2026 Naveen P S. Licensed under the MIT License (see LICENSE).
package benchmark

import (
	"encoding/json"
	"os"
	"testing"
)

func TestStripModelMeta(t *testing.T) {
	cases := []struct{ in, want, prov, model string }{
		{"{\"a\":1}\n\n---\n[MODEL_META: provider=OpenAI | model=GPT-4o]", "{\"a\":1}", "OpenAI", "GPT-4o"},
		{"answer\n---\n`[MODEL_META: provider=Anthropic | model=Claude Sonnet 4]`", "answer", "Anthropic", "Claude Sonnet 4"},
		{"answer\n**[model_meta: provider = Google | model = Gemini 2.5 Pro]**\n", "answer", "Google", "Gemini 2.5 Pro"},
		{"answer\n```\n[MODEL_META: provider=xAI | model=Grok 4]\n```", "answer", "xAI", "Grok 4"},
		{"plain answer", "plain answer", "", ""},
	}
	for _, c := range cases {
		got, m := StripModelMeta(c.in)
		if got != c.want || m.Provider != c.prov || m.Model != c.model {
			t.Errorf("StripModelMeta(%q) = %q, %+v; want %q, %s/%s", c.in, got, m, c.want, c.prov, c.model)
		}
	}
}

// A pasted JSON answer followed by the MODEL_META line must score exactly like
// the clean reference answer.
func TestModelMetaDoesNotAffectJSONScore(t *testing.T) {
	ucs, ref := loadAll(t)
	_ = json.RawMessage(nil)
	_ = os.ReadFile
	checked := 0
	for _, uc := range ucs {
		if uc.Rubric.Type != "json" {
			continue
		}
		s := ref[uc.ID]
		clean := Score(uc, s).Total
		withMeta := Score(uc, s+"\n\n---\n[MODEL_META: provider=OpenAI | model=GPT-4o]").Total
		if withMeta != clean {
			t.Errorf("%s: score with MODEL_META = %.1f, clean = %.1f", uc.ID, withMeta, clean)
		}
		if clean < 100 {
			t.Errorf("%s: reference scored %.1f, want 100", uc.ID, clean)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no JSON use cases checked")
	}
}
