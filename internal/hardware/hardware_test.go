package hardware

import (
	"context"
	"errors"
	"testing"
)

func TestDetectorParsesHighestVRAMNvidiaGPU(t *testing.T) {
	detector := Detector{
		GOOS:   "windows",
		GOARCH: "amd64",
		NumCPU: 16,
		Run: func(_ context.Context, name string, _ []string) (string, error) {
			if name != "nvidia-smi" {
				t.Fatalf("unexpected binary %q", name)
			}
			return "NVIDIA GeForce GTX 1060, 6144\nNVIDIA GeForce RTX 4060, 8188\n", nil
		},
	}

	info := detector.Detect(context.Background())
	if info.GPUBackend != "cuda" || info.GPUName != "NVIDIA GeForce RTX 4060" || info.VRAMMB != 8188 {
		t.Fatalf("unexpected GPU info: %#v", info)
	}
	if info.GPUSummary != "RTX 4060 · 8 GB VRAM" {
		t.Fatalf("GPUSummary = %q, want %q", info.GPUSummary, "RTX 4060 · 8 GB VRAM")
	}
}

func TestDetectorDetectsAppleSiliconMetal(t *testing.T) {
	detector := Detector{
		GOOS:   "darwin",
		GOARCH: "arm64",
		NumCPU: 10,
		Run: func(context.Context, string, []string) (string, error) {
			return "", errors.New("nvidia-smi not found")
		},
	}

	info := detector.Detect(context.Background())
	if info.GPUBackend != "metal" || info.GPUSummary != "Apple Silicon (Metal)" {
		t.Fatalf("unexpected Apple Silicon info: %#v", info)
	}
}

func TestDetectorFallsBackToCPU(t *testing.T) {
	detector := Detector{
		GOOS:   "linux",
		GOARCH: "amd64",
		NumCPU: 8,
		Run: func(context.Context, string, []string) (string, error) {
			return "", errors.New("not available")
		},
	}

	info := detector.Detect(context.Background())
	if info.GPUBackend != "cpu" || info.GPUSummary != "CPU / Auto" {
		t.Fatalf("unexpected CPU fallback info: %#v", info)
	}
}
