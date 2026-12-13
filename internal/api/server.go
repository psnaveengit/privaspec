// Package api wires the HTTP JSON/SSE API used by the embedded web GUI.
// Copyright (c) 2026 Naveen P S. MIT License.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/psnaveengit/privaspec/internal/benchmark"
	"github.com/psnaveengit/privaspec/internal/downloader"
	"github.com/psnaveengit/privaspec/internal/hardware"
	"github.com/psnaveengit/privaspec/internal/models"
	"github.com/psnaveengit/privaspec/internal/runner"
)

// Options configures the App.
type Options struct {
	DataDir      string
	Version      string
	WebFS        fs.FS
	UseCasesJSON []byte
}

// Settings persisted to settings.json (never contains API keys).
type Settings struct {
	ServerPath string              `json:"server_path"`
	LastConfig runner.ServerConfig `json:"last_config"`
}

// App holds all state.
type App struct {
	opt       Options
	ucs       []benchmark.UseCase
	ucByID    map[string]benchmark.UseCase
	catalog   *models.Catalog
	dl        *downloader.Manager
	srv       *runner.Server
	store     *benchmark.Store
	local     *http.Client
	cloudHTTP *http.Client

	mu           sync.Mutex
	settings     Settings
	settingsPath string
	engineVer    string
	busy         string

	hwMu sync.Mutex
	hw   hardware.Info
	hwAt time.Time

	relMu  sync.Mutex
	rels   []downloader.ResolvedVariant
	relAt  time.Time
	relErr string

	bench       BenchState
	benchCancel context.CancelFunc
	benchPaused bool

	cloud       CloudState
	cloudCancel context.CancelFunc
}

// New creates the App and loads use cases, settings and results.
func New(opt Options) (*App, error) {
	ucs, err := benchmark.LoadUseCases(opt.UseCasesJSON)
	if err != nil {
		return nil, err
	}
	store, err := benchmark.NewStore(filepath.Join(opt.DataDir, "results"))
	if err != nil {
		return nil, err
	}
	a := &App{opt: opt, ucs: ucs, ucByID: map[string]benchmark.UseCase{}, catalog: models.NewCatalog(opt.DataDir), dl: downloader.New(),
		srv: runner.NewServer(), store: store, local: &http.Client{Timeout: 30 * time.Minute}, cloudHTTP: runner.NewCloudClient(),
		settingsPath: filepath.Join(opt.DataDir, "settings.json")}
	for _, u := range ucs {
		a.ucByID[u.ID] = u
	}
	if b, err := os.ReadFile(a.settingsPath); err == nil {
		_ = json.Unmarshal(b, &a.settings)
	}
	if a.settings.ServerPath == "" { // auto-detect an engine already extracted in ./bin
		a.settings.ServerPath = downloader.FindServer(filepath.Join(opt.DataDir, "bin"))
	}
	go func() {
		v := runner.Version(a.serverPath())
		a.mu.Lock()
		a.engineVer = v
		a.mu.Unlock()
		a.hardwareInfo(true)
	}()
	return a, nil
}

// Shutdown stops background work and the llama-server child process.
func (a *App) Shutdown() {
	a.mu.Lock()
	if a.benchCancel != nil {
		a.benchCancel()
	}
	if a.cloudCancel != nil {
		a.cloudCancel()
	}
	a.mu.Unlock()
	a.srv.Stop()
}

func (a *App) serverPath() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings.ServerPath
}

func (a *App) saveSettings() {
	a.mu.Lock()
	b, _ := json.MarshalIndent(a.settings, "", "  ")
	a.mu.Unlock()
	_ = os.WriteFile(a.settingsPath, b, 0o644)
}

func (a *App) acquire(name string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy != "" {
		return false
	}
	a.busy = name
	return true
}

func (a *App) release() {
	a.mu.Lock()
	a.busy = ""
	a.mu.Unlock()
}

func (a *App) hardwareInfo(refresh bool) hardware.Info {
	a.hwMu.Lock()
	defer a.hwMu.Unlock()
	if refresh || a.hwAt.IsZero() || time.Since(a.hwAt) > 60*time.Second {
		a.hw = hardware.Detect()
		a.hwAt = time.Now()
	}
	return a.hw
}

