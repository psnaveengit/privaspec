// Package runner manages the local llama-server process and talks to any
// OpenAI-compatible chat endpoint (local llama.cpp or cloud providers).
// Copyright (c) 2026 Naveen P S. MIT License.
package runner

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Decoding modes benchmarked by the app.
const (
	ModeVanilla = "vanilla" // plain autoregressive decoding
	ModeMTP     = "mtp"     // --spec-type draft-mtp (Qwen4 / Qwen3.5 native Multi-Token Prediction heads)
	ModeNgram   = "ngram"   // --spec-type ngram-simple (prompt-lookup, draftless)
	ModeDraft   = "draft"   // -md <small model> --spec-type draft-simple
)

// ModeLabel is a human label for charts and tables.
func ModeLabel(m string) string {
	switch m {
	case ModeVanilla:
		return "Vanilla"
	case ModeMTP:
		return "MTP Speculative"
	case ModeNgram:
		return "Prompt-Lookup Speculative"
	case ModeDraft:
		return "Draft-Model Speculative"
	case "current":
		return "Current server"
	}
	return m
}

// ServerConfig is everything needed to launch llama-server.
type ServerConfig struct {
	ServerPath     string `json:"server_path"`
	ModelID        string `json:"model_id"`
	ModelName      string `json:"model_name"`
	ModelPath      string `json:"model_path"`
	HFSpec         string `json:"hf_spec"`
	UseHF          bool   `json:"use_hf"`
	Mode           string `json:"mode"`
	NGL            int    `json:"ngl"`
	TensorSplit    string `json:"tensor_split"`
	CtxSize        int    `json:"ctx_size"`
	FlashAttn      bool   `json:"flash_attn"`
	KVQ8           bool   `json:"kv_q8"`
	NoMmproj       bool   `json:"no_mmproj"`
	ThinkingOff    bool   `json:"thinking_off"`
	DraftModelID   string `json:"draft_model_id"`
	DraftModelPath string `json:"draft_model_path"`
	MTPSidecarPath string `json:"mtp_sidecar_path"`
	SpecDraftNMax  int    `json:"spec_draft_n_max"`
	Threads        int    `json:"threads"`
	Port           int    `json:"port"`
	ExtraArgs      string `json:"extra_args"`
}

// Normalize fills defaults.
func (c *ServerConfig) Normalize() {
	if c.Mode == "" {
		c.Mode = ModeVanilla
	}
	if c.CtxSize <= 0 {
		c.CtxSize = 8192
	}
	if c.Port <= 0 {
		c.Port = 8081
	}
	if c.SpecDraftNMax <= 0 {
		switch c.Mode {
		case ModeMTP:
			c.SpecDraftNMax = 3
		case ModeNgram:
			c.SpecDraftNMax = 16
		case ModeDraft:
			c.SpecDraftNMax = 8
		}
	}
}

