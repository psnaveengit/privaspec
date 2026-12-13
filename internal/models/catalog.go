// Package models holds the curated GGUF model catalog (verified against the live
// Hugging Face API on 13-Dec-2026) plus user-added custom models.
// Copyright (c) 2026 Naveen P S. MIT License.
//
// Model weights are NEVER bundled: they are downloaded at runtime from
// Hugging Face into ./models/ and keep their own licenses (Apache-2.0 for Qwen).
package models

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// VerifiedOn records when repo IDs, filenames and sizes were checked live.
const VerifiedOn = "2026-12-13"

// File is one downloadable file inside a Hugging Face repo.
type File struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	Role      string `json:"role"` // model | split | ple | mtp
	URL       string `json:"url"`
	Present   bool   `json:"present"`
}

// Entry is one model card in the GUI.
type Entry struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Family      string  `json:"family"`
	Repo        string  `json:"repo"`
	Quant       string  `json:"quant"`
	HFSpec      string  `json:"hf_spec"`
	License     string  `json:"license"`
	DiskBytes   int64   `json:"disk_bytes"`
	VRAMGB      float64 `json:"vram_gb"`
	MaxCtx      string  `json:"max_ctx"`
	Fit         string  `json:"fit"`
	FitClass    string  `json:"fit_class"`
	SupportsMTP bool    `json:"supports_mtp"`
	MTPBuiltIn  bool    `json:"mtp_builtin"`
	Default     bool    `json:"default"`
	DraftOnly   bool    `json:"draft_only"`
	Custom      bool    `json:"custom"`
	LocalPath   string  `json:"local_path,omitempty"`
	Files       []File  `json:"files"`
	MTPSidecar  *File   `json:"mtp_sidecar,omitempty"`
	Notes       string  `json:"notes"`
	Installed   bool    `json:"installed"`
	ModelPath   string  `json:"model_path,omitempty"`
	RepoURL     string  `json:"repo_url"`
	VerifiedOn  string  `json:"verified_on"`
}

