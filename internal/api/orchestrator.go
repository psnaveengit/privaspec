package api

// Orchestration of playground runs, the 10-use-case benchmark suite, cloud
// comparisons, manual imports and exports.

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/psnaveengit/privaspec/internal/brand"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/psnaveengit/privaspec/internal/benchmark"
	"github.com/psnaveengit/privaspec/internal/hardware"
	"github.com/psnaveengit/privaspec/internal/runner"
)

// BenchState is the live progress of the benchmark suite.
type BenchState struct {
	Running   bool      `json:"running"`
	Paused    bool      `json:"paused"`
	RunID     string    `json:"run_id"`
	Total     int       `json:"total"`
	Done      int       `json:"done"`
	Errors    int       `json:"errors"`
	Mode      string    `json:"mode"`
	Current   string    `json:"current"`
	Message   string    `json:"message"`
	Model     string    `json:"model"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	LastScore float64   `json:"last_score"`
	LastTPS   float64   `json:"last_tps"`
}

// CloudState is the live progress of a cloud run.
type CloudState struct {
	Running   bool      `json:"running"`
	RunID     string    `json:"run_id"`
	Model     string    `json:"model"`
	Total     int       `json:"total"`
	Done      int       `json:"done"`
	Errors    int       `json:"errors"`
	Current   string    `json:"current"`
	Message   string    `json:"message"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
}

// genOptions controls one local generation.
type genOptions struct {
	MaxTokens   int
	Temperature float64
	ThinkingOff bool
	BaseURL     string
}

// sampler tracks peak VRAM (nvidia-smi) and server RSS during a request.
type sampler struct {
	stop      chan struct{}
	wg        sync.WaitGroup
	vram, rss int
	mu        sync.Mutex
}

func startSampler(pid int) *sampler {
	s := &sampler{stop: make(chan struct{})}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		t := time.NewTicker(400 * time.Millisecond)
		defer t.Stop()
		for {
			v := hardware.VRAMUsedMB()
			r := hardware.ProcessRSSMB(pid)
			s.mu.Lock()
			if v > s.vram {
				s.vram = v
			}
			if r > s.rss {
				s.rss = r
			}
			s.mu.Unlock()
			select {
			case <-s.stop:
				return
			case <-t.C:
			}
		}
	}()
	return s
}

func (s *sampler) finish() (int, int) {
	close(s.stop)
	s.wg.Wait()
	return s.vram, s.rss
}

func messagesFor(uc benchmark.UseCase) []runner.ChatMessage {
	msgs := []runner.ChatMessage{}
	if uc.SystemPrompt != "" {
		msgs = append(msgs, runner.ChatMessage{Role: "system", Content: uc.SystemPrompt})
	}
	return append(msgs, runner.ChatMessage{Role: "user", Content: uc.UserPrompt})
}

