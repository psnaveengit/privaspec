// Package benchmark contains the 10 Indian MSME use cases, the deterministic
// 0-100 quality scorer and the persistent results store.
// Copyright (c) 2026 Naveen P S. MIT License.
package benchmark

import (
	"encoding/json"
	"fmt"
)

// Check is one deterministic JSON assertion.
type Check struct {
	ID       string          `json:"id"`
	Paths    []string        `json:"paths,omitempty"`
	Type     string          `json:"type"` // string | oneof | contains | number | bool | array_len | contains_any | number_anywhere
	Expected json.RawMessage `json:"expected"`
	Weight   float64         `json:"weight"`
	Scope    string          `json:"scope,omitempty"` // restrict contains_any to this key's value
}

// Format holds structure checks for text answers.
type Format struct {
	RequiredSections []string `json:"required_sections,omitempty"`
	MinBullets       int      `json:"min_bullets,omitempty"`
	NumberedLines    int      `json:"numbered_lines,omitempty"`
	LinePrefixRegex  string   `json:"line_prefix_regex,omitempty"`
	StartsWithRegex  string   `json:"starts_with_regex,omitempty"`
	MustContain      []string `json:"must_contain,omitempty"`
	MinTableRows     int      `json:"min_table_rows,omitempty"`
}

// Rubric defines how an output is scored.
type Rubric struct {
	Type                string     `json:"type"` // json | text
	Checks              []Check    `json:"checks,omitempty"`
	ExtraAllowedNumbers []float64  `json:"extra_allowed_numbers,omitempty"`
	Anchors             [][]string `json:"anchors,omitempty"`
	Format              Format     `json:"format,omitempty"`
	MaxWords            int        `json:"max_words,omitempty"`
	MustNot             []string   `json:"must_not,omitempty"`
}

// UseCase is one benchmark task.
type UseCase struct {
	ID                  string `json:"id"`
	Title               string `json:"title"`
	Sector              string `json:"sector"`
	Category            string `json:"category"`
	ExpectedSpecBenefit string `json:"expected_spec_benefit"`
	OutputFormat        string `json:"output_format"`
	MaxTokens           int    `json:"max_tokens"`
	Description         string `json:"description"`
	SystemPrompt        string `json:"system_prompt"`
	UserPrompt          string `json:"user_prompt"`
	Rubric              Rubric `json:"rubric"`
}

type useCaseFile struct {
	SchemaVersion int       `json:"schema_version"`
	UseCases      []UseCase `json:"use_cases"`
}

// LoadUseCases parses the embedded data/use_cases.json.
func LoadUseCases(b []byte) ([]UseCase, error) {
	var f useCaseFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("use_cases.json: %w", err)
	}
	if len(f.UseCases) == 0 {
		return nil, fmt.Errorf("use_cases.json has no use cases")
	}
	return f.UseCases, nil
}