var builtin = []Entry{
	{
		ID: "qwen4-35b-a3b-quasar-q4km", Name: "Qwen4-35B-A3B · QUASAR Q4_K_M", Family: "Qwen4 (MoE 35B, 3B active)",
		Repo: "QUASAR-QAT/Qwen4-35B-A3B-GGUF", Quant: "Q4_K_M", HFSpec: "QUASAR-QAT/Qwen4-35B-A3B-GGUF:Q4_K_M",
		License: "Apache-2.0", DiskBytes: 33059904736, VRAMGB: 20.6, MaxCtx: "8K",
		Fit: "Fits 24 GB Dual 3060 (tight)", FitClass: "fit-tight", SupportsMTP: true, MTPBuiltIn: true, Default: true, DraftOnly: false,
		Files: []File{
			{Path: "Qwen4-35B-A3B-QUASAR-Q4_K_M-00001-of-00002.gguf", SizeBytes: 21539643680, Role: "model"},
			{Path: "Qwen4-35B-A3B-QUASAR-Q4_K_M-00002-of-00002.gguf", SizeBytes: 11520261056, Role: "ple"},
		},
		MTPSidecar: nil,
		Notes:      "Headline Zero-Cloud model. Main weights 21.54 GB (~20.6 GB VRAM) + 11.52 GB n-gram PLE split that stays on SSD (0 GB VRAM). MTP head built in: --spec-type draft-mtp --spec-draft-n-max 3. Keep context at 8K or lower on 2x12 GB.",
	},
	{
		ID: "qwen4-35b-a3b-quasar-q2kxl", Name: "Qwen4-35B-A3B · QUASAR Q2_K_XL", Family: "Qwen4 (MoE 35B, 3B active)",
		Repo: "QUASAR-QAT/Qwen4-35B-A3B-GGUF", Quant: "Q2_K_XL", HFSpec: "QUASAR-QAT/Qwen4-35B-A3B-GGUF:Q2_K_XL",
		License: "Apache-2.0", DiskBytes: 25516956896, VRAMGB: 13.2, MaxCtx: "16K+",
		Fit: "Fits 24 GB Dual 3060 (roomy) · 16 GB GPU", FitClass: "fit-ok", SupportsMTP: true, MTPBuiltIn: true, Default: false, DraftOnly: false,
		Files: []File{
			{Path: "Qwen4-35B-A3B-QUASAR-Q2_K_XL-00001-of-00002.gguf", SizeBytes: 13996695840, Role: "model"},
			{Path: "Qwen4-35B-A3B-QUASAR-Q2_K_XL-00002-of-00002.gguf", SizeBytes: 11520261056, Role: "ple"},
		},
		MTPSidecar: nil,
		Notes:      "Lower-VRAM Qwen4 (14.00 GB main, ~13.2 GB VRAM) with large KV-cache headroom on dual RTX 3060. MTP built in.",
	},
	{
		ID: "qwen4-35b-a3b-ggml-q4km", Name: "Qwen4-35B-A3B · ggml-org Q4_K_M (official)", Family: "Qwen4 (MoE 35B, 3B active)",
		Repo: "ggml-org/Qwen4-35B-A3B-GGUF", Quant: "Q4_K_M", HFSpec: "ggml-org/Qwen4-35B-A3B-GGUF:Q4_K_M",
		License: "Apache-2.0", DiskBytes: 32897838496, VRAMGB: 21.5, MaxCtx: "8K",
		Fit: "Fits 24 GB Dual 3060 (tight)", FitClass: "fit-tight", SupportsMTP: true, MTPBuiltIn: false, Default: false, DraftOnly: false,
		Files: []File{
			{Path: "Qwen4-35B-A3B-Q4_K_M-00001-of-00003.gguf", SizeBytes: 10948032, Role: "model"},
			{Path: "Qwen4-35B-A3B-Q4_K_M-00002-of-00003.gguf", SizeBytes: 27989660224, Role: "split"},
			{Path: "Qwen4-35B-A3B-Q4_K_M-00003-of-00003.gguf", SizeBytes: 4897230240, Role: "split"},
		},
		MTPSidecar: &File{Path: "mtp-Qwen4-35B-A3B-Q8_0.gguf", SizeBytes: 2006806176, Role: "mtp"},
		Notes:      "Official ggml-org conversion (3 split files). The 20B PLE n-gram table is lazy-loaded from disk (--lazy-mode auto). MTP ships as a separate sidecar (mtp-Qwen4-35B-A3B-Q8_0.gguf) which the app passes with -md in MTP mode. Requires llama.cpp with qwen4_moe support (v1.1.1 / b13xxx+).",
	},
	{
		ID: "qwen3.8-27b-unsloth-ud-q4km", Name: "Qwen3.8-27B · Unsloth UD-Q4_K_M", Family: "Qwen3.8 (dense 27B)",
		Repo: "unsloth/Qwen3.8-27B-GGUF", Quant: "UD-Q4_K_M", HFSpec: "unsloth/Qwen3.8-27B-GGUF:UD-Q4_K_M",
		License: "Apache-2.0", DiskBytes: 16564259744, VRAMGB: 18, MaxCtx: "8K",
		Fit: "Fits 24 GB Dual 3060", FitClass: "fit-ok", SupportsMTP: true, MTPBuiltIn: false, Default: false, DraftOnly: false,
		Files: []File{
			{Path: "Qwen3.8-27B-UD-Q4_K_M.gguf", SizeBytes: 16564259744, Role: "model"},
		},
		MTPSidecar: &File{Path: "MTP/mtp-Qwen3.8-27B-Q4_0.gguf", SizeBytes: 1369590656, Role: "mtp"},
		Notes:      "Dense 27B baseline (16.56 GB file, ~17-19 GB VRAM with 8K context). Optional MTP sidecar, or use the Qwen3.5-4B draft model below for classic draft-model speculative decoding.",
	},
	{
		ID: "qwen3.5-9b-q4km", Name: "Qwen3.5-9B · Q4_K_M", Family: "Qwen3.5 (dense 9B)",
		Repo: "unsloth/Qwen3.5-9B-GGUF", Quant: "Q4_K_M", HFSpec: "unsloth/Qwen3.5-9B-GGUF:Q4_K_M",
		License: "Apache-2.0", DiskBytes: 5680522464, VRAMGB: 6.5, MaxCtx: "16K",
		Fit: "Fits 8 GB GPU · CPU 16 GB RAM", FitClass: "fit-ok", SupportsMTP: false, MTPBuiltIn: false, Default: false, DraftOnly: false,
		Files: []File{
			{Path: "Qwen3.5-9B-Q4_K_M.gguf", SizeBytes: 5680522464, Role: "model"},
		},
		MTPSidecar: nil,
		Notes:      "Fast reference model (5.68 GB). Great for a quick first test, for 8-12 GB GPUs, or CPU-only office PCs. Pair with Qwen3.5-0.8B as draft model.",
	},
	{
		ID: "qwen3.5-4b-q4km", Name: "Qwen3.5-4B · Q4_K_M", Family: "Qwen3.5 (dense 4B)",
		Repo: "ggml-org/Qwen3.5-4B-GGUF", Quant: "Q4_K_M", HFSpec: "ggml-org/Qwen3.5-4B-GGUF:Q4_K_M",
		License: "Apache-2.0", DiskBytes: 3032091584, VRAMGB: 3.8, MaxCtx: "16K",
		Fit: "Fits any GPU · CPU 8 GB RAM", FitClass: "fit-ok", SupportsMTP: true, MTPBuiltIn: false, Default: false, DraftOnly: false,
		Files: []File{
			{Path: "Qwen3.5-4B-Q4_K_M.gguf", SizeBytes: 3032091584, Role: "model"},
		},
		MTPSidecar: &File{Path: "mtp-Qwen3.5-4B-Q4_0.gguf", SizeBytes: 436417984, Role: "mtp"},
		Notes:      "Smallest end-to-end test model (3.03 GB) with an official MTP sidecar (0.44 GB).",
	},
	{
		ID: "qwen3.5-0.8b-q4km", Name: "Qwen3.5-0.8B · Q4_K_M (draft)", Family: "Qwen3.5 (draft 0.8B)",
		Repo: "unsloth/Qwen3.5-0.8B-GGUF", Quant: "Q4_K_M", HFSpec: "unsloth/Qwen3.5-0.8B-GGUF:Q4_K_M",
		License: "Apache-2.0", DiskBytes: 532517120, VRAMGB: 0.8, MaxCtx: "-",
		Fit: "Draft model", FitClass: "fit-draft", SupportsMTP: false, MTPBuiltIn: false, Default: false, DraftOnly: true,
		Files: []File{
			{Path: "Qwen3.5-0.8B-Q4_K_M.gguf", SizeBytes: 532517120, Role: "model"},
		},
		MTPSidecar: nil,
		Notes:      "Tiny draft model (0.53 GB) for Draft-Model speculative decoding with Qwen3.5-4B / 9B targets.",
	},
	{
		ID: "qwen3.5-4b-qwen3.8-27b-draft", Name: "Qwen3.5-4B → Qwen3.8-27B Draft · Q4_K_M", Family: "Qwen3.5 (draft 4B)",
		Repo: "bartowski/Qwen3.5-4B-Qwen3.8-27B-Draft-GGUF", Quant: "Q4_K_M", HFSpec: "bartowski/Qwen3.5-4B-Qwen3.8-27B-Draft-GGUF:Q4_K_M",
		License: "Apache-2.0", DiskBytes: 2724766560, VRAMGB: 3.2, MaxCtx: "-",
		Fit: "Draft model", FitClass: "fit-draft", SupportsMTP: false, MTPBuiltIn: false, Default: false, DraftOnly: true,
		Files: []File{
			{Path: "Qwen3.5-4B-Qwen3.8-27B-Draft-Q4_K_M.gguf", SizeBytes: 2724766560, Role: "model"},
		},
		MTPSidecar: nil,
		Notes:      "Draft model tuned for the Qwen3.8-27B target (2.72 GB).",
	},
}