// generateLocal runs one use case against the local (or external) server.
func (a *App) generateLocal(ctx context.Context, uc benchmark.UseCase, mode, modelName string, opt genOptions, onDelta func(kind, text string)) benchmark.Result {
	st := a.srv.Status()
	base := opt.BaseURL
	if base == "" {
		base = a.srv.BaseURL()
	}
	maxTok := opt.MaxTokens
	if maxTok <= 0 {
		maxTok = uc.MaxTokens
	}
	if maxTok <= 0 {
		maxTok = 700
	}
	extra := map[string]any{"cache_prompt": false}
	if opt.ThinkingOff {
		extra["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
	}
	smp := startSampler(st.PID)
	res, err := runner.ChatStream(ctx, a.local, base, "", nil, runner.ChatRequest{Model: "local", Messages: messagesFor(uc), MaxTokens: maxTok, Temperature: opt.Temperature, Seed: 42, Extra: extra}, onDelta)
	vram, rss := smp.finish()
	r := benchmark.Result{Source: "local", Provider: "llama.cpp", Model: modelName, ModelID: st.Config.ModelID, Mode: mode, ModeLabel: runner.ModeLabel(mode),
		UseCaseID: uc.ID, UseCaseTitle: uc.Title, Category: uc.Category, PromptTokens: res.PromptTokens, CompletionTokens: res.CompletionTokens,
		TTFTms: res.TTFTms, TotalMs: res.TotalMs, TokPerSec: res.TokPerSec, PromptTokPerSec: res.PromptTokPerSec, DraftN: res.DraftN, DraftAccepted: res.DraftAccepted,
		PeakVRAMMB: vram, PeakRAMMB: rss, Output: res.Text, Hardware: a.hardwareInfo(false).Badge, ServerCommand: st.Command, MetricsSource: res.MetricsSource,
		Temperature: opt.Temperature, MaxTokens: maxTok}
	if r.DraftN > 0 {
		r.AcceptanceRate = float64(r.DraftAccepted) / float64(r.DraftN)
	}
	if err != nil {
		r.Error = err.Error()
	}
	if strings.TrimSpace(res.Text) == "" && res.Reasoning != "" {
		r.Note = "model produced only reasoning tokens - enable 'Thinking off' or raise max tokens"
	}
	if uc.Rubric.Type != "" {
		sc := benchmark.Score(uc, res.Text)
		r.Score = &sc
		r.Quality = sc.Total
	} else {
		r.Note = strings.TrimSpace(r.Note + " custom prompt (not scored)")
	}
	return r
}

// ensureServer (re)starts llama-server for cfg unless already running with it.
func (a *App) ensureServer(ctx context.Context, cfg runner.ServerConfig, status func(string)) error {
	resolved, warn, err := a.resolveConfig(cfg)
	if err != nil {
		return err
	}
	for _, w := range warn {
		status("warning: " + w)
	}
	if !a.srv.SameConfig(resolved) {
		status(fmt.Sprintf("Starting llama-server · %s · %s ...", resolved.ModelName, runner.ModeLabel(resolved.Mode)))
		if err := a.srv.Start(resolved); err != nil {
			return err
		}
	}
	wctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	if err := a.srv.WaitReady(wctx); err != nil {
		return err
	}
	// short warm-up so the first measured request is not penalised by cold caches
	status("Warming up ...")
	_, _ = runner.ChatStream(ctx, a.local, a.srv.BaseURL(), "", nil, runner.ChatRequest{Model: "local", Messages: []runner.ChatMessage{{Role: "user", Content: "Say OK."}}, MaxTokens: 8, Temperature: 0}, nil)
	return nil
}

// ---------------------------------------------------------------- playground (SSE)

type playgroundReq struct {
	UseCaseID    string              `json:"use_case_id"`
	CustomSystem string              `json:"custom_system"`
	CustomUser   string              `json:"custom_user"`
	Modes        []string            `json:"modes"`
	Config       runner.ServerConfig `json:"config"`
	MaxTokens    int                 `json:"max_tokens"`
	Temperature  float64             `json:"temperature"`
	Save         bool                `json:"save"`
	ExternalURL  string              `json:"external_url"`
}

func (a *App) useCaseFor(id, sys, user string) (benchmark.UseCase, error) {
	if id != "" && id != "custom" {
		uc, ok := a.ucByID[id]
		if !ok {
			return uc, fmt.Errorf("unknown use case %s", id)
		}
		return uc, nil
	}
	if strings.TrimSpace(user) == "" {
		return benchmark.UseCase{}, fmt.Errorf("custom prompt is empty")
	}
	return benchmark.UseCase{ID: "custom", Title: "Custom prompt", Category: "custom", SystemPrompt: sys, UserPrompt: user, MaxTokens: 700}, nil
}

func (a *App) hPlayground(w http.ResponseWriter, r *http.Request) {
	var in playgroundReq
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	uc, err := a.useCaseFor(in.UseCaseID, in.CustomSystem, in.CustomUser)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if len(in.Modes) == 0 {
		in.Modes = []string{runner.ModeVanilla, runner.ModeMTP}
	}
	if !a.acquire("playground") {
		writeErr(w, 409, "another run is in progress (benchmark / cloud / playground)")
		return
	}
	defer a.release()
	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	var wmu sync.Mutex
	send := func(ev map[string]any) {
		wmu.Lock()
		defer wmu.Unlock()
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if fl != nil {
			fl.Flush()
		}
	}
	ctx := r.Context()
	runID := "pg-" + time.Now().Format("20060102-150405")
	results := []benchmark.Result{}
	for lane, mode := range in.Modes {
		status := func(msg string) { send(map[string]any{"type": "status", "lane": lane, "message": msg}) }
		modelName := in.Config.ModelName
		if in.ExternalURL == "" && mode != "current" {
			cfg := in.Config
			cfg.Mode = mode
			if err := a.ensureServer(ctx, cfg, status); err != nil {
				send(map[string]any{"type": "error", "lane": lane, "message": err.Error()})
				continue
			}
			modelName = a.srv.Status().Model
		}
		status("Generating ...")
		res := a.generateLocal(ctx, uc, mode, modelName, genOptions{MaxTokens: in.MaxTokens, Temperature: in.Temperature, ThinkingOff: in.Config.ThinkingOff, BaseURL: strings.TrimSpace(in.ExternalURL)}, func(kind, text string) {
			send(map[string]any{"type": "delta", "lane": lane, "kind": kind, "text": text})
		})
		res.RunID = runID
		if in.Save && res.Error == "" && uc.ID != "custom" {
			if saved, err := a.store.Add(res); err == nil {
				res = saved
			}
		}
		results = append(results, res)
		send(map[string]any{"type": "result", "lane": lane, "result": res})
		if ctx.Err() != nil {
			return
		}
	}
	done := map[string]any{"type": "done"}
	if len(results) >= 2 && results[0].TokPerSec > 0 {
		done["speedup"] = results[1].TokPerSec / results[0].TokPerSec
	}
	send(done)
}

// ---------------------------------------------------------------- benchmark suite

type benchReq struct {
	UseCaseIDs  []string            `json:"use_case_ids"`
	Modes       []string            `json:"modes"`
	Repeats     int                 `json:"repeats"`
	Config      runner.ServerConfig `json:"config"`
	MaxTokens   int                 `json:"max_tokens"`
	Temperature float64             `json:"temperature"`
	ExternalURL string              `json:"external_url"`
}

func (a *App) setBench(f func(b *BenchState)) {
	a.mu.Lock()
	f(&a.bench)
	a.mu.Unlock()
}

func (a *App) hBenchStart(w http.ResponseWriter, r *http.Request) {
	var in benchReq
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if len(in.UseCaseIDs) == 0 {
		for _, u := range a.ucs {
			in.UseCaseIDs = append(in.UseCaseIDs, u.ID)
		}
	}
	for _, id := range in.UseCaseIDs {
		if _, ok := a.ucByID[id]; !ok {
			writeErr(w, 400, "unknown use case "+id)
			return
		}
	}
	if len(in.Modes) == 0 {
		in.Modes = []string{runner.ModeVanilla}
	}
	if in.Repeats <= 0 {
		in.Repeats = 1
	}
	if in.Repeats > 10 {
		in.Repeats = 10
	}
	if !a.acquire("benchmark") {
		writeErr(w, 409, "another run is in progress")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	runID := "bench-" + time.Now().Format("20060102-150405")
	a.mu.Lock()
	a.benchCancel = cancel
	a.benchPaused = false
	a.bench = BenchState{Running: true, RunID: runID, Total: len(in.UseCaseIDs) * len(in.Modes) * in.Repeats, StartedAt: time.Now(), Message: "starting"}
	a.mu.Unlock()
	go a.runBench(ctx, runID, in)
	writeJSON(w, 200, map[string]any{"run_id": runID})
}

func (a *App) runBench(ctx context.Context, runID string, in benchReq) {
	defer a.release()
	defer a.setBench(func(b *BenchState) {
		b.Running = false
		b.EndedAt = time.Now()
		if ctx.Err() != nil {
			b.Message = "stopped by user"
		} else {
			b.Message = fmt.Sprintf("finished: %d runs, %d errors", b.Done, b.Errors)
		}
	})
	for _, mode := range in.Modes {
		a.setBench(func(b *BenchState) { b.Mode = mode })
		modelName := in.Config.ModelName
		if in.ExternalURL == "" && mode != "current" {
			cfg := in.Config
			cfg.Mode = mode
			err := a.ensureServer(ctx, cfg, func(msg string) { a.setBench(func(b *BenchState) { b.Message = msg }) })
			if err != nil {
				n := len(in.UseCaseIDs) * in.Repeats
				a.setBench(func(b *BenchState) {
					b.Errors += n
					b.Done += n
					b.Message = "mode " + mode + " failed: " + err.Error()
				})
				if ctx.Err() != nil {
					return
				}
				continue
			}
			modelName = a.srv.Status().Model
		}
		a.setBench(func(b *BenchState) { b.Model = modelName })
		for _, id := range in.UseCaseIDs {
			uc := a.ucByID[id]
			for rep := 1; rep <= in.Repeats; rep++ {
				for { // pause support
					a.mu.Lock()
					p := a.benchPaused
					a.mu.Unlock()
					if !p || ctx.Err() != nil {
						break
					}
					a.setBench(func(b *BenchState) { b.Message = "paused" })
					time.Sleep(500 * time.Millisecond)
				}
				if ctx.Err() != nil {
					return
				}
				a.setBench(func(b *BenchState) {
					b.Current = uc.Title
					b.Message = fmt.Sprintf("%s · %s (repeat %d/%d)", runner.ModeLabel(mode), uc.Title, rep, in.Repeats)
				})
				res := a.generateLocal(ctx, uc, mode, modelName, genOptions{MaxTokens: in.MaxTokens, Temperature: in.Temperature, ThinkingOff: in.Config.ThinkingOff, BaseURL: strings.TrimSpace(in.ExternalURL)}, nil)
				if ctx.Err() != nil {
					return
				}
				res.RunID, res.Repeat = runID, rep
				_, _ = a.store.Add(res)
				a.setBench(func(b *BenchState) {
					b.Done++
					if res.Error != "" {
						b.Errors++
					}
					b.LastScore, b.LastTPS = res.Quality, res.TokPerSec
				})
			}
		}
	}
}

func (a *App) hBenchStop(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if a.benchCancel != nil {
		a.benchCancel()
	}
	a.benchPaused = false
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) hBenchPause(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	a.benchPaused = true
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) hBenchResume(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	a.benchPaused = false
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ---------------------------------------------------------------- cloud

type cloudReq struct {
	Config      runner.CloudConfig `json:"config"`
	UseCaseIDs  []string           `json:"use_case_ids"`
	MaxTokens   int                `json:"max_tokens"`
	Temperature float64            `json:"temperature"`
}

func (a *App) generateCloud(ctx context.Context, cfg runner.CloudConfig, uc benchmark.UseCase, maxTok int, temp float64) benchmark.Result {
	if maxTok <= 0 {
		maxTok = uc.MaxTokens
	}
	res, err := runner.ChatStream(ctx, a.cloudHTTP, cfg.BaseURL, cfg.APIKey, nil, runner.ChatRequest{Model: cfg.Model, Messages: messagesFor(uc), MaxTokens: maxTok, Temperature: temp}, nil)
	r := benchmark.Result{Source: "cloud", Provider: cfg.Provider, Model: cfg.Model, Mode: "cloud", ModeLabel: "Cloud API", UseCaseID: uc.ID, UseCaseTitle: uc.Title, Category: uc.Category,
		PromptTokens: res.PromptTokens, CompletionTokens: res.CompletionTokens, TTFTms: res.TTFTms, TotalMs: res.TotalMs, TokPerSec: res.TokPerSec, Output: res.Text,
		Hardware: "Cloud (" + cfg.Provider + ")", MetricsSource: res.MetricsSource, Temperature: temp, MaxTokens: maxTok}
	if r.PromptTokens == 0 {
		r.PromptTokens = estTokens(uc.SystemPrompt + uc.UserPrompt)
		r.Note = "token counts estimated (provider did not report usage)"
	}
	r.CostINR = runner.CostINR(cfg, r.PromptTokens, r.CompletionTokens)
	r.CostINRPer10k = r.CostINR * 10000
	if err != nil {
		r.Error = err.Error()
	}
	sc := benchmark.Score(uc, res.Text)
	r.Score, r.Quality = &sc, sc.Total
	return r
}

func estTokens(s string) int { return (len([]rune(s)) + 3) / 4 }

func (a *App) hCloudTest(w http.ResponseWriter, r *http.Request) {
	var in cloudReq
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res, err := runner.ChatStream(ctx, a.cloudHTTP, in.Config.BaseURL, in.Config.APIKey, nil, runner.ChatRequest{Model: in.Config.Model, Messages: []runner.ChatMessage{{Role: "user", Content: "Reply with exactly: OK"}}, MaxTokens: 16}, nil)
	if err != nil {
		writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "reply": res.Text, "latency_ms": res.TotalMs, "ttft_ms": res.TTFTms})
}

func (a *App) hCloudRun(w http.ResponseWriter, r *http.Request) {
	var in cloudReq
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if in.Config.BaseURL == "" || in.Config.Model == "" {
		writeErr(w, 400, "base URL and model are required")
		return
	}
	if len(in.UseCaseIDs) == 0 {
		for _, u := range a.ucs {
			in.UseCaseIDs = append(in.UseCaseIDs, u.ID)
		}
	}
	if !a.acquire("cloud") {
		writeErr(w, 409, "another run is in progress")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	runID := "cloud-" + time.Now().Format("20060102-150405")
	a.mu.Lock()
	a.cloudCancel = cancel
	a.cloud = CloudState{Running: true, RunID: runID, Model: in.Config.Model, Total: len(in.UseCaseIDs), StartedAt: time.Now(), Message: "starting"}
	a.mu.Unlock()
	go func() {
		defer a.release()
		for _, id := range in.UseCaseIDs {
			if ctx.Err() != nil {
				break
			}
			uc, ok := a.ucByID[id]
			if !ok {
				continue
			}
			a.mu.Lock()
			a.cloud.Current, a.cloud.Message = uc.Title, "running "+uc.Title
			a.mu.Unlock()
			res := a.generateCloud(ctx, in.Config, uc, in.MaxTokens, in.Temperature)
			res.RunID = runID
			if ctx.Err() == nil {
				_, _ = a.store.Add(res)
			}
			a.mu.Lock()
			a.cloud.Done++
			if res.Error != "" {
				a.cloud.Errors++
				a.cloud.Message = res.Error
			}
			a.mu.Unlock()
		}
		a.mu.Lock()
		a.cloud.Running = false
		a.cloud.EndedAt = time.Now()
		if ctx.Err() != nil {
			a.cloud.Message = "stopped by user"
		} else {
			a.cloud.Message = fmt.Sprintf("finished: %d runs, %d errors", a.cloud.Done, a.cloud.Errors)
		}
		a.mu.Unlock()
	}()
	writeJSON(w, 200, map[string]any{"run_id": runID})
}

func (a *App) hCloudStop(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if a.cloudCancel != nil {
		a.cloudCancel()
	}
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true})
}

// ManualEntry is a response pasted from a web chat UI (ChatGPT / Claude / Gemini).
type ManualEntry struct {
	UseCaseID        string  `json:"use_case_id"`
	Model            string  `json:"model"`
	Provider         string  `json:"provider"`
	Output           string  `json:"output"`
	LatencyS         float64 `json:"latency_s"`
	TTFTms           float64 `json:"ttft_ms"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	InputUSDPer1M    float64 `json:"input_usd_per_1m"`
	OutputUSDPer1M   float64 `json:"output_usd_per_1m"`
	INRPerUSD        float64 `json:"inr_per_usd"`
	Note             string  `json:"note"`
}

func (a *App) manualResult(e ManualEntry) (benchmark.Result, error) {
	uc, ok := a.ucByID[e.UseCaseID]
	if !ok {
		return benchmark.Result{}, fmt.Errorf("unknown use case %q", e.UseCaseID)
	}
	var meta benchmark.ModelMeta
	e.Output, meta = benchmark.StripModelMeta(e.Output)
	if strings.TrimSpace(e.Output) == "" {
		return benchmark.Result{}, fmt.Errorf("output is empty")
	}
	if e.Model == "" && meta.Model != "" {
		e.Model = meta.Model
	}
	if e.Provider == "" && meta.Provider != "" {
		e.Provider = meta.Provider
	}
	if e.Model == "" {
		e.Model = "manual-model"
	}
	if e.Provider == "" {
		e.Provider = "Manual (web UI)"
	}
	note := e.Note
	if e.PromptTokens == 0 {
		e.PromptTokens = estTokens(uc.SystemPrompt + uc.UserPrompt)
		note = strings.TrimSpace(note + " prompt tokens estimated")
	}
	if e.CompletionTokens == 0 {
		e.CompletionTokens = estTokens(e.Output)
		note = strings.TrimSpace(note + " completion tokens estimated")
	}
	r := benchmark.Result{Source: "manual", Provider: e.Provider, Model: e.Model, Mode: "manual", ModeLabel: "Manual import", UseCaseID: uc.ID, UseCaseTitle: uc.Title,
		Category: uc.Category, PromptTokens: e.PromptTokens, CompletionTokens: e.CompletionTokens, TTFTms: e.TTFTms, TotalMs: e.LatencyS * 1000, Output: e.Output,
		Hardware: "Cloud web UI", MetricsSource: "manual", Note: note}
	if e.LatencyS > 0 {
		gen := e.LatencyS - e.TTFTms/1000
		if gen <= 0 {
			gen = e.LatencyS
		}
		r.TokPerSec = float64(e.CompletionTokens) / gen
	}
	r.CostINR = runner.CostINR(runner.CloudConfig{InputUSDPer1M: e.InputUSDPer1M, OutputUSDPer1M: e.OutputUSDPer1M, INRPerUSD: e.INRPerUSD}, r.PromptTokens, r.CompletionTokens)
	r.CostINRPer10k = r.CostINR * 10000
	sc := benchmark.Score(uc, e.Output)
	r.Score, r.Quality = &sc, sc.Total
	return r, nil
}

func (a *App) hCloudManual(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ManualEntry
		Entries []ManualEntry `json:"entries"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	entries := in.Entries
	if len(entries) == 0 {
		entries = []ManualEntry{in.ManualEntry}
	}
	runID := "manual-" + time.Now().Format("20060102-150405")
	saved := []benchmark.Result{}
	errs := []string{}
	for _, e := range entries {
		res, err := a.manualResult(e)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		res.RunID = runID
		s, err := a.store.Add(res)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		saved = append(saved, s)
	}
	code := 200
	if len(saved) == 0 {
		code = 400
	}
	writeJSON(w, code, map[string]any{"saved": saved, "errors": errs})
}

func (a *App) hScore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UseCaseID string `json:"use_case_id"`
		Output    string `json:"output"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	uc, ok := a.ucByID[in.UseCaseID]
	if !ok {
		writeErr(w, 404, "unknown use case")
		return
	}
	writeJSON(w, 200, benchmark.Score(uc, in.Output))
}

// ---------------------------------------------------------------- results & exports

func (a *App) hResults(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out := []benchmark.Result{}
	for _, x := range a.store.List() {
		if v := q.Get("source"); v != "" && x.Source != v {
			continue
		}
		if v := q.Get("model"); v != "" && x.Model != v {
			continue
		}
		if v := q.Get("mode"); v != "" && x.Mode != v {
			continue
		}
		if v := q.Get("use_case"); v != "" && x.UseCaseID != v {
			continue
		}
		out = append(out, x)
	}
	writeJSON(w, 200, map[string]any{"count": len(out), "results": out})
}

func (a *App) hResultGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, x := range a.store.List() {
		if x.ID == id {
			writeJSON(w, 200, x)
			return
		}
	}
	writeErr(w, 404, "not found")
}

func (a *App) hResultDelete(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"deleted": a.store.Delete(r.PathValue("id"))})
}

func (a *App) hResultsClear(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string `json:"source"`
	}
	_ = readJSON(r, &in)
	writeJSON(w, 200, map[string]any{"deleted": a.store.Clear(in.Source)})
}

func (a *App) hExportCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=results_raw.csv")
	_ = a.store.WriteCSV(w)
}

func (a *App) hExportSummary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Disposition", "attachment; filename=results_summary.json")
	writeJSON(w, 200, a.store.Summarize())
}

func (a *App) hExportBundle(w http.ResponseWriter, r *http.Request) {
	ucs := []map[string]any{}
	for _, u := range a.ucs {
		ucs = append(ucs, map[string]any{"id": u.ID, "title": u.Title, "sector": u.Sector, "category": u.Category, "expected_spec_benefit": u.ExpectedSpecBenefit})
	}
	w.Header().Set("Content-Disposition", "attachment; filename=benchmark_bundle_"+time.Now().Format("20060102-150405")+".json")
	writeJSON(w, 200, map[string]any{
		"app":          brand.Name,
		"version":      a.opt.Version,
		"generated_at": time.Now(),
		"project": map[string]any{
			"title":      "Zero Cloud Speculative Decoding: Affordable Private AI for Indian MSMEs",
			"author":     "Naveen P S",
			"enrollment": "A22632825000120",
			"programme":  "M.Sc. in Data Science, Amity University Jaipur (Minor Project)",
		},
		"hardware":  a.hardwareInfo(false),
		"engine":    a.stateSnapshot()["engine"],
		"use_cases": ucs,
		"summary":   a.store.Summarize(),
		"results":   a.store.List(),
	})
}
