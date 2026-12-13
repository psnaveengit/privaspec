// Package hardware detects CPU, RAM and NVIDIA GPUs (via nvidia-smi) and
// recommends llama.cpp offload flags such as --tensor-split for multi-GPU rigs.
// Copyright (c) 2026 Naveen P S. MIT License.
package hardware

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// GPU describes one NVIDIA GPU as reported by nvidia-smi.
type GPU struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	MemTotalMB int    `json:"mem_total_mb"`
	MemUsedMB  int    `json:"mem_used_mb"`
	TempC      int    `json:"temp_c"`
	UtilPct    int    `json:"util_pct"`
	Driver     string `json:"driver"`
}

// Info is the hardware snapshot shown in the GUI header and Setup tab.
type Info struct {
	OS                     string   `json:"os"`
	Arch                   string   `json:"arch"`
	CPUModel               string   `json:"cpu_model"`
	CPUThreads             int      `json:"cpu_threads"`
	RAMTotalMB             int      `json:"ram_total_mb"`
	GPUs                   []GPU    `json:"gpus"`
	TotalVRAMMB            int      `json:"total_vram_mb"`
	NvidiaSMI              bool     `json:"nvidia_smi"`
	Mode                   string   `json:"mode"` // "multi-gpu" | "gpu" | "cpu"
	Badge                  string   `json:"badge"`
	RecommendedTensorSplit string   `json:"recommended_tensor_split"`
	RecommendedNGL         int      `json:"recommended_ngl"`
	RecommendedEngine      string   `json:"recommended_engine"`
	Notes                  []string `json:"notes"`
}

// Detect gathers a full hardware snapshot.
func Detect() Info {
	info := Info{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUThreads: runtime.NumCPU()}
	info.CPUModel = cpuModel()
	info.RAMTotalMB = ramTotalMB()
	gpus, err := QueryGPUs()
	if err == nil && len(gpus) > 0 {
		info.NvidiaSMI = true
		info.GPUs = gpus
		for _, g := range gpus {
			info.TotalVRAMMB += g.MemTotalMB
		}
	}
	switch {
	case len(info.GPUs) >= 2:
		info.Mode = "multi-gpu"
		info.RecommendedNGL = 99
		info.RecommendedTensorSplit = tensorSplit(info.GPUs)
		info.Notes = append(info.Notes, fmt.Sprintf("%d GPUs detected: use -ngl 99 --tensor-split %s -fa on -ctk q8_0 -ctv q8_0 to pool VRAM.", len(info.GPUs), info.RecommendedTensorSplit))
	case len(info.GPUs) == 1:
		info.Mode = "gpu"
		info.RecommendedNGL = 99
		info.Notes = append(info.Notes, "Single GPU detected: use -ngl 99 -fa on; pick a model whose VRAM need fits.")
	default:
		info.Mode = "cpu"
		info.RecommendedNGL = 0
		info.Notes = append(info.Notes, "No NVIDIA GPU found (nvidia-smi unavailable): CPU / Vulkan mode. Prefer Qwen3.5-4B / 9B Q4_K_M.")
	}
	info.Badge = badge(info)
	info.RecommendedEngine = recommendedEngine(info)
	return info
}

func recommendedEngine(info Info) string {
	switch runtime.GOOS {
	case "windows":
		if info.NvidiaSMI {
			return "win-cuda-12"
		}
		return "win-vulkan"
	case "darwin":
		return "macos-arm64"
	default:
		if info.NvidiaSMI {
			return "linux-cuda"
		}
		return "linux-cpu"
	}
}

func shortGPUName(n string) string {
	n = strings.TrimSpace(n)
	for _, p := range []string{"NVIDIA GeForce ", "NVIDIA ", "GeForce "} {
		n = strings.TrimPrefix(n, p)
	}
	return n
}

func badge(info Info) string {
	if len(info.GPUs) == 0 {
		return fmt.Sprintf("CPU Mode · %d threads · %.0f GB RAM", info.CPUThreads, float64(info.RAMTotalMB)/1024)
	}
	same := true
	for _, g := range info.GPUs {
		if g.Name != info.GPUs[0].Name {
			same = false
		}
	}
	vram := float64(info.TotalVRAMMB) / 1024
	if same {
		return fmt.Sprintf("%dx %s · %.0f GB VRAM", len(info.GPUs), shortGPUName(info.GPUs[0].Name), vram)
	}
	names := []string{}
	for _, g := range info.GPUs {
		names = append(names, shortGPUName(g.Name))
	}
	return fmt.Sprintf("%s · %.0f GB VRAM", strings.Join(names, " + "), vram)
}