// ---------------------------------------------------------------- HTTP plumbing

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16<<20))
	return dec.Decode(v)
}

// guard blocks cross-site requests: JSON content type for writes and a local Origin.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" && !(strings.HasPrefix(o, "http://127.0.0.1") || strings.HasPrefix(o, "http://localhost")) {
			writeErr(w, http.StatusForbidden, "cross-origin request blocked")
			return
		}
		if (r.Method == http.MethodPost || r.Method == http.MethodDelete) && strings.HasPrefix(r.URL.Path, "/api/") && r.Method == http.MethodPost {
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				writeErr(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Handler returns the full router.
func (a *App) Handler() http.Handler {
	m := http.NewServeMux()
	static := http.FileServer(http.FS(a.opt.WebFS))
	m.Handle("GET /", static)

	m.HandleFunc("GET /api/state", a.hState)
	m.HandleFunc("GET /api/events", a.hEvents)
	m.HandleFunc("GET /api/hardware", a.hHardware)
	m.HandleFunc("GET /api/gpu", a.hGPU)
	m.HandleFunc("GET /api/catalog", a.hCatalog)
	m.HandleFunc("GET /api/usecases", a.hUseCases)

	m.HandleFunc("GET /api/engine", a.hEngine)
	m.HandleFunc("POST /api/engine/download", a.hEngineDownload)
	m.HandleFunc("POST /api/engine/path", a.hEnginePath)

	m.HandleFunc("POST /api/models/download", a.hModelDownload)
	m.HandleFunc("POST /api/models/custom", a.hModelCustom)
	m.HandleFunc("POST /api/models/custom/delete", a.hModelCustomDelete)
	m.HandleFunc("GET /api/models/local", a.hModelsLocal)
	m.HandleFunc("GET /api/downloads", a.hDownloads)
	m.HandleFunc("POST /api/downloads/cancel", a.hDownloadCancel)

	m.HandleFunc("POST /api/server/start", a.hServerStart)
	m.HandleFunc("POST /api/server/stop", a.hServerStop)
	m.HandleFunc("GET /api/server/status", a.hServerStatus)
	m.HandleFunc("GET /api/server/logs", a.hServerLogs)
	m.HandleFunc("POST /api/server/preview", a.hServerPreview)

	m.HandleFunc("POST /api/playground/run", a.hPlayground)
	m.HandleFunc("POST /api/benchmark/start", a.hBenchStart)
	m.HandleFunc("POST /api/benchmark/stop", a.hBenchStop)
	m.HandleFunc("POST /api/benchmark/pause", a.hBenchPause)
	m.HandleFunc("POST /api/benchmark/resume", a.hBenchResume)

	m.HandleFunc("POST /api/cloud/test", a.hCloudTest)
	m.HandleFunc("POST /api/cloud/run", a.hCloudRun)
	m.HandleFunc("POST /api/cloud/stop", a.hCloudStop)
	m.HandleFunc("POST /api/cloud/manual", a.hCloudManual)
	m.HandleFunc("POST /api/score", a.hScore)

	m.HandleFunc("GET /api/results", a.hResults)
	m.HandleFunc("GET /api/results/{id}", a.hResultGet)
	m.HandleFunc("DELETE /api/results/{id}", a.hResultDelete)
	m.HandleFunc("POST /api/results/clear", a.hResultsClear)
	m.HandleFunc("GET /api/export/csv", a.hExportCSV)
	m.HandleFunc("GET /api/export/summary", a.hExportSummary)
	m.HandleFunc("GET /api/export/bundle", a.hExportBundle)
	return guard(m)
}

// ---------------------------------------------------------------- state

func (a *App) stateSnapshot() map[string]any {
	a.mu.Lock()
	bench, cloud, busy := a.bench, a.cloud, a.busy
	paused := a.benchPaused
	sp, ver := a.settings.ServerPath, a.engineVer
	a.mu.Unlock()
	bench.Paused = paused
	_, statErr := os.Stat(sp)
	return map[string]any{
		"version":       a.opt.Version,
		"time":          time.Now(),
		"server":        a.srv.Status(),
		"downloads":     a.dl.Snapshot(),
		"bench":         bench,
		"cloud":         cloud,
		"busy":          busy,
		"engine":        map[string]any{"server_path": sp, "exists": sp != "" && statErr == nil, "version": ver},
		"results_count": len(a.store.List()),
		"data_dir":      a.opt.DataDir,
	}
}

func (a *App) hState(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, a.stateSnapshot()) }

// hEvents streams the state once per second (Server-Sent Events).
func (a *App) hEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		b, _ := json.Marshal(a.stateSnapshot())
		fmt.Fprintf(w, "event: state\ndata: %s\n\n", b)
		fl.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
	}
}

