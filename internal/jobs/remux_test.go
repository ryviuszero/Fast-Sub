package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fserrors "fast-sub/internal/errors"
	"fast-sub/internal/ffmpeg"
)

func TestRunRemuxValidatesAndExecutesWithFakeFFmpeg(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "sample.mp4")
	sub := filepath.Join(dir, "sample.srt")
	if err := os.WriteFile(video, []byte("fake-video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:01,000\nhello\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	fakeBin := filepath.Join(dir, "fake-ffmpeg")
	script := "#!/bin/sh\n" +
		"last=''\n" +
		"for arg in \"$@\"; do last=\"$arg\"; done\n" +
		"echo \"remuxed\" > \"$last\"\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	runner := DefaultRunner{
		FFmpeg: ffmpeg.Runner{FFmpegName: fakeBin, FFprobeName: fakeBin},
	}

	// Reject missing subtitle and dub audio.
	if _, appErr := runner.runRemux(context.Background(), CreateRequest{
		Type:      "remux",
		InputPath: video,
	}, func(Update) {}); appErr == nil || appErr.Code != fserrors.CodeInvalidInput {
		t.Fatalf("expected invalid input when no subtitle/dub provided, got %#v", appErr)
	}

	// Default MKV export path (<stem>.dubbed.mkv).
	res, appErr := runner.runRemux(context.Background(), CreateRequest{
		Type:         "remux",
		InputPath:    video,
		SubtitlePath: sub,
		OutputFormat: "mkv",
		Options:      map[string]any{"overwrite": true},
	}, func(Update) {})
	if appErr != nil {
		t.Fatalf("runRemux mkv failed: %#v", appErr)
	}
	wantMKV := filepath.Join(dir, "sample.dubbed.mkv")
	if res.OutputPath != wantMKV {
		t.Fatalf("OutputPath = %q, want %q", res.OutputPath, wantMKV)
	}
	raw, err := os.ReadFile(wantMKV)
	if err != nil || !strings.Contains(string(raw), "remuxed") {
		t.Fatalf("expected fake remuxed output at %s, got %q err=%v", wantMKV, raw, err)
	}

	// Refuse overwrite when overwrite=false.
	if _, appErr := runner.runRemux(context.Background(), CreateRequest{
		Type:         "remux",
		InputPath:    video,
		SubtitlePath: sub,
		OutputPath:   wantMKV,
		OutputFormat: "mkv",
	}, func(Update) {}); appErr == nil || appErr.Code != fserrors.CodeOutputExists {
		t.Fatalf("expected CodeOutputExists when overwrite is false, got %#v", appErr)
	}
}
