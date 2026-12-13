// PrivaSpec - Zero-Cloud Speculative Decoding
// Copyright (c) 2026 Naveen P S. Licensed under the MIT License (see LICENSE).
//
// M.Sc. in Data Science · Amity University Jaipur · Minor Project (NAVEEN P S, A22632825000120)
// "Zero Cloud Speculative Decoding: Affordable Private AI for Indian MSMEs".
//
// A single, dependency-free binary (pure Go standard library) that serves a
// local web GUI for downloading llama.cpp + GGUF models, running Vanilla vs.
// Speculative decoding (MTP / Prompt-Lookup / Draft model) on 10 synthetic
// Indian MSME use cases, comparing against cloud LLM APIs, and exporting
// benchmark results.
package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"github.com/psnaveengit/privaspec/internal/brand"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/psnaveengit/privaspec/internal/api"
)

// Version of the application (also reported in exports).
const Version = "1.1.0"

//go:embed web
var webFS embed.FS

//go:embed data/use_cases.json
var useCasesJSON []byte

func main() {
	port := flag.Int("port", 8765, "port for the local web GUI")
	host := flag.String("host", "127.0.0.1", "interface to bind (keep 127.0.0.1 for privacy)")
	noBrowser := flag.Bool("no-browser", false, "do not open the browser automatically")
	dataDir := flag.String("data-dir", "", "folder for bin/, models/, results/ (default: folder of the executable)")
	flag.Parse()

	dir := resolveDataDir(*dataDir)
	webRoot, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("embedded web assets missing: %v", err)
	}

	app, err := api.New(api.Options{
		DataDir:      dir,
		Version:      Version,
		WebFS:        webRoot,
		UseCasesJSON: useCasesJSON,
	})
	if err != nil {
		log.Fatalf("startup failed: %v", err)
	}

	// Find a free port (8765, 8766, ...).
	var ln net.Listener
	actualPort := *port
	for i := 0; i < 15; i++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("%s:%d", *host, actualPort))
		if err == nil {
			break
		}
		actualPort++
	}
	if ln == nil {
		log.Fatalf("could not bind any port starting at %d: %v", *port, err)
	}

	url := fmt.Sprintf("http://127.0.0.1:%d", actualPort)
	fmt.Println("==============================================================")
	fmt.Println("  " + brand.Name + " v" + Version + " - " + brand.Tagline)
	fmt.Println("  " + brand.Academic)
	fmt.Println("  (c) 2026 Naveen P S - MIT License - " + brand.Repo)
	fmt.Println("==============================================================")
	fmt.Println("  GUI      :", url)
	fmt.Println("  Data dir :", dir)
	fmt.Println("  Close this window (or press Ctrl+C) to quit.")
	fmt.Println()

	srv := &http.Server{Handler: app.Handler(), ReadHeaderTimeout: 15 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()

	if !*noBrowser {
		go func() {
			time.Sleep(600 * time.Millisecond)
			openBrowser(url)
		}()
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	fmt.Println("\nShutting down: stopping llama-server and saving results...")
	app.Shutdown()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

// resolveDataDir picks a writable folder: explicit flag, else the executable's
// folder (so bin/, models/ and results/ sit next to the .exe), else the home dir.
func resolveDataDir(flagVal string) string {
	if flagVal != "" {
		abs, _ := filepath.Abs(flagVal)
		_ = os.MkdirAll(abs, 0o755)
		return abs
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		if writable(d) {
			return d
		}
	}
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, brand.Binary)
	_ = os.MkdirAll(d, 0o755)
	return d
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".wtest-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// openBrowser opens the default browser on Windows, macOS and Linux.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		fmt.Println("  (could not open a browser automatically - open", url, "manually)")
	}
}