func (a *App) hHardware(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.hardwareInfo(r.URL.Query().Get("refresh") == "1"))
}

func (a *App) hGPU(w http.ResponseWriter, r *http.Request) {
	g, err := hardware.QueryGPUs()
	resp := map[string]any{"gpus": g}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, 200, resp)
}

// ModeInfo documents each decoding mode and the exact llama-server flags.
type ModeInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Flags string `json:"flags"`
	Note  string `json:"note"`
}

var modeInfos = []ModeInfo{
	{ID: runner.ModeVanilla, Label: "Vanilla", Flags: "(no --spec-type)", Note: "Standard autoregressive decoding - the baseline."},
	{ID: runner.ModeMTP, Label: "MTP Speculative (Qwen4)", Flags: "--spec-type draft-mtp --spec-draft-n-max 3", Note: "Native Multi-Token Prediction head drafts 3 tokens per step; target verifies in one pass (lossless)."},
	{ID: runner.ModeNgram, Label: "Prompt-Lookup Speculative", Flags: "--spec-type ngram-simple --spec-draft-n-max 16", Note: "Draftless: copies n-grams already present in the prompt/history - ideal for extraction & reconciliation."},
	{ID: runner.ModeDraft, Label: "Draft Model Speculative", Flags: "-md <draft.gguf> --spec-type draft-simple --spec-draft-n-max 8", Note: "Classic small-model drafting (e.g. Qwen3.5-0.8B -> 9B, Qwen3.5-4B draft -> Qwen3.8-27B)."},
}

func (a *App) hCatalog(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{
		"verified_on":   models.VerifiedOn,
		"models":        a.catalog.List(),
		"cloud_presets": runner.Presets,
		"modes":         modeInfos,
		"models_dir":    a.catalog.ModelsDir(),
	})
}

func (a *App) hUseCases(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"count": len(a.ucs), "use_cases": a.ucs})
}

// ---------------------------------------------------------------- engine

func (a *App) releases(force bool) ([]downloader.ResolvedVariant, string) {
	a.relMu.Lock()
	defer a.relMu.Unlock()
	if !force && a.rels != nil && time.Since(a.relAt) < 15*time.Minute {
		return a.rels, a.relErr
	}
	rels, err := downloader.FetchReleases(context.Background(), &http.Client{Timeout: 30 * time.Second})
	if err != nil {
		a.relErr = err.Error()
		if a.rels == nil {
			return downloader.Resolve(nil), a.relErr
		}
		return a.rels, a.relErr
	}
	a.rels, a.relAt, a.relErr = downloader.Resolve(rels), time.Now(), ""
	return a.rels, ""
}

func (a *App) hEngine(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	resp := map[string]any{"server_path": a.serverPath(), "os": runtime.GOOS, "recommended": a.hardwareInfo(false).RecommendedEngine}
	sp := a.serverPath()
	_, err := os.Stat(sp)
	resp["exists"] = sp != "" && err == nil
	a.mu.Lock()
	resp["version"] = a.engineVer
	a.mu.Unlock()
	if q.Get("releases") == "1" {
		v, e := a.releases(q.Get("refresh") == "1")
		resp["variants"] = v
		if e != "" {
			resp["release_error"] = e
		}
	}
	writeJSON(w, 200, resp)
}