// ResolveURL builds the direct Hugging Face download URL for a repo file.
func ResolveURL(repo, path string) string {
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return fmt.Sprintf("https://huggingface.co/%s/resolve/main/%s?download=true", repo, strings.Join(parts, "/"))
}

// Catalog = builtin entries + persisted custom entries, with install status.
type Catalog struct {
	mu         sync.Mutex
	modelsDir  string
	customPath string
	custom     []Entry
}

// NewCatalog loads custom models from dataDir/custom_models.json.
func NewCatalog(dataDir string) *Catalog {
	c := &Catalog{modelsDir: filepath.Join(dataDir, "models"), customPath: filepath.Join(dataDir, "custom_models.json")}
	if b, err := os.ReadFile(c.customPath); err == nil {
		_ = json.Unmarshal(b, &c.custom)
	}
	return c
}

// ModelsDir is where GGUF files are stored.
func (c *Catalog) ModelsDir() string { return c.modelsDir }

// RepoDir returns models/<owner>__<repo>/.
func (c *Catalog) RepoDir(repo string) string {
	return filepath.Join(c.modelsDir, strings.ReplaceAll(repo, "/", "__"))
}

// LocalFile returns the on-disk path of a repo file.
func (c *Catalog) LocalFile(repo, path string) string {
	return filepath.Join(c.RepoDir(repo), filepath.FromSlash(path))
}