// BuildArgs converts a config into llama-server CLI flags.
func BuildArgs(c ServerConfig) ([]string, error) {
	c.Normalize()
	a := []string{}
	if c.UseHF {
		if c.HFSpec == "" {
			return nil, fmt.Errorf("no Hugging Face spec set for -hf mode")
		}
		a = append(a, "-hf", c.HFSpec)
	} else {
		if c.ModelPath == "" {
			return nil, fmt.Errorf("model is not downloaded yet - download it or enable -hf mode")
		}
		a = append(a, "-m", c.ModelPath)
	}
	a = append(a, "--host", "127.0.0.1", "--port", strconv.Itoa(c.Port), "-c", strconv.Itoa(c.CtxSize), "-np", "1", "--jinja")
	a = append(a, "-ngl", strconv.Itoa(c.NGL))
	if strings.TrimSpace(c.TensorSplit) != "" {
		a = append(a, "--tensor-split", strings.ReplaceAll(c.TensorSplit, " ", ""))
	}
	if c.FlashAttn {
		a = append(a, "-fa", "on")
	}
	if c.KVQ8 {
		a = append(a, "-ctk", "q8_0", "-ctv", "q8_0")
	}
	if c.NoMmproj {
		a = append(a, "--no-mmproj")
	}
	if c.ThinkingOff {
		a = append(a, "--reasoning", "off")
	}
	if c.Threads > 0 {
		a = append(a, "-t", strconv.Itoa(c.Threads))
	}
	n := strconv.Itoa(c.SpecDraftNMax)
	switch c.Mode {
	case ModeVanilla, "":
	case ModeMTP:
		a = append(a, "--spec-type", "draft-mtp", "--spec-draft-n-max", n)
		if c.MTPSidecarPath != "" {
			a = append(a, "-md", c.MTPSidecarPath)
		}
	case ModeNgram:
		a = append(a, "--spec-type", "ngram-simple", "--spec-draft-n-max", n)
	case ModeDraft:
		if c.DraftModelPath == "" {
			return nil, fmt.Errorf("draft-model mode needs a downloaded draft model")
		}
		a = append(a, "-md", c.DraftModelPath, "--spec-type", "draft-simple", "--spec-draft-n-max", n, "-ngld", strconv.Itoa(c.NGL))
	default:
		return nil, fmt.Errorf("unknown mode %q", c.Mode)
	}
	if strings.TrimSpace(c.ExtraArgs) != "" {
		a = append(a, strings.Fields(c.ExtraArgs)...)
	}
	return a, nil
}

// CommandLine renders args for display / logs.
func CommandLine(path string, args []string) string {
	q := []string{filepath.Base(path)}
	for _, s := range args {
		if strings.ContainsAny(s, " \t") {
			s = "\"" + s + "\""
		}
		q = append(q, s)
	}
	return strings.Join(q, " ")
}

// Status of the managed server.
type Status struct {
	State     string       `json:"state"` // stopped | starting | running | error
	Port      int          `json:"port"`
	PID       int          `json:"pid"`
	Mode      string       `json:"mode"`
	ModeLabel string       `json:"mode_label"`
	Model     string       `json:"model"`
	Command   string       `json:"command"`
	Error     string       `json:"error,omitempty"`
	StartedAt time.Time    `json:"started_at"`
	LogLines  int          `json:"log_lines"`
	Config    ServerConfig `json:"config"`
}

// Server supervises one llama-server child process.
type Server struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	cfg     ServerConfig
	args    []string
	state   string
	err     string
	started time.Time
	logs    []string
	logBase int // index of logs[0] in the global log stream
	exited  chan struct{}
}

// NewServer returns an idle supervisor.
func NewServer() *Server { return &Server{state: "stopped"} }

const maxLogLines = 3000

func (s *Server) appendLog(line string) {
	s.mu.Lock()
	s.logs = append(s.logs, line)
	if len(s.logs) > maxLogLines {
		drop := len(s.logs) - maxLogLines
		s.logs = s.logs[drop:]
		s.logBase += drop
	}
	if s.state == "starting" && (strings.Contains(line, "server is listening") || strings.Contains(line, "all slots are idle")) {
		s.state = "running"
	}
	s.mu.Unlock()
}

// Logs returns log lines with global index >= since, plus the next index.
func (s *Server) Logs(since int) ([]string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := since - s.logBase
	if start < 0 {
		start = 0
	}
	if start > len(s.logs) {
		start = len(s.logs)
	}
	out := append([]string(nil), s.logs[start:]...)
	return out, s.logBase + len(s.logs)
}

// SameConfig reports whether a running server already matches cfg.
func (s *Server) SameConfig(cfg ServerConfig) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != "running" && s.state != "starting" {
		return false
	}
	a, err := BuildArgs(cfg)
	if err != nil {
		return false
	}
	return cfg.ServerPath == s.cfg.ServerPath && strings.Join(a, "\x00") == strings.Join(s.args, "\x00")
}

