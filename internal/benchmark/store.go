package benchmark

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Result is one captured run (local, cloud API or manually pasted).
type Result struct {
	ID               string       `json:"id"`
	Timestamp        time.Time    `json:"timestamp"`
	RunID            string       `json:"run_id"`
	Source           string       `json:"source"` // local | cloud | manual
	Provider         string       `json:"provider"`
	Model            string       `json:"model"`
	ModelID          string       `json:"model_id"`
	Mode             string       `json:"mode"`
	ModeLabel        string       `json:"mode_label"`
	UseCaseID        string       `json:"use_case_id"`
	UseCaseTitle     string       `json:"use_case_title"`
	Category         string       `json:"category"`
	PromptTokens     int          `json:"prompt_tokens"`
	CompletionTokens int          `json:"completion_tokens"`
	TTFTms           float64      `json:"ttft_ms"`
	TotalMs          float64      `json:"total_ms"`
	TokPerSec        float64      `json:"tok_per_sec"`
	PromptTokPerSec  float64      `json:"prompt_tok_per_sec"`
	DraftN           int          `json:"draft_n"`
	DraftAccepted    int          `json:"draft_accepted"`
	AcceptanceRate   float64      `json:"acceptance_rate"`
	PeakVRAMMB       int          `json:"peak_vram_mb"`
	PeakRAMMB        int          `json:"peak_ram_mb"`
	CostINR          float64      `json:"cost_inr"`
	CostINRPer10k    float64      `json:"cost_inr_per_10k"`
	Quality          float64      `json:"quality"`
	Score            *ScoreResult `json:"score,omitempty"`
	Output           string       `json:"output"`
	Error            string       `json:"error,omitempty"`
	Hardware         string       `json:"hardware"`
	ServerCommand    string       `json:"server_command,omitempty"`
	MetricsSource    string       `json:"metrics_source,omitempty"`
	Temperature      float64      `json:"temperature"`
	MaxTokens        int          `json:"max_tokens"`
	Repeat           int          `json:"repeat"`
	Note             string       `json:"note,omitempty"`
}

// Store persists results to results/benchmarks.json.
type Store struct {
	mu      sync.Mutex
	path    string
	results []Result
	seq     int
}

// NewStore loads (or creates) the results database.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "benchmarks.json")}
	if b, err := os.ReadFile(s.path); err == nil && len(b) > 0 {
		if err := json.Unmarshal(b, &s.results); err != nil {
			// keep a backup of a corrupted file and start fresh
			_ = os.WriteFile(s.path+".corrupt-"+time.Now().Format("20060102-150405"), b, 0o644)
			s.results = nil
		}
	}
	return s, nil
}

// Path of the JSON database.
func (s *Store) Path() string { return s.path }

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.results, "", " ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Add appends a result (assigning ID / timestamp) and saves.
func (s *Store) Add(r Result) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	if r.ID == "" {
		r.ID = fmt.Sprintf("r-%d-%d", time.Now().UnixNano(), s.seq)
	}
	if r.Timestamp.IsZero() {
		r.Timestamp = time.Now()
	}
	if r.DraftN > 0 {
		r.AcceptanceRate = float64(r.DraftAccepted) / float64(r.DraftN)
	}
	s.results = append(s.results, r)
	return r, s.saveLocked()
}

// List returns a copy of all results.
func (s *Store) List() []Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Result(nil), s.results...)
}

// Delete removes one result.
func (s *Store) Delete(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.results {
		if r.ID == id {
			s.results = append(s.results[:i], s.results[i+1:]...)
			_ = s.saveLocked()
			return true
		}
	}
	return false
}

// Clear removes all results, optionally only one source ("" = all).
func (s *Store) Clear(source string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	keep := s.results[:0]
	n := 0
	for _, r := range s.results {
		if source != "" && r.Source != source {
			keep = append(keep, r)
			continue
		}
		n++
	}
	s.results = keep
	_ = s.saveLocked()
	return n
}

