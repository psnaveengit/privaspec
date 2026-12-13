package benchmark

// Deterministic 0-100 quality scorer (no LLM-as-judge, fully reproducible).
//
// JSON tasks:  valid JSON (25) + required key/value checks (55) + numeric
//              accuracy / no hallucinated numbers (20).
// Text tasks:  factual anchors present (60) + format/structure (20) +
//              conciseness, no refusal, no preamble (20).
// Both:        -10 per forbidden ("must_not") hallucination phrase, floor 0.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Component is one part of the score.
type Component struct {
	Name   string  `json:"name"`
	Points float64 `json:"points"`
	Max    float64 `json:"max"`
	Detail string  `json:"detail"`
}

// CheckResult is one rubric item outcome.
type CheckResult struct {
	ID     string  `json:"id"`
	Credit float64 `json:"credit"` // 0, 0.5 or 1
	Detail string  `json:"detail"`
}

// ScoreResult is the full breakdown shown in the GUI.
type ScoreResult struct {
	Total      float64       `json:"total"`
	Type       string        `json:"type"`
	JSONValid  bool          `json:"json_valid"`
	Components []Component   `json:"components"`
	Checks     []CheckResult `json:"checks"`
	Notes      []string      `json:"notes,omitempty"`
}

var thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

// CleanOutput removes reasoning blocks (<think>...</think>) before scoring.
func CleanOutput(s string) string {
	s = thinkRe.ReplaceAllString(s, "")
	if i := strings.Index(s, "<think>"); i >= 0 { // unterminated thinking: drop it
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "</think>", "")
	return strings.TrimSpace(s)
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// Score grades an output against a use case's rubric.
func Score(uc UseCase, output string) ScoreResult {
	output, _ = StripModelMeta(output)
	out := CleanOutput(output)
	var r ScoreResult
	r.Type = uc.Rubric.Type
	if strings.TrimSpace(out) == "" {
		r.Notes = append(r.Notes, "empty output")
		r.Components = []Component{{Name: "Empty output", Points: 0, Max: 100}}
		return r
	}
	if uc.Rubric.Type == "json" {
		scoreJSON(uc, out, &r)
	} else {
		scoreText(uc, out, &r)
	}
	// hallucination / forbidden phrases
	if len(uc.Rubric.MustNot) > 0 {
		low := normText(out)
		pen := 0.0
		hits := []string{}
		for _, m := range uc.Rubric.MustNot {
			if containsAnchor(low, normText(m)) {
				pen += 10
				hits = append(hits, m)
			}
		}
		r.Components = append(r.Components, Component{Name: "Forbidden / hallucinated content", Points: -pen, Max: 0, Detail: detailList("found", hits)})
	}
	t := 0.0
	for _, c := range r.Components {
		t += c.Points
	}
	if t < 0 {
		t = 0
	}
	if t > 100 {
		t = 100
	}
	r.Total = round1(t)
	return r
}

func detailList(prefix string, items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return prefix + ": " + strings.Join(items, ", ")
}

// ---------------------------------------------------------------- JSON tasks

var fenceRe = regexp.MustCompile("(?s)^\\s*\x60{3}[a-zA-Z]*\\s*(.*?)\\s*\x60{3}\\s*$")

// ExtractJSON finds the first JSON object/array in the text. wrapped reports
// whether prose or code fences surrounded it.
func ExtractJSON(s string) (any, bool, bool) {
	t := strings.TrimSpace(s)
	wrapped := false
	if m := fenceRe.FindStringSubmatch(t); m != nil {
		t = m[1]
		wrapped = true
	}
	start := strings.IndexAny(t, "{[")
	if start < 0 {
		return nil, false, wrapped
	}
	if strings.TrimSpace(t[:start]) != "" {
		wrapped = true
	}
	dec := json.NewDecoder(strings.NewReader(t[start:]))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err == nil {
		rest := strings.TrimSpace(t[start+int(dec.InputOffset()):])
		rest = strings.TrimSpace(strings.Trim(rest, "\x60"))
		if rest != "" {
			wrapped = true
		}
		return v, true, wrapped
	}
	// fallback: first '{' .. last '}'
	end := strings.LastIndexAny(t, "}]")
	if end > start {
		d2 := json.NewDecoder(strings.NewReader(t[start : end+1]))
		d2.UseNumber()
		if err := d2.Decode(&v); err == nil {
			return v, true, true
		}
	}
	return nil, false, wrapped
}

func normKey(k string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(k) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func getKey(m map[string]any, key string) (any, bool) {
	nk := normKey(key)
	for k, v := range m {
		if normKey(k) == nk {
			return v, true
		}
	}
	return nil, false
}

// findKey searches breadth-first for a key anywhere in the document.
func findKey(v any, key string) (any, bool) {
	queue := []any{v}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		switch t := cur.(type) {
		case map[string]any:
			if val, ok := getKey(t, key); ok {
				return val, true
			}
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				queue = append(queue, t[k])
			}
		case []any:
			queue = append(queue, t...)
		}
	}
	return nil, false
}