func (c *Catalog) present(repo string, f File) bool {
	st, err := os.Stat(c.LocalFile(repo, f.Path))
	if err != nil {
		return false
	}
	return f.SizeBytes <= 0 || st.Size() >= f.SizeBytes
}

func (c *Catalog) decorate(e Entry) Entry {
	e.VerifiedOn = VerifiedOn
	if e.Repo != "" {
		e.RepoURL = "https://huggingface.co/" + e.Repo
	}
	files := make([]File, len(e.Files))
	copy(files, e.Files)
	all := len(files) > 0
	for i := range files {
		files[i].URL = ResolveURL(e.Repo, files[i].Path)
		files[i].Present = c.present(e.Repo, files[i])
		if !files[i].Present {
			all = false
		}
	}
	e.Files = files
	if e.MTPSidecar != nil {
		s := *e.MTPSidecar
		s.URL = ResolveURL(e.Repo, s.Path)
		s.Present = c.present(e.Repo, s)
		e.MTPSidecar = &s
	}
	if e.LocalPath != "" {
		_, err := os.Stat(e.LocalPath)
		e.Installed = err == nil
		e.ModelPath = e.LocalPath
	} else if all {
		e.Installed = true
		e.ModelPath = c.LocalFile(e.Repo, files[0].Path)
	}
	return e
}

// List returns all entries with live install status.
func (c *Catalog) List() []Entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Entry{}
	for _, e := range builtin {
		out = append(out, c.decorate(e))
	}
	for _, e := range c.custom {
		out = append(out, c.decorate(e))
	}
	return out
}