// CSVColumns is the header of results_raw.csv.
var CSVColumns = []string{"id", "timestamp", "run_id", "source", "provider", "model", "mode", "mode_label", "use_case_id", "use_case_title", "category",
	"quality_0_100", "tok_per_sec", "ttft_ms", "total_latency_s", "prompt_tokens", "completion_tokens", "prompt_tok_per_sec", "draft_n", "draft_accepted", "acceptance_rate",
	"peak_vram_mb", "peak_ram_mb", "cost_inr", "cost_inr_per_10k_requests", "hardware", "metrics_source", "error"}

func f2(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }

// WriteCSV exports all results.
func (s *Store) WriteCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	_ = cw.Write(CSVColumns)
	for _, r := range s.List() {
		_ = cw.Write([]string{r.ID, r.Timestamp.Format(time.RFC3339), r.RunID, r.Source, r.Provider, r.Model, r.Mode, r.ModeLabel, r.UseCaseID, r.UseCaseTitle, r.Category,
			f2(r.Quality), f2(r.TokPerSec), f2(r.TTFTms), strconv.FormatFloat(r.TotalMs/1000, 'f', 3, 64), strconv.Itoa(r.PromptTokens), strconv.Itoa(r.CompletionTokens), f2(r.PromptTokPerSec),
			strconv.Itoa(r.DraftN), strconv.Itoa(r.DraftAccepted), strconv.FormatFloat(r.AcceptanceRate, 'f', 3, 64), strconv.Itoa(r.PeakVRAMMB), strconv.Itoa(r.PeakRAMMB),
			strconv.FormatFloat(r.CostINR, 'f', 4, 64), f2(r.CostINRPer10k), r.Hardware, r.MetricsSource, r.Error})
	}
	cw.Flush()
	return cw.Error()
}

// GroupSummary aggregates one (source, model, mode) configuration.
type GroupSummary struct {
	Source           string  `json:"source"`
	Provider         string  `json:"provider"`
	Model            string  `json:"model"`
	Mode             string  `json:"mode"`
	ModeLabel        string  `json:"mode_label"`
	Runs             int     `json:"runs"`
	UseCases         int     `json:"use_cases"`
	AvgQuality       float64 `json:"avg_quality"`
	AvgTokPerSec     float64 `json:"avg_tok_per_sec"`
	AvgTTFTms        float64 `json:"avg_ttft_ms"`
	AvgLatencyS      float64 `json:"avg_latency_s"`
	AvgAcceptance    float64 `json:"avg_acceptance_rate"`
	PeakVRAMMB       int     `json:"peak_vram_mb"`
	PeakRAMMB        int     `json:"peak_ram_mb"`
	AvgCostINR       float64 `json:"avg_cost_inr"`
	CostINRPer10k    float64 `json:"cost_inr_per_10k"`
	SpeedupVsVanilla float64 `json:"speedup_vs_vanilla"` // mean of per-use-case tok/s ratios (local only)
}

// UseCaseSpeedup is speed per use case per mode for one local model.
type UseCaseSpeedup struct {
	Model     string             `json:"model"`
	UseCaseID string             `json:"use_case_id"`
	Title     string             `json:"title"`
	TokPerSec map[string]float64 `json:"tok_per_sec"` // mode -> avg tok/s
	Speedup   map[string]float64 `json:"speedup"`     // mode -> ratio vs vanilla
	Quality   map[string]float64 `json:"quality"`
}

// Summary is the analytics payload (results_summary.json).
type Summary struct {
	GeneratedAt time.Time        `json:"generated_at"`
	TotalRuns   int              `json:"total_runs"`
	Groups      []GroupSummary   `json:"groups"`
	PerUseCase  []UseCaseSpeedup `json:"per_use_case"`
}

type agg struct {
	n                            int
	q, tps, ttft, lat, acc, cost float64
	accN                         int
	vram, ram                    int
	ucs                          map[string]bool
	g                            GroupSummary
}