// tensorSplit returns proportions by VRAM, e.g. "50,50" for 2x RTX 3060 12 GB.
func tensorSplit(gpus []GPU) string {
	total := 0
	for _, g := range gpus {
		total += g.MemTotalMB
	}
	if total == 0 {
		return ""
	}
	parts := make([]string, len(gpus))
	for i, g := range gpus {
		parts[i] = strconv.Itoa(int(float64(g.MemTotalMB)*100/float64(total) + 0.5))
	}
	return strings.Join(parts, ",")
}

func nvidiaSMIPath() string {
	if p, err := exec.LookPath("nvidia-smi"); err == nil {
		return p
	}
	if runtime.GOOS == "windows" {
		for _, p := range []string{`C:\Windows\System32\nvidia-smi.exe`, `C:\Program Files\NVIDIA Corporation\NVSMI\nvidia-smi.exe`} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// QueryGPUs runs nvidia-smi and parses one line per GPU.
func QueryGPUs() ([]GPU, error) {
	p := nvidiaSMIPath()
	if p == "" {
		return nil, fmt.Errorf("nvidia-smi not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := hiddenCommand(ctx, p, "--query-gpu=index,name,memory.total,memory.used,temperature.gpu,utilization.gpu,driver_version", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil, err
	}
	var gpus []GPU
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		f := strings.Split(sc.Text(), ",")
		if len(f) < 7 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		g := GPU{Name: f[1], Driver: f[6]}
		g.Index, _ = strconv.Atoi(f[0])
		g.MemTotalMB, _ = strconv.Atoi(f[2])
		g.MemUsedMB, _ = strconv.Atoi(f[3])
		g.TempC, _ = strconv.Atoi(f[4])
		g.UtilPct, _ = strconv.Atoi(f[5])
		gpus = append(gpus, g)
	}
	return gpus, nil
}

// VRAMUsedMB returns the summed VRAM in use across all GPUs (0 if none).
func VRAMUsedMB() int {
	gpus, err := QueryGPUs()
	if err != nil {
		return 0
	}
	t := 0
	for _, g := range gpus {
		t += g.MemUsedMB
	}
	return t
}

// ProcessRSSMB returns the resident memory of a process in MB (Linux and
// Windows; 0 when unavailable).
func ProcessRSSMB(pid int) int {
	if pid <= 0 {
		return 0
	}
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			return 0
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				f := strings.Fields(line)
				if len(f) >= 2 {
					kb, _ := strconv.Atoi(f[1])
					return kb / 1024
				}
			}
		}
	case "windows":
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		out, err := hiddenCommand(ctx, "tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH").Output()
		if err != nil {
			return 0
		}
		// "llama-server.exe","1234","Console","1","1,234,567 K"
		f := strings.Split(strings.TrimSpace(string(out)), "\",\"")
		if len(f) >= 5 {
			s := strings.Trim(f[4], "\" K\r\n")
			s = strings.NewReplacer(",", "", ".", "", "\u00a0", "", " ", "").Replace(s)
			kb, _ := strconv.Atoi(s)
			return kb / 1024
		}
	}
	return 0
}

func cpuModel() string {
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/proc/cpuinfo")
		if err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(line, "model name") {
					if i := strings.Index(line, ":"); i >= 0 {
						return strings.TrimSpace(line[i+1:])
					}
				}
			}
		}
	case "windows":
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		out, err := hiddenCommand(ctx, "powershell", "-NoProfile", "-Command", "(Get-CimInstance Win32_Processor | Select-Object -First 1).Name").Output()
		if err == nil && len(strings.TrimSpace(string(out))) > 0 {
			return strings.TrimSpace(string(out))
		}
		return os.Getenv("PROCESSOR_IDENTIFIER")
	case "darwin":
		out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output()
		if err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return "Unknown CPU"
}

func ramTotalMB() int {
	switch runtime.GOOS {
	case "linux":
		b, err := os.ReadFile("/proc/meminfo")
		if err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					f := strings.Fields(line)
					if len(f) >= 2 {
						kb, _ := strconv.Atoi(f[1])
						return kb / 1024
					}
				}
			}
		}
	case "windows":
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		out, err := hiddenCommand(ctx, "powershell", "-NoProfile", "-Command", "(Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory").Output()
		if err == nil {
			v, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
			return int(v / 1024 / 1024)
		}
	case "darwin":
		out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
		if err == nil {
			v, _ := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
			return int(v / 1024 / 1024)
		}
	}
	return 0
}