func (a *App) hEngineDownload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Variant string `json:"variant"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if j := a.dl.ActiveFor("engine:" + in.Variant); j != nil {
		writeJSON(w, 200, j)
		return
	}
	vars, relErr := a.releases(false)
	var rv *downloader.ResolvedVariant
	for i := range vars {
		if vars[i].ID == in.Variant {
			rv = &vars[i]
		}
	}
	if rv == nil || rv.Missing {
		msg := "variant not found in recent llama.cpp releases"
		if relErr != "" {
			msg += ": " + relErr
		}
		writeErr(w, 404, msg)
		return
	}
	dlDir := filepath.Join(a.opt.DataDir, "bin", "_downloads")
	dest := filepath.Join(a.opt.DataDir, "bin", "llama-"+rv.Tag+"-"+rv.ID)
	items := []downloader.Item{}
	for _, as := range rv.Assets {
		items = append(items, downloader.Item{URL: as.URL, Dest: filepath.Join(dlDir, as.Name), Size: as.Size, Name: as.Name})
	}
	job := a.dl.Start("engine", "llama.cpp "+rv.Tag+" · "+rv.Label, "engine:"+rv.ID, items, func(ctx context.Context, j *downloader.Job) (string, error) {
		for _, it := range items {
			if err := downloader.Extract(it.Dest, dest); err != nil {
				return "", err
			}
		}
		p := downloader.FindServer(dest)
		if p == "" {
			return "", fmt.Errorf("llama-server not found in extracted archive")
		}
		_ = os.Chmod(p, 0o755)
		for _, it := range items {
			_ = os.Remove(it.Dest) // archives no longer needed
		}
		a.mu.Lock()
		a.settings.ServerPath = p
		a.mu.Unlock()
		a.saveSettings()
		v := runner.Version(p)
		a.mu.Lock()
		a.engineVer = v
		a.mu.Unlock()
		return p, nil
	})
	writeJSON(w, 200, job)
}

func (a *App) hEnginePath(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	p := strings.Trim(strings.TrimSpace(in.Path), "\"")
	st, err := os.Stat(p)
	if err != nil {
		writeErr(w, 404, "path not found: "+p)
		return
	}
	if st.IsDir() {
		p = downloader.FindServer(p)
		if p == "" {
			writeErr(w, 404, "no llama-server executable inside that folder")
			return
		}
	}
	a.mu.Lock()
	a.settings.ServerPath = p
	a.mu.Unlock()
	a.saveSettings()
	v := runner.Version(p)
	a.mu.Lock()
	a.engineVer = v
	a.mu.Unlock()
	writeJSON(w, 200, map[string]any{"server_path": p, "version": v})
}

// ---------------------------------------------------------------- models

func (a *App) hModelDownload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID         string `json:"id"`
		IncludeMTP bool   `json:"include_mtp"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	e, ok := a.catalog.Get(in.ID)
	if !ok {
		writeErr(w, 404, "unknown model "+in.ID)
		return
	}
	if len(e.Files) == 0 {
		writeErr(w, 400, "this entry has no direct files (local path or -hf launch only)")
		return
	}
	if j := a.dl.ActiveFor("model:" + e.ID); j != nil {
		writeJSON(w, 200, j)
		return
	}
	items := []downloader.Item{}
	for _, f := range e.Files {
		items = append(items, downloader.Item{URL: f.URL, Dest: a.catalog.LocalFile(e.Repo, f.Path), Size: f.SizeBytes, Name: filepath.Base(f.Path)})
	}
	if in.IncludeMTP && e.MTPSidecar != nil {
		s := e.MTPSidecar
		items = append(items, downloader.Item{URL: s.URL, Dest: a.catalog.LocalFile(e.Repo, s.Path), Size: s.SizeBytes, Name: filepath.Base(s.Path)})
	}
	writeJSON(w, 200, a.dl.Start("model", e.Name, "model:"+e.ID, items, nil))
}

func (a *App) hModelCustom(w http.ResponseWriter, r *http.Request) {
	var in models.CustomInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	e, err := a.catalog.AddCustom(in)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, e)
}

func (a *App) hModelCustomDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := a.catalog.RemoveCustom(in.ID); err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *App) hModelsLocal(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"models_dir": a.catalog.ModelsDir(), "files": a.catalog.LocalGGUFs()})
}

func (a *App) hDownloads(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, a.dl.Snapshot()) }

func (a *App) hDownloadCancel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": a.dl.Cancel(in.ID)})
}

// ---------------------------------------------------------------- server

