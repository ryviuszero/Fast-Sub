package jobs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fast-sub/internal/subtitle"
)

func TestFinishTranscribeAppliesAndRespectsContextPolishMode(t *testing.T) {
	dir := t.TempDir()
	outCleaned := filepath.Join(dir, "cleaned.srt")
	outRaw := filepath.Join(dir, "raw.srt")

	segments := []subtitle.Segment{
		{StartSec: 0.0, EndSec: 1.5, Text: "Thank you for watching!"},
		{StartSec: 2.0, EndSec: 4.5, Text: "No no no no don't go yet."},
		{StartSec: 5.0, EndSec: 6.5, Text: "请不吝点赞"},
	}

	cleanedRes, appErr := finishTranscribe(finishTranscribeInput{
		jobDir:   dir,
		req:      CreateRequest{Type: "transcribe", OutputFormat: "srt"},
		output:   outCleaned,
		language: "en",
		segments: segments,
		result:   Result{OutputPath: outCleaned, Language: "en"},
		emit:     func(Update) {},
	})
	if appErr != nil {
		t.Fatalf("cleaned finishTranscribe error: %#v", appErr)
	}
	if cleanedRes.Segments != 1 {
		t.Fatalf("expected 1 surviving cue after Layer 1 polish, got %d", cleanedRes.Segments)
	}
	cleanedSRT, err := os.ReadFile(outCleaned)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cleanedSRT), "Thank you for watching") || strings.Contains(string(cleanedSRT), "请不吝点赞") {
		t.Fatalf("hallucinations were not stripped: %s", cleanedSRT)
	}
	if !strings.Contains(string(cleanedSRT), "No don't go yet.") {
		t.Fatalf("expected collapsed loop line in SRT: %s", cleanedSRT)
	}

	rawRes, appErr := finishTranscribe(finishTranscribeInput{
		jobDir: dir,
		req: CreateRequest{
			Type:         "transcribe",
			OutputFormat: "srt",
			Options:      map[string]any{"context_polish_mode": "off"},
		},
		output:   outRaw,
		language: "en",
		segments: segments,
		result:   Result{OutputPath: outRaw, Language: "en"},
		emit:     func(Update) {},
	})
	if appErr != nil {
		t.Fatalf("raw finishTranscribe error: %#v", appErr)
	}
	if rawRes.Segments != 3 {
		t.Fatalf("expected all 3 cues kept when context_polish_mode=off, got %d", rawRes.Segments)
	}
	rawSRT, err := os.ReadFile(outRaw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawSRT), "Thank you for watching!") {
		t.Fatalf("expected hallucination preserved when mode=off: %s", rawSRT)
	}
}
