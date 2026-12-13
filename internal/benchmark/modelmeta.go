// Copyright (c) 2026 Naveen P S. Licensed under the MIT License (see LICENSE).
package benchmark

import (
	"regexp"
	"strings"
)

// ModelMeta is the model self-identification line requested at the end of the
// Cloud Compare copy prompt: [MODEL_META: provider=<...> | model=<...>].
type ModelMeta struct {
	Found    bool   `json:"found"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

var (
	// Tolerant of case, spacing, markdown backticks/bold and code fences.
	metaLineRe  = regexp.MustCompile("(?i)MODEL[_ ]?META\\s*:")
	metaProvRe  = regexp.MustCompile("(?i)provider\\s*[=:]\\s*([^|\\]\\n*\\x60]+)")
	metaModelRe = regexp.MustCompile("(?i)\\bmodel\\s*[=:]\\s*([^|\\]\\n*\\x60]+)")
	fenceOnlyRe = regexp.MustCompile("^\\s*\\x60{3}[a-zA-Z]*\\s*$")
	sepLineRe   = regexp.MustCompile("^\\s*(\\x60{3}[a-zA-Z]*|-{3,}|\\*{3,}|_{3,})\\s*$")
)

// StripModelMeta removes a trailing [MODEL_META: ...] line (and a separator or
// code fence directly above it) so it never affects rubric scoring. It returns
// the cleaned text and the parsed metadata.
func StripModelMeta(s string) (string, ModelMeta) {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	idx := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) == "" || fenceOnlyRe.MatchString(lines[i]) {
			continue
		}
		if metaLineRe.MatchString(lines[i]) {
			idx = i
		}
		break
	}
	if idx < 0 {
		return s, ModelMeta{}
	}
	meta := ModelMeta{Found: true}
	if m := metaProvRe.FindStringSubmatch(lines[idx]); m != nil {
		meta.Provider = strings.Trim(strings.TrimSpace(m[1]), "\"' ")
	}
	if m := metaModelRe.FindStringSubmatch(lines[idx]); m != nil {
		meta.Model = strings.Trim(strings.TrimSpace(m[1]), "\"' ")
	}
	rest := lines[:idx]
	for len(rest) > 0 {
		last := rest[len(rest)-1]
		if strings.TrimSpace(last) == "" || sepLineRe.MatchString(last) {
			rest = rest[:len(rest)-1]
			continue
		}
		break
	}
	return strings.TrimSpace(strings.Join(rest, "\n")), meta
}