// Start launches llama-server (stopping any previous instance).
func (s *Server) Start(cfg ServerConfig) error {
	cfg.Normalize()
	if cfg.ServerPath == "" {
		return fmt.Errorf("llama-server path not set - download llama.cpp in Step 1 or browse to llama-server")
	}
	if _, err := os.Stat(cfg.ServerPath); err != nil {
		return fmt.Errorf("llama-server not found at %s", cfg.ServerPath)
	}
	args, err := BuildArgs(cfg)
	if err != nil {
		return err
	}
	s.Stop()
	cmd := exec.Command(cfg.ServerPath, args...)
	cmd.Dir = filepath.Dir(cfg.ServerPath)
	env := os.Environ()
	if runtime.GOOS == "linux" {
		env = append(env, "LD_LIBRARY_PATH="+filepath.Dir(cfg.ServerPath)+":"+os.Getenv("LD_LIBRARY_PATH"))
	}
	cmd.Env = env
	prepareCmd(cmd)
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start llama-server: %w", err)
	}
	exited := make(chan struct{})
	s.mu.Lock()
	s.cmd, s.cfg, s.args, s.state, s.err, s.started, s.exited = cmd, cfg, args, "starting", "", time.Now(), exited
	s.mu.Unlock()
	s.appendLog("$ " + CommandLine(cfg.ServerPath, args))
	pump := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			s.appendLog(sc.Text())
		}
	}
	go pump(stdout)
	go pump(stderr)
	go func() {
		werr := cmd.Wait()
		s.mu.Lock()
		if s.cmd == cmd {
			if s.state == "stopping" || werr == nil {
				s.state = "stopped"
			} else {
				s.state = "error"
				s.err = "llama-server exited: " + werr.Error() + " (see logs)"
			}
			s.cmd = nil
		}
		s.mu.Unlock()
		close(exited)
	}()
	return nil
}

// WaitReady polls /health until the model is loaded.
func (s *Server) WaitReady(ctx context.Context) error {
	client := &http.Client{Timeout: 3 * time.Second}
	for {
		s.mu.Lock()
		st, port, errMsg := s.state, s.cfg.Port, s.err
		s.mu.Unlock()
		if st == "error" || st == "stopped" {
			if errMsg == "" {
				errMsg = "llama-server stopped"
			}
			return fmt.Errorf("%s", errMsg)
		}
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/health", port))
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				s.mu.Lock()
				if s.state == "starting" {
					s.state = "running"
				}
				s.mu.Unlock()
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("timed out waiting for llama-server to load the model")
		case <-time.After(700 * time.Millisecond):
		}
	}
}

// Stop terminates the process (graceful, then forced).
func (s *Server) Stop() {
	s.mu.Lock()
	cmd, exited := s.cmd, s.exited
	if cmd != nil {
		s.state = "stopping"
	}
	s.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	if runtime.GOOS == "windows" {
		_ = cmd.Process.Kill()
	} else {
		_ = cmd.Process.Signal(os.Interrupt)
	}
	select {
	case <-exited:
	case <-time.After(8 * time.Second):
		_ = cmd.Process.Kill()
		<-exited
	}
	s.appendLog("[studio] llama-server stopped")
}

// BaseURL is the OpenAI-compatible endpoint of the managed server.
func (s *Server) BaseURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("http://127.0.0.1:%d/v1", s.cfg.Port)
}

// Status snapshot.
func (s *Server) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{State: s.state, Port: s.cfg.Port, Mode: s.cfg.Mode, ModeLabel: ModeLabel(s.cfg.Mode), Model: s.cfg.ModelName, Error: s.err, StartedAt: s.started, LogLines: s.logBase + len(s.logs), Config: s.cfg}
	if s.cmd != nil && s.cmd.Process != nil {
		st.PID = s.cmd.Process.Pid
	}
	if len(s.args) > 0 {
		st.Command = CommandLine(s.cfg.ServerPath, s.args)
	}
	return st
}

// Version runs "llama-server --version" (best effort).
func Version(path string) string {
	if path == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Dir = filepath.Dir(path)
	if runtime.GOOS == "linux" {
		cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+filepath.Dir(path))
	}
	prepareCmd(cmd)
	out, _ := cmd.CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "version:") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}