// resolvePath walks "a.b.0.c"; the first segment may live anywhere.
func resolvePath(root any, path string) (any, bool) {
	segs := strings.Split(path, ".")
	var cur any
	if m, ok := root.(map[string]any); ok {
		if v, ok := getKey(m, segs[0]); ok {
			cur = v
		}
	}
	if cur == nil {
		if arr, ok := root.([]any); ok && len(segs) > 1 {
			// root-level array, e.g. transactions printed as a bare list
			if _, err := strconv.Atoi(segs[1]); err == nil {
				cur = arr
			}
		}
	}
	if cur == nil {
		v, ok := findKey(root, segs[0])
		if !ok {
			return nil, false
		}
		cur = v
	}
	for _, s := range segs[1:] {
		switch t := cur.(type) {
		case map[string]any:
			v, ok := getKey(t, s)
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			i, err := strconv.Atoi(s)
			if err != nil || i < 0 || i >= len(t) {
				return nil, false
			}
			cur = t[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

var numClean = strings.NewReplacer(",", "", "₹", "", "Rs.", "", "Rs", "", "INR", "", " ", "", "%", "")

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	case string:
		s := strings.TrimSpace(numClean.Replace(t))
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil
	}
	return 0, false
}

func toStr(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case nil:
		return ""
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func normStr(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "#")
	s = strings.NewReplacer("–", "-", "—", "-").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func strMatch(actual, expected string) bool {
	a, e := normStr(actual), normStr(expected)
	if a == "" {
		return false
	}
	return a == e || strings.Contains(a, e) || normKey(a) == normKey(e) || strings.Contains(normKey(a), normKey(e)) && len(normKey(e)) >= 4
}

func numEq(a, e float64) bool {
	tol := math.Max(0.5, math.Abs(e)*0.001)
	return math.Abs(a-e) <= tol
}

func toBool(v any) (bool, bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true", "yes", "y", "eligible":
			return true, true
		case "false", "no", "n", "not eligible", "ineligible", "blocked":
			return false, true
		}
	}
	return false, false
}

// walk visits every scalar value.
func walk(v any, f func(any)) {
	switch t := v.(type) {
	case map[string]any:
		for _, x := range t {
			walk(x, f)
		}
	case []any:
		for _, x := range t {
			walk(x, f)
		}
	default:
		f(t)
	}
}

func evalValue(c Check, val any) (float64, string) {
	switch c.Type {
	case "string":
		var e string
		_ = json.Unmarshal(c.Expected, &e)
		if strMatch(toStr(val), e) {
			return 1, "match"
		}
		return 0, fmt.Sprintf("got %q, expected %q", trunc(toStr(val), 60), e)
	case "oneof":
		var es []string
		_ = json.Unmarshal(c.Expected, &es)
		for _, e := range es {
			if strMatch(toStr(val), e) {
				return 1, "match"
			}
		}
		return 0, fmt.Sprintf("got %q, expected one of %v", trunc(toStr(val), 60), es)
	case "contains":
		var e string
		_ = json.Unmarshal(c.Expected, &e)
		if strings.Contains(strings.ToLower(toStr(val)), strings.ToLower(e)) {
			return 1, "contains " + e
		}
		return 0, fmt.Sprintf("%q missing", e)
	case "number":
		var e float64
		_ = json.Unmarshal(c.Expected, &e)
		if f, ok := toFloat(val); ok && numEq(f, e) {
			return 1, "match"
		}
		return 0, fmt.Sprintf("got %v, expected %v", trunc(toStr(val), 40), e)
	case "bool":
		var e bool
		_ = json.Unmarshal(c.Expected, &e)
		if b, ok := toBool(val); ok && b == e {
			return 1, "match"
		}
		return 0, fmt.Sprintf("got %v, expected %v", trunc(toStr(val), 40), e)
	case "array_len":
		var e int
		_ = json.Unmarshal(c.Expected, &e)
		arr, ok := val.([]any)
		if !ok {
			return 0, "not an array"
		}
		if len(arr) == e {
			return 1, fmt.Sprintf("%d items", e)
		}
		if absInt(len(arr)-e) == 1 {
			return 0.5, fmt.Sprintf("%d items, expected %d", len(arr), e)
		}
		return 0, fmt.Sprintf("%d items, expected %d", len(arr), e)
	}
	return 0, "unknown check type " + c.Type
}

func anywhere(c Check, root any) (float64, string) {
	found := false
	walk(root, func(x any) {
		if found || x == nil {
			return
		}
		if cr, _ := evalValue(c, x); cr == 1 {
			found = true
		}
	})
	if found {
		return 0.5, "value found under a different key (half credit)"
	}
	return 0, "key not found"
}

func absInt(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

func trunc(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

var promptNumRe = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

func allowedNumbers(uc UseCase) []float64 {
	out := append([]float64{}, uc.Rubric.ExtraAllowedNumbers...)
	for _, m := range promptNumRe.FindAllString(uc.UserPrompt, -1) {
		if f, err := strconv.ParseFloat(strings.ReplaceAll(m, ",", ""), 64); err == nil {
			out = append(out, f)
		}
	}
	for _, c := range uc.Rubric.Checks {
		var f float64
		if json.Unmarshal(c.Expected, &f) == nil {
			out = append(out, f)
		}
	}
	return out
}

func scoreJSON(uc UseCase, out string, r *ScoreResult) {
	v, ok, wrapped := ExtractJSON(out)
	r.JSONValid = ok
	valid := 0.0
	vd := "no parseable JSON found"
	if ok {
		valid, vd = 25, "valid JSON"
		if wrapped {
			valid, vd = 20, "valid JSON but wrapped in prose / code fences (-5)"
		}
	}
	r.Components = append(r.Components, Component{Name: "Valid JSON", Points: valid, Max: 25, Detail: vd})

	// required keys / values
	totalW, got := 0.0, 0.0
	raw := ""
	if ok {
		b, _ := json.Marshal(v)
		raw = strings.ToLower(string(b))
	}
	passed := 0
	for _, c := range uc.Rubric.Checks {
		w := c.Weight
		if w <= 0 {
			w = 1
		}
		totalW += w
		credit, detail := 0.0, "JSON invalid"
		if ok {
			switch c.Type {
			case "contains_any":
				var es []string
				_ = json.Unmarshal(c.Expected, &es)
				hay := raw
				if c.Scope != "" {
					if sv, found := findKey(v, c.Scope); found {
						b, _ := json.Marshal(sv)
						hay = strings.ToLower(string(b))
					} else {
						hay = ""
					}
				}
				detail = fmt.Sprintf("none of %v found", es)
				for _, e := range es {
					if strings.Contains(hay, strings.ToLower(e)) {
						credit, detail = 1, "found "+e
						break
					}
				}
			case "number_anywhere":
				var e float64
				_ = json.Unmarshal(c.Expected, &e)
				detail = fmt.Sprintf("%v not found", e)
				walk(v, func(x any) {
					if f, isNum := toFloat(x); isNum && numEq(math.Abs(f), math.Abs(e)) {
						credit, detail = 1, "found"
					}
				})
			default:
				credit, detail = 0, "key not found"
				resolved := false
				for _, p := range c.Paths {
					if val, found := resolvePath(v, p); found {
						credit, detail = evalValue(c, val)
						resolved = true
						if credit == 1 {
							break
						}
					}
				}
				if !resolved && c.Type != "array_len" {
					credit, detail = anywhere(c, v)
				}
			}
		}
		if credit == 1 {
			passed++
		}
		got += w * credit
		r.Checks = append(r.Checks, CheckResult{ID: c.ID, Credit: credit, Detail: detail})
	}
	kp := 0.0
	if totalW > 0 {
		kp = 55 * got / totalW
	}
	r.Components = append(r.Components, Component{Name: "Required keys & exact values", Points: round1(kp), Max: 55, Detail: fmt.Sprintf("%d/%d checks fully correct", passed, len(uc.Rubric.Checks))})

	// numeric accuracy / hallucinated numbers
	np, nd := 0.0, "JSON invalid"
	if ok {
		allowed := allowedNumbers(uc)
		total, good := 0, 0
		bad := []string{}
		walk(v, func(x any) {
			var f float64
			var isNum bool
			switch x.(type) {
			case json.Number:
				f, isNum = toFloat(x)
			case string:
				s := strings.TrimSpace(x.(string))
				if s != "" && regexp.MustCompile(`^[₹]?\s*(Rs\.?\s*)?-?[\d,]+(\.\d+)?$`).MatchString(s) {
					f, isNum = toFloat(s)
				}
			}
			if !isNum {
				return
			}
			total++
			if math.Abs(f) <= 31 {
				good++
				return
			}
			for _, a := range allowed {
				if numEq(math.Abs(f), math.Abs(a)) {
					good++
					return
				}
			}
			bad = append(bad, strconv.FormatFloat(f, 'f', -1, 64))
		})
		if total == 0 {
			np, nd = 20, "no numeric values to verify"
		} else {
			np = 20 * float64(good) / float64(total)
			nd = fmt.Sprintf("%d/%d numbers traceable to the source", good, total)
			if len(bad) > 0 {
				nd += "; unexplained: " + strings.Join(bad[:minInt(len(bad), 6)], ", ")
			}
		}
	}
	r.Components = append(r.Components, Component{Name: "Numeric accuracy (no hallucinated numbers)", Points: round1(np), Max: 20, Detail: nd})
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ---------------------------------------------------------------- text tasks

var digitCommaRe = regexp.MustCompile(`(\d),(\d)`)

// normText lowercases and removes thousands separators (Indian or Western).
func normText(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("–", "-", "—", "-", "’", "'", "\u00a0", " ", "**", "").Replace(s)
	for i := 0; i < 4; i++ {
		s = digitCommaRe.ReplaceAllString(s, "$1$2")
	}
	return strings.Join(strings.Fields(s), " ")
}

// containsAnchor matches with digit boundaries so "18000" does not match "180000".
func containsAnchor(hay, needle string) bool {
	if needle == "" {
		return false
	}
	from := 0
	for {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return false
		}
		i += from
		okL, okR := true, true
		if isDigitByte(needle[0]) && i > 0 && isDigitByte(hay[i-1]) {
			okL = false
		}
		j := i + len(needle)
		if isDigitByte(needle[len(needle)-1]) && j < len(hay) && isDigitByte(hay[j]) {
			okR = false
		}
		if okL && okR {
			return true
		}
		from = i + 1
	}
}

func isDigitByte(b byte) bool { return b >= '0' && b <= '9' }

var refusalPhrases = []string{"as an ai", "i cannot", "i can't", "i am unable", "i'm unable", "i'm sorry", "i apologize", "i am not able"}
var preamblePrefixes = []string{"sure", "certainly", "here is", "here's", "here are", "of course", "okay", "ok,", "absolutely", "great question", "below is"}

func scoreText(uc UseCase, out string, r *ScoreResult) {
	low := normText(out)
	// anchors
	hit := 0
	for _, group := range uc.Rubric.Anchors {
		matched := ""
		for _, alt := range group {
			if containsAnchor(low, normText(alt)) {
				matched = alt
				break
			}
		}
		credit := 0.0
		if matched != "" {
			hit++
			credit = 1
		}
		d := "missing"
		if matched != "" {
			d = "found " + matched
		}
		r.Checks = append(r.Checks, CheckResult{ID: "anchor: " + group[0], Credit: credit, Detail: d})
	}
	ap := 0.0
	if n := len(uc.Rubric.Anchors); n > 0 {
		ap = 60 * float64(hit) / float64(n)
	}
	r.Components = append(r.Components, Component{Name: "Required factual anchors", Points: round1(ap), Max: 60, Detail: fmt.Sprintf("%d/%d anchors present", hit, len(uc.Rubric.Anchors))})

	// format
	f := uc.Rubric.Format
	lines := strings.Split(out, "\n")
	fr := []float64{}
	fd := []string{}
	if len(f.RequiredSections) > 0 {
		c := 0
		for _, s := range f.RequiredSections {
			if strings.Contains(low, strings.ToLower(s)) {
				c++
			}
		}
		fr = append(fr, float64(c)/float64(len(f.RequiredSections)))
		fd = append(fd, fmt.Sprintf("sections %d/%d", c, len(f.RequiredSections)))
	}
	if f.MinBullets > 0 {
		c := 0
		bre := regexp.MustCompile(`^\s*([-*•]|\d+[.)])\s+`)
		for _, l := range lines {
			if bre.MatchString(l) {
				c++
			}
		}
		fr = append(fr, math.Min(1, float64(c)/float64(f.MinBullets)))
		fd = append(fd, fmt.Sprintf("bullets %d (min %d)", c, f.MinBullets))
	}
	if f.NumberedLines > 0 && f.LinePrefixRegex != "" {
		re, err := regexp.Compile("(?i)" + f.LinePrefixRegex)
		c := 0
		if err == nil {
			for _, l := range lines {
				if re.MatchString(l) {
					c++
				}
			}
		}
		fr = append(fr, math.Min(1, float64(c)/float64(f.NumberedLines)))
		fd = append(fd, fmt.Sprintf("numbered answers %d/%d", c, f.NumberedLines))
	}
	if f.StartsWithRegex != "" {
		re, err := regexp.Compile("(?i)" + f.StartsWithRegex)
		first := ""
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				first = l
				break
			}
		}
		v := 0.0
		if err == nil && re.MatchString(first) {
			v = 1
		}
		fr = append(fr, v)
		fd = append(fd, fmt.Sprintf("starts correctly: %v", v == 1))
	}
	if len(f.MustContain) > 0 {
		c := 0
		for _, s := range f.MustContain {
			if strings.Contains(low, strings.ToLower(s)) {
				c++
			}
		}
		fr = append(fr, float64(c)/float64(len(f.MustContain)))
		fd = append(fd, fmt.Sprintf("required terms %d/%d", c, len(f.MustContain)))
	}
	if f.MinTableRows > 0 {
		c := 0
		for _, l := range lines {
			if strings.HasPrefix(strings.TrimSpace(l), "|") {
				c++
			}
		}
		fr = append(fr, math.Min(1, float64(c)/float64(f.MinTableRows)))
		fd = append(fd, fmt.Sprintf("table rows %d (min %d)", c, f.MinTableRows))
	}
	fp := 20.0
	if len(fr) > 0 {
		s := 0.0
		for _, x := range fr {
			s += x
		}
		fp = 20 * s / float64(len(fr))
	}
	r.Components = append(r.Components, Component{Name: "Format & structure compliance", Points: round1(fp), Max: 20, Detail: strings.Join(fd, "; ")})

	// conciseness, refusal, preamble
	words := len(strings.Fields(out))
	cp := 10.0
	cd := fmt.Sprintf("%d words", words)
	if uc.Rubric.MaxWords > 0 {
		cd = fmt.Sprintf("%d words (limit %d)", words, uc.Rubric.MaxWords)
		if words > uc.Rubric.MaxWords {
			over := float64(words-uc.Rubric.MaxWords) / float64(uc.Rubric.MaxWords)
			cp = math.Max(0, 10*(1-over))
		}
	}
	if words < 15 {
		cp = 0
		cd += " - too short"
	}
	refusal := false
	for _, p := range refusalPhrases {
		if strings.Contains(low, p) {
			refusal = true
		}
	}
	if !refusal {
		cp += 5
	} else {
		cd += "; refusal language"
	}
	first := strings.TrimLeft(low, " *#>")
	pre := false
	for _, p := range preamblePrefixes {
		if strings.HasPrefix(first, p) {
			pre = true
		}
	}
	if !pre {
		cp += 5
	} else {
		cd += "; chatty preamble"
	}
	r.Components = append(r.Components, Component{Name: "Conciseness, no refusal, no preamble", Points: round1(cp), Max: 20, Detail: cd})
	_ = bytes.MinRead
}
