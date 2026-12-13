// Package downloader implements resumable HTTP downloads with live progress,
// used for llama.cpp release archives and Hugging Face GGUF files.
// Copyright (c) 2026 Naveen P S. MIT License.
package downloader

import (
	"context"
	"errors"
	"fmt"
	"github.com/psnaveengit/privaspec/internal/brand"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Item is one file to fetch.
type Item struct {
	URL  string `json:"url"`
	Dest string `json:"dest"`
	Size int64  `json:"size"` // expected size (0 = unknown)
	Name string `json:"name"`
}

// Job is a group of files downloaded together (e.g. all splits of a model).
type Job struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"` // engine | model
	Label      string    `json:"label"`
	Target     string    `json:"target"` // model ID or engine variant
	Status     string    `json:"status"` // queued | running | extracting | done | error | canceled
	Items      []Item    `json:"items"`
	CurrentIdx int       `json:"current_index"`
	TotalBytes int64     `json:"total_bytes"`
	DoneBytes  int64     `json:"done_bytes"`
	SpeedBps   float64   `json:"speed_bps"`
	ETASeconds float64   `json:"eta_seconds"`
	Percent    float64   `json:"percent"`
	Error      string    `json:"error,omitempty"`
	Result     string    `json:"result,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`

	done   *atomic.Int64
	cancel context.CancelFunc
}

// Manager runs and tracks download jobs.
type Manager struct {
	mu     sync.Mutex
	jobs   map[string]*Job
	seq    int
	Client *http.Client
}

// New creates a manager with a no-timeout client (large files) and sane dialing.
func New() *Manager {
	return &Manager{jobs: map[string]*Job{}, Client: &http.Client{Timeout: 0}}
}

// AfterFunc runs after all items finished (e.g. archive extraction). It returns
// a result string (such as the llama-server path).
type AfterFunc func(ctx context.Context, job *Job) (string, error)

// Start launches a job in the background.
func (m *Manager) Start(kind, label, target string, items []Item, after AfterFunc) *Job {
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.seq++
	j := &Job{ID: fmt.Sprintf("dl-%d-%d", time.Now().Unix(), m.seq), Kind: kind, Label: label, Target: target, Status: "queued", Items: items, StartedAt: time.Now(), cancel: cancel, done: new(atomic.Int64)}
	for _, it := range items {
		j.TotalBytes += it.Size
	}
	m.jobs[j.ID] = j
	m.mu.Unlock()
	go m.run(ctx, j, after)
	return j
}

// ActiveFor returns a running job for a target (avoid duplicate downloads).
func (m *Manager) ActiveFor(target string) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.Target == target && (j.Status == "queued" || j.Status == "running" || j.Status == "extracting") {
			return j
		}
	}
	return nil
}

// Cancel stops a job; partial files are kept so the next start resumes.
func (m *Manager) Cancel(id string) bool {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if ok && j.cancel != nil {
		j.cancel()
	}
	return ok
}

// Snapshot returns copies of all jobs (newest first) with live progress.
func (m *Manager) Snapshot() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		c := Job{ID: j.ID, Kind: j.Kind, Label: j.Label, Target: j.Target, Status: j.Status, Items: j.Items, CurrentIdx: j.CurrentIdx,
			TotalBytes: j.TotalBytes, SpeedBps: j.SpeedBps, ETASeconds: j.ETASeconds, Error: j.Error, Result: j.Result, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt}
		c.DoneBytes = j.done.Load()
		if c.TotalBytes > 0 {
			c.Percent = float64(c.DoneBytes) * 100 / float64(c.TotalBytes)
			if c.Percent > 100 {
				c.Percent = 100
			}
		}
		out = append(out, c)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].StartedAt.After(out[b].StartedAt) })
	return out
}

func (m *Manager) set(j *Job, f func()) {
	m.mu.Lock()
	f()
	m.mu.Unlock()
}

func (m *Manager) run(ctx context.Context, j *Job, after AfterFunc) {
	m.set(j, func() { j.Status = "running" })
	// speed meter
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		last := j.done.Load()
		ema := 0.0
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				cur := j.done.Load()
				inst := float64(cur - last)
				last = cur
				if ema == 0 {
					ema = inst
				} else {
					ema = 0.7*ema + 0.3*inst
				}
				m.set(j, func() {
					j.SpeedBps = ema
					if ema > 0 && j.TotalBytes > 0 {
						j.ETASeconds = float64(j.TotalBytes-cur) / ema
					}
				})
			}
		}
	}()
	var err error
	var base int64
	for i, it := range j.Items {
		m.set(j, func() { j.CurrentIdx = i })
		err = m.fetch(ctx, j, it, base)
		if err != nil {
			break
		}
		if st, e := os.Stat(it.Dest); e == nil {
			if it.Size > 0 {
				base += it.Size
			} else {
				base += st.Size()
			}
		}
		j.done.Store(base)
	}
	close(stop)
	if err == nil && after != nil {
		m.set(j, func() { j.Status = "extracting" })
		var res string
		res, err = after(ctx, j)
		m.set(j, func() { j.Result = res })
	}
	m.set(j, func() {
		j.FinishedAt = time.Now()
		switch {
		case err == nil:
			j.Status = "done"
			j.done.Store(j.TotalBytes)
		case errors.Is(err, context.Canceled):
			j.Status = "canceled"
			j.Error = "canceled (partial file kept - start again to resume)"
		default:
			j.Status = "error"
			j.Error = err.Error()
		}
	})
}

// fetch downloads one item with HTTP Range resume into <dest>.part.
func (m *Manager) fetch(ctx context.Context, j *Job, it Item, base int64) error {
	if st, err := os.Stat(it.Dest); err == nil && (it.Size <= 0 || st.Size() >= it.Size) {
		j.done.Store(base + st.Size())
		return nil // already complete
	}
	if err := os.MkdirAll(filepath.Dir(it.Dest), 0o755); err != nil {
		return err
	}
	part := it.Dest + ".part"
	var offset int64
	if st, err := os.Stat(part); err == nil {
		offset = st.Size()
	}
	req, err := http.NewRequestWithContext(ctx, "GET", it.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", brand.UserAgent)
	if tok := os.Getenv("HF_TOKEN"); tok != "" && isHF(it.URL) {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := m.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	case http.StatusOK:
		offset = 0
		flags |= os.O_TRUNC
	case http.StatusRequestedRangeNotSatisfiable:
		// .part already complete
		resp.Body.Close()
		return os.Rename(part, it.Dest)
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%s: HTTP %d (gated or private repo? set HF_TOKEN environment variable)", it.Name, resp.StatusCode)
	default:
		return fmt.Errorf("%s: HTTP %d", it.Name, resp.StatusCode)
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	j.done.Store(base + offset)
	buf := make([]byte, 1<<20)
	written := offset
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			written += int64(n)
			j.done.Store(base + written)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if it.Size > 0 && written < it.Size {
		return fmt.Errorf("%s: incomplete download (%d of %d bytes) - start again to resume", it.Name, written, it.Size)
	}
	return os.Rename(part, it.Dest)
}

func isHF(u string) bool {
	return len(u) > 22 && (u[:22] == "https://huggingface.co" || u[:14] == "https://hf.co/")
}