// resolveConfig fills paths from the catalog for a model ID + mode.
func (a *App) resolveConfig(cfg runner.ServerConfig) (runner.ServerConfig, []string, error) {
	warn := []string{}
	if cfg.ServerPath == "" {
		cfg.ServerPath = a.serverPath()
	}
	if cfg.ModelID != "" {
		e, ok := a.catalog.Get(cfg.ModelID)
		if !ok {
			return cfg, warn, fmt.Errorf("unknown model %s", cfg.ModelID)
		}
		cfg.ModelName = e.Name
		cfg.HFSpec = e.HFSpec
		if !cfg.UseHF {
			if e.Installed {
				cfg.ModelPath = e.ModelPath
			} else if len(e.Files) == 0 && e.HFSpec != "" {
				cfg.UseHF = true
			} else {
				return cfg, warn, fmt.Errorf("%s is not downloaded yet - click Download or enable '-hf direct launch'", e.Name)
			}
		}
		if cfg.Mode == runner.ModeMTP {
			if !e.SupportsMTP {
				warn = append(warn, e.Name+" has no known MTP head - llama.cpp may refuse draft-mtp.")
			}
			if e.MTPSidecar != nil && !e.MTPBuiltIn {
				if e.MTPSidecar.Present {
					cfg.MTPSidecarPath = a.catalog.LocalFile(e.Repo, e.MTPSidecar.Path)
				} else {
					warn = append(warn, "MTP sidecar "+e.MTPSidecar.Path+" not downloaded - starting without -md (download it from the model card if MTP fails).")
				}
			}
		}
	} else if cfg.ModelPath == "" && cfg.HFSpec == "" {
		return cfg, warn, fmt.Errorf("pick a model first")
	}
	if cfg.ModelName == "" {
		cfg.ModelName = filepath.Base(cfg.ModelPath)
		if cfg.UseHF {
			cfg.ModelName = cfg.HFSpec
		}
	}
	if cfg.Mode == runner.ModeDraft {
		if cfg.DraftModelID == "" && cfg.DraftModelPath == "" {
			return cfg, warn, fmt.Errorf("draft-model mode: choose a draft model")
		}
		if cfg.DraftModelID != "" {
			d, ok := a.catalog.Get(cfg.DraftModelID)
			if !ok || !d.Installed {
				return cfg, warn, fmt.Errorf("draft model %s is not downloaded", cfg.DraftModelID)
			}
			cfg.DraftModelPath = d.ModelPath
		}
	}
	if cfg.Mode != runner.ModeMTP {
		cfg.MTPSidecarPath = ""
	}
	return cfg, warn, nil
}

func (a *App) hServerStart(w http.ResponseWriter, r *http.Request) {
	var in runner.ServerConfig
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	a.mu.Lock()
	busy := a.busy
	a.mu.Unlock()
	if busy != "" {
		writeErr(w, 409, "busy: "+busy+" is running")
		return
	}
	cfg, warn, err := a.resolveConfig(in)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if err := a.srv.Start(cfg); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	a.mu.Lock()
	a.settings.LastConfig = in
	a.mu.Unlock()
	a.saveSettings()
	writeJSON(w, 200, map[string]any{"status": a.srv.Status(), "warnings": warn})
}

func (a *App) hServerPreview(w http.ResponseWriter, r *http.Request) {
	var in runner.ServerConfig
	if err := readJSON(r, &in); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	cfg, warn, err := a.resolveConfig(in)
	if err != nil {
		writeJSON(w, 200, map[string]any{"error": err.Error()})
		return
	}
	args, err := runner.BuildArgs(cfg)
	if err != nil {
		writeJSON(w, 200, map[string]any{"error": err.Error()})
		return
	}
	sp := cfg.ServerPath
	if sp == "" {
		sp = "llama-server"
	}
	writeJSON(w, 200, map[string]any{"command": runner.CommandLine(sp, args), "warnings": warn})
}

func (a *App) hServerStop(w http.ResponseWriter, r *http.Request) {
	a.srv.Stop()
	writeJSON(w, 200, a.srv.Status())
}

func (a *App) hServerStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.srv.Status())
}

func (a *App) hServerLogs(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	lines, next := a.srv.Logs(since)
	writeJSON(w, 200, map[string]any{"lines": lines, "next": next})
}
