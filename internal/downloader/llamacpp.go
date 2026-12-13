package downloader

// llama.cpp release discovery + archive extraction.
//
// Verified live on 13-Dec-2026: GitHub's /releases/latest for ggml-org/llama.cpp
// points at a source-only "v1.1.1" release (single nightly-tag.txt asset), while
// the prebuilt binaries are published on the rolling "bNNNNN" releases (e.g.
// b13171) with asset names such as:
//   llama-b13171-bin-win-cuda-12.4-x64.zip   + cudart-llama-bin-win-cuda-12.4-x64.zip
//   llama-b13171-bin-win-cuda-13.5-x64.zip   + cudart-llama-bin-win-cuda-13.5-x64.zip
//   llama-b13171-bin-win-vulkan-x64.zip / llama-b13171-bin-win-cpu-x64.zip
//   llama-b13171-bin-ubuntu-x64.tar.gz / -ubuntu-vulkan-x64.tar.gz / -ubuntu-cuda-12.8-x64.tar.gz
//   llama-b13171-bin-macos-arm64.tar.gz
// So we query /releases?per_page=15 and choose the newest release that has the
// requested asset, falling back to /releases/latest.

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"github.com/psnaveengit/privaspec/internal/brand"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Asset is one GitHub release asset.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Release is a GitHub release.
type Release struct {
	Tag        string  `json:"tag_name"`
	Published  string  `json:"published_at"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []Asset `json:"assets"`
	HTMLURL    string  `json:"html_url"`
}

// Variant describes one llama.cpp build flavour.
type Variant struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	OS      string `json:"os"`
	Main    string `json:"-"` // regexp for the main asset
	Runtime string `json:"-"` // optional regexp for the CUDA runtime asset
	Hint    string `json:"hint"`
}

// Variants supported by the one-click installer.
var Variants = []Variant{
	{ID: "win-cuda-12", Label: "Windows · NVIDIA CUDA 12.x (recommended for RTX 30xx)", OS: "windows", Main: `^llama-b\d+-bin-win-cuda-12\.\d+-x64\.zip$`, Runtime: `^cudart-llama-bin-win-cuda-12\.\d+-x64\.zip$`, Hint: "Works with NVIDIA driver 551+; bundles cudart DLLs."},
	{ID: "win-cuda-13", Label: "Windows · NVIDIA CUDA 13.x (newest drivers)", OS: "windows", Main: `^llama-b\d+-bin-win-cuda-13\.\d+-x64\.zip$`, Runtime: `^cudart-llama-bin-win-cuda-13\.\d+-x64\.zip$`, Hint: "Needs a very recent NVIDIA driver."},
	{ID: "win-vulkan", Label: "Windows · Vulkan (any GPU: NVIDIA / AMD / Intel)", OS: "windows", Main: `^llama-b\d+-bin-win-vulkan-x64\.zip$`, Hint: "Portable GPU backend."},
	{ID: "win-cpu", Label: "Windows · CPU only", OS: "windows", Main: `^llama-b\d+-bin-win-cpu-x64\.zip$`, Hint: "No GPU needed."},
	{ID: "linux-cuda", Label: "Linux · NVIDIA CUDA 12.x", OS: "linux", Main: `^llama-b\d+-bin-ubuntu-cuda-12\.\d+-x64\.tar\.gz$`, Hint: "Needs CUDA 12 runtime libraries installed."},
	{ID: "linux-vulkan", Label: "Linux · Vulkan", OS: "linux", Main: `^llama-b\d+-bin-ubuntu-vulkan-x64\.tar\.gz$`},
	{ID: "linux-cpu", Label: "Linux · CPU only", OS: "linux", Main: `^llama-b\d+-bin-ubuntu-x64\.tar\.gz$`},
	{ID: "macos-arm64", Label: "macOS · Apple Silicon (Metal)", OS: "darwin", Main: `^llama-b\d+-bin-macos-arm64\.tar\.gz$`},
}

// FindVariant returns a variant by ID.
func FindVariant(id string) (Variant, bool) {
	for _, v := range Variants {
		if v.ID == id {
			return v, true
		}
	}
	return Variant{}, false
}

// ResolvedVariant is a variant matched against a concrete release.
type ResolvedVariant struct {
	Variant
	Tag     string  `json:"tag"`
	Assets  []Asset `json:"assets"`
	Total   int64   `json:"total_bytes"`
	Native  bool    `json:"native"` // matches the OS this app runs on
	Missing bool    `json:"missing"`
}

func githubGet(ctx context.Context, client *http.Client, url string, v any) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", brand.UserAgent)
	if tok := os.Getenv("GITHUB_TOKEN"); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 400))
		return fmt.Errorf("GitHub API %s: HTTP %d %s", url, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

// FetchReleases returns recent llama.cpp releases (newest first).
func FetchReleases(ctx context.Context, client *http.Client) ([]Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var rels []Release
	err := githubGet(ctx, client, "https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=15", &rels)
	if err != nil || len(rels) == 0 {
		var latest Release
		if e2 := githubGet(ctx, client, "https://api.github.com/repos/ggml-org/llama.cpp/releases/latest", &latest); e2 == nil {
			return []Release{latest}, nil
		}
		return nil, err
	}
	return rels, nil
}

// Resolve matches every variant against the newest release that contains it.
func Resolve(rels []Release) []ResolvedVariant {
	out := []ResolvedVariant{}
	for _, v := range Variants {
		rv := ResolvedVariant{Variant: v, Native: v.OS == runtime.GOOS, Missing: true}
		mainRe := regexp.MustCompile(v.Main)
		var rtRe *regexp.Regexp
		if v.Runtime != "" {
			rtRe = regexp.MustCompile(v.Runtime)
		}
		for _, r := range rels {
			if r.Draft {
				continue
			}
			var main, rt *Asset
			for i := range r.Assets {
				a := &r.Assets[i]
				if mainRe.MatchString(a.Name) && main == nil {
					main = a
				}
				if rtRe != nil && rtRe.MatchString(a.Name) && rt == nil {
					rt = a
				}
			}
			if main == nil {
				continue
			}
			// For CUDA, prefer the cudart asset whose CUDA version matches the main asset.
			if rtRe != nil {
				ver := regexp.MustCompile(`cuda-(\d+\.\d+)`).FindStringSubmatch(main.Name)
				if len(ver) == 2 {
					for i := range r.Assets {
						if rtRe.MatchString(r.Assets[i].Name) && strings.Contains(r.Assets[i].Name, "cuda-"+ver[1]+"-") {
							rt = &r.Assets[i]
						}
					}
				}
			}
			rv.Tag = r.Tag
			rv.Assets = []Asset{*main}
			rv.Total = main.Size
			if rt != nil {
				rv.Assets = append(rv.Assets, *rt)
				rv.Total += rt.Size
			}
			rv.Missing = false
			break
		}
		out = append(out, rv)
	}
	return out
}

// Extract unpacks a .zip or .tar.gz archive into dest (zip-slip safe).
func Extract(archive, dest string) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	lower := strings.ToLower(archive)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		return extractZip(archive, dest)
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return extractTarGz(archive, dest)
	}
	return fmt.Errorf("unsupported archive: %s", archive)
}

func safeJoin(dest, name string) (string, error) {
	p := filepath.Join(dest, filepath.FromSlash(name))
	rel, err := filepath.Rel(dest, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("illegal path in archive: %s", name)
	}
	return p, nil
}

func extractZip(archive, dest string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		p, err := safeJoin(dest, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(p, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func extractTarGz(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		p, err := safeJoin(dest, h.Name)
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(p, 0o755)
		case tar.TypeReg:
			os.MkdirAll(filepath.Dir(p), 0o755)
			out, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)|0o600)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			out.Close()
		case tar.TypeSymlink:
			if _, err := safeJoin(filepath.Dir(p), h.Linkname); err == nil {
				os.Remove(p)
				_ = os.Symlink(h.Linkname, p)
			}
		}
	}
}

// FindServer locates llama-server(.exe) under dir.
func FindServer(dir string) string {
	name := "llama-server"
	if runtime.GOOS == "windows" {
		name = "llama-server.exe"
	}
	found := ""
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.EqualFold(d.Name(), name) && found == "" {
			found = p
		}
		return nil
	})
	return found
}