// Get finds one entry by ID.
func (c *Catalog) Get(id string) (Entry, bool) {
	for _, e := range c.List() {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// CustomInput is the "Add Custom Hugging Face / Local .gguf" form.
type CustomInput struct {
	Name      string  `json:"name"`
	HFSpec    string  `json:"hf_spec"`    // e.g. bartowski/Some-Model-GGUF:Q4_K_M (launch with -hf)
	Repo      string  `json:"repo"`       // optional: repo for direct download
	File      string  `json:"file"`       // optional: exact .gguf filename in that repo
	LocalPath string  `json:"local_path"` // optional: existing .gguf on disk
	VRAMGB    float64 `json:"vram_gb"`
	MTP       bool    `json:"mtp"`
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9_.\-]+/[A-Za-z0-9_.\-]+$`)

// AddCustom validates and persists a custom model.
func (c *Catalog) AddCustom(in CustomInput) (Entry, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.HFSpec = strings.TrimSpace(in.HFSpec)
	in.Repo = strings.TrimSpace(in.Repo)
	in.File = strings.TrimSpace(in.File)
	in.LocalPath = strings.Trim(strings.TrimSpace(in.LocalPath), "\"")
	e := Entry{Custom: true, License: "See model card", Fit: "Custom", FitClass: "fit-custom", SupportsMTP: in.MTP, MTPBuiltIn: in.MTP, VRAMGB: in.VRAMGB, MaxCtx: "-"}
	switch {
	case in.LocalPath != "":
		if !strings.HasSuffix(strings.ToLower(in.LocalPath), ".gguf") {
			return e, fmt.Errorf("local path must point to a .gguf file")
		}
		if _, err := os.Stat(in.LocalPath); err != nil {
			return e, fmt.Errorf("file not found: %s", in.LocalPath)
		}
		e.LocalPath = in.LocalPath
		e.Family = "Local GGUF"
		if in.Name == "" {
			in.Name = filepath.Base(in.LocalPath)
		}
		e.Notes = "Local file: " + in.LocalPath
	case in.Repo != "" && in.File != "":
		if !repoRe.MatchString(in.Repo) {
			return e, fmt.Errorf("repo must look like owner/name")
		}
		e.Repo = in.Repo
		e.Files = []File{{Path: in.File, Role: "model"}}
		e.HFSpec = in.HFSpec
		e.Family = "Custom Hugging Face file"
		if in.Name == "" {
			in.Name = in.File
		}
		e.Notes = "Direct download of " + in.File + " from " + in.Repo
	case in.HFSpec != "":
		repo := strings.SplitN(in.HFSpec, ":", 2)[0]
		if !repoRe.MatchString(repo) {
			return e, fmt.Errorf("hf spec must look like owner/repo[:quant]")
		}
		e.Repo = repo
		e.HFSpec = in.HFSpec
		e.Family = "Custom Hugging Face repo (-hf)"
		if in.Name == "" {
			in.Name = in.HFSpec
		}
		e.Notes = "Launched with llama-server -hf " + in.HFSpec + " (llama.cpp downloads and caches it)."
	default:
		return e, fmt.Errorf("provide a local .gguf path, a repo + file, or an hf spec")
	}
	e.Name = in.Name
	e.ID = fmt.Sprintf("custom-%d", time.Now().UnixNano())
	c.mu.Lock()
	c.custom = append(c.custom, e)
	err := c.saveLocked()
	c.mu.Unlock()
	return c.decorate(e), err
}

// RemoveCustom deletes a custom entry (never deletes files on disk).
func (c *Catalog) RemoveCustom(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.custom[:0]
	found := false
	for _, e := range c.custom {
		if e.ID == id {
			found = true
			continue
		}
		out = append(out, e)
	}
	c.custom = out
	if !found {
		return fmt.Errorf("custom model %s not found", id)
	}
	return c.saveLocked()
}

func (c *Catalog) saveLocked() error {
	_ = os.MkdirAll(filepath.Dir(c.customPath), 0o755)
	b, _ := json.MarshalIndent(c.custom, "", "  ")
	return os.WriteFile(c.customPath, b, 0o644)
}

// LocalGGUFs lists every .gguf found under models/ (for the "pick a file" UI).
func (c *Catalog) LocalGGUFs() []string {
	var out []string
	_ = filepath.WalkDir(c.modelsDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(p), ".gguf") {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}
