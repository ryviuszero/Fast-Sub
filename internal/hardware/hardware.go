// Package hardware probes host CPU and GPU capabilities for UI fit hints.
package hardware

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"fast-sub/internal/procutil"
)

// SystemInfo summarizes local compute capabilities relevant to ASR/dubbing models.
type SystemInfo struct {
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	CPUCount   int    `json:"cpu_count"`
	GPUName    string `json:"gpu_name,omitempty"`
	VRAMMB     int    `json:"vram_mb,omitempty"`
	GPUBackend string `json:"gpu_backend"`
	GPUSummary string `json:"gpu_summary"`
}

// Detector probes system hardware with injectable runtime hooks.
type Detector struct {
	Run    func(ctx context.Context, name string, args []string) (string, error)
	GOOS   string
	GOARCH string
	NumCPU int
}

// DefaultDetector returns the host hardware detector.
func DefaultDetector() Detector {
	return Detector{
		Run: func(ctx context.Context, name string, args []string) (string, error) {
			runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			res := procutil.Run(runCtx, name, args, nil, 4096)
			if res.Err != nil {
				return "", res.Err
			}
			return res.Stdout, nil
		},
		GOOS:   runtime.GOOS,
		GOARCH: runtime.GOARCH,
		NumCPU: runtime.NumCPU(),
	}
}

// Detect inspects GPU/VRAM via nvidia-smi or falls back to Metal / CPU metadata.
func (d Detector) Detect(ctx context.Context) SystemInfo {
	osName := d.GOOS
	if osName == "" {
		osName = runtime.GOOS
	}
	arch := d.GOARCH
	if arch == "" {
		arch = runtime.GOARCH
	}
	cpus := d.NumCPU
	if cpus <= 0 {
		cpus = runtime.NumCPU()
	}

	info := SystemInfo{
		OS:         osName,
		Arch:       arch,
		CPUCount:   cpus,
		GPUBackend: "cpu",
		GPUSummary: "CPU / Auto",
	}

	if d.Run != nil {
		if stdout, err := d.Run(ctx, "nvidia-smi", []string{"--query-gpu=name,memory.total", "--format=csv,noheader,nounits"}); err == nil {
			if gpuName, vramMB, ok := parseNvidiaSMI(stdout); ok {
				info.GPUName = gpuName
				info.VRAMMB = vramMB
				info.GPUBackend = "cuda"
				info.GPUSummary = formatGPUSummary(gpuName, vramMB)
				return info
			}
		}
	}

	if osName == "darwin" && arch == "arm64" {
		info.GPUName = "Apple Silicon"
		info.GPUBackend = "metal"
		info.GPUSummary = "Apple Silicon (Metal)"
	}

	return info
}

func parseNvidiaSMI(output string) (string, int, bool) {
	var bestName string
	bestVRAM := -1
	found := false

	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		rawVRAM := strings.TrimSpace(parts[1])
		vramFloat, err := strconv.ParseFloat(rawVRAM, 64)
		if err != nil || name == "" {
			continue
		}
		vramMB := int(vramFloat)
		if !found || vramMB > bestVRAM {
			bestName = name
			bestVRAM = vramMB
			found = true
		}
	}
	return bestName, bestVRAM, found
}

func formatGPUSummary(name string, vramMB int) string {
	short := strings.TrimPrefix(name, "NVIDIA GeForce ")
	short = strings.TrimPrefix(short, "NVIDIA ")
	if vramMB <= 0 {
		return short
	}
	vramGB := int((float64(vramMB) + 512) / 1024)
	if vramGB <= 0 {
		return fmt.Sprintf("%s · %d MB VRAM", short, vramMB)
	}
	return fmt.Sprintf("%s · %d GB VRAM", short, vramGB)
}