// Summarize computes per-configuration averages and speedups.
func (s *Store) Summarize() Summary {
	rs := s.List()
	sum := Summary{GeneratedAt: time.Now(), TotalRuns: len(rs)}
	groups := map[string]*agg{}
	order := []string{}
	type ucKey struct{ model, uc string }
	ucModes := map[ucKey]map[string][]float64{}
	ucQual := map[ucKey]map[string][]float64{}
	titles := map[string]string{}
	for _, r := range rs {
		if r.Error != "" {
			continue
		}
		k := r.Source + "|" + r.Model + "|" + r.Mode
		a, ok := groups[k]
		if !ok {
			a = &agg{ucs: map[string]bool{}, g: GroupSummary{Source: r.Source, Provider: r.Provider, Model: r.Model, Mode: r.Mode, ModeLabel: r.ModeLabel}}
			groups[k] = a
			order = append(order, k)
		}
		a.n++
		a.q += r.Quality
		a.tps += r.TokPerSec
		a.ttft += r.TTFTms
		a.lat += r.TotalMs / 1000
		a.cost += r.CostINR
		if r.DraftN > 0 {
			a.acc += r.AcceptanceRate
			a.accN++
		}
		if r.PeakVRAMMB > a.vram {
			a.vram = r.PeakVRAMMB
		}
		if r.PeakRAMMB > a.ram {
			a.ram = r.PeakRAMMB
		}
		a.ucs[r.UseCaseID] = true
		titles[r.UseCaseID] = r.UseCaseTitle
		if r.Source == "local" && r.TokPerSec > 0 {
			uk := ucKey{r.Model, r.UseCaseID}
			if ucModes[uk] == nil {
				ucModes[uk] = map[string][]float64{}
				ucQual[uk] = map[string][]float64{}
			}
			ucModes[uk][r.Mode] = append(ucModes[uk][r.Mode], r.TokPerSec)
			ucQual[uk][r.Mode] = append(ucQual[uk][r.Mode], r.Quality)
		}
	}
	mean := func(xs []float64) float64 {
		if len(xs) == 0 {
			return 0
		}
		t := 0.0
		for _, x := range xs {
			t += x
		}
		return t / float64(len(xs))
	}
	// per use case speedups
	modelModeRatios := map[string][]float64{}
	keys := make([]ucKey, 0, len(ucModes))
	for k := range ucModes {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].model != keys[j].model {
			return keys[i].model < keys[j].model
		}
		return keys[i].uc < keys[j].uc
	})
	for _, k := range keys {
		u := UseCaseSpeedup{Model: k.model, UseCaseID: k.uc, Title: titles[k.uc], TokPerSec: map[string]float64{}, Speedup: map[string]float64{}, Quality: map[string]float64{}}
		for m, xs := range ucModes[k] {
			u.TokPerSec[m] = math.Round(mean(xs)*100) / 100
			u.Quality[m] = math.Round(mean(ucQual[k][m])*10) / 10
		}
		if base := u.TokPerSec["vanilla"]; base > 0 {
			for m, v := range u.TokPerSec {
				ratio := v / base
				u.Speedup[m] = math.Round(ratio*100) / 100
				modelModeRatios[k.model+"|"+m] = append(modelModeRatios[k.model+"|"+m], ratio)
			}
		}
		sum.PerUseCase = append(sum.PerUseCase, u)
	}
	for _, k := range order {
		a := groups[k]
		g := a.g
		n := float64(a.n)
		g.Runs = a.n
		g.UseCases = len(a.ucs)
		g.AvgQuality = math.Round(a.q/n*10) / 10
		g.AvgTokPerSec = math.Round(a.tps/n*100) / 100
		g.AvgTTFTms = math.Round(a.ttft/n*10) / 10
		g.AvgLatencyS = math.Round(a.lat/n*1000) / 1000
		if a.accN > 0 {
			g.AvgAcceptance = math.Round(a.acc/float64(a.accN)*1000) / 1000
		}
		g.PeakVRAMMB, g.PeakRAMMB = a.vram, a.ram
		g.AvgCostINR = math.Round(a.cost/n*10000) / 10000
		g.CostINRPer10k = math.Round(a.cost/n*10000*100) / 100
		if g.Source == "local" {
			if xs := modelModeRatios[g.Model+"|"+g.Mode]; len(xs) > 0 {
				g.SpeedupVsVanilla = math.Round(mean(xs)*100) / 100
			}
		}
		sum.Groups = append(sum.Groups, g)
	}
	return sum
}
