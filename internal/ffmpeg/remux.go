package ffmpeg

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	fserrors "fast-sub/internal/errors"
	"fast-sub/internal/paths"
)

// RemuxOptions configures zero-transcode lossless container remuxing.
type RemuxOptions struct {
	Format        string // "mkv" (default) or "mp4"
	SubtitleLang  string
	SubtitleTitle string
	DubAudioPath  string
	DubAudioLang  string
	DubAudioTitle string
	Timeout       time.Duration
}

// NormalizeRemuxFormat validates and normalizes an export container format.
func NormalizeRemuxFormat(value string) (string, error) {
	cleaned := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(value), "."))
	switch cleaned {
	case "", "mkv", "matroska":
		return "mkv", nil
	case "mp4":
		return "mp4", nil
	default:
		return "", fmt.Errorf("unsupported remux format %q (expected mkv or mp4)", value)
	}
}

// Remux losslessly packages video (-c:v copy) with subtitle and/or dubbed audio tracks.
func (r Runner) Remux(ctx context.Context, inputVideo, subtitlePath, output string, options RemuxOptions) (ExtractResult, *fserrors.AppError) {
	var empty ExtractResult
	if err := paths.ValidateInputFile(inputVideo); err != nil {
		return empty, fserrors.New(fserrors.CodeInvalidInput, "input", err.Error(), "", nil)
	}
	subtitlePath = strings.TrimSpace(subtitlePath)
	options.DubAudioPath = strings.TrimSpace(options.DubAudioPath)
	if subtitlePath == "" && options.DubAudioPath == "" {
		return empty, fserrors.New(fserrors.CodeInvalidInput, "remuxing", "at least one subtitle_path or dub_audio_path is required.", "Provide a subtitle file or dubbed audio track.", nil)
	}
	if subtitlePath != "" {
		if err := paths.ValidateInputFile(subtitlePath); err != nil {
			return empty, fserrors.New(fserrors.CodeInvalidInput, "remuxing", err.Error(), "Choose an existing subtitle file.", nil)
		}
	}
	if options.DubAudioPath != "" {
		if err := paths.ValidateInputFile(options.DubAudioPath); err != nil {
			return empty, fserrors.New(fserrors.CodeInvalidInput, "remuxing", err.Error(), "Choose an existing dubbed audio file.", nil)
		}
	}
	if strings.TrimSpace(output) == "" {
		return empty, fserrors.New(fserrors.CodeInvalidInput, "rendering", "output_path is required.", "", nil)
	}
	format, fmtErr := NormalizeRemuxFormat(options.Format)
	if fmtErr != nil {
		return empty, fserrors.New(fserrors.CodeInvalidInput, "remuxing", fmtErr.Error(), "Choose mkv or mp4 export format.", nil)
	}
	options.Format = format

	ffmpegPath, err := LookPath(r.FFmpegName)
	if err != nil {
		return empty, fserrors.MissingDependency("remuxing", "ffmpeg")
	}

	timeout := options.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Hour
	}
	tmp := paths.TempOutputPath(output)
	_ = os.Remove(tmp)
	defer os.Remove(tmp)

	remuxCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	args, argsErr := remuxArgs(inputVideo, subtitlePath, tmp, options)
	if argsErr != nil {
		return empty, fserrors.New(fserrors.CodeInvalidInput, "remuxing", argsErr.Error(), "", nil)
	}
	completed := runCommand(remuxCtx, ffmpegPath, args, r.tailLimit())
	elapsed := time.Since(started).Seconds()
	if completed.Err != nil {
		details := map[string]any{"exit_code": completed.ExitCode}
		if completed.Stderr != "" {
			details["stderr_tail"] = completed.Stderr
		}
		return empty, fserrors.New(
			fserrors.CodeFFmpegFailed,
			"remuxing",
			"ffmpeg failed: "+processMessage(completed),
			"Check that the video, subtitle file, and output path are valid.",
			details,
		)
	}
	if err := os.Rename(tmp, output); err != nil {
		return empty, fserrors.New(fserrors.CodeInvalidInput, "rendering", "rename remuxed media: "+err.Error(), "", nil)
	}
	return ExtractResult{
		InputPath:  inputVideo,
		OutputPath: output,
		ElapsedSec: elapsed,
	}, nil
}

func remuxArgs(inputVideo, subtitlePath, output string, options RemuxOptions) ([]string, error) {
	format, err := NormalizeRemuxFormat(options.Format)
	if err != nil {
		return nil, err
	}
	args := []string{
		"-y",
		"-hide_banner",
		"-nostdin",
		"-loglevel", "error",
		"-i", inputVideo,
	}
	nextInput := 1
	subInput := -1
	dubInput := -1
	if strings.TrimSpace(subtitlePath) != "" {
		args = append(args, "-i", subtitlePath)
		subInput = nextInput
		nextInput++
	}
	if strings.TrimSpace(options.DubAudioPath) != "" {
		args = append(args, "-i", options.DubAudioPath)
		dubInput = nextInput
		nextInput++
	}

	args = append(args, "-map", "0:v:0", "-map", "0:a?")
	if dubInput >= 0 {
		args = append(args, "-map", fmt.Sprintf("%d:a:0", dubInput))
	}
	if subInput >= 0 {
		args = append(args, "-map", fmt.Sprintf("%d:0", subInput))
	}

	args = append(args, "-c:v", "copy")
	if format == "mp4" && dubInput >= 0 && needsAACTranscodeForMP4(options.DubAudioPath) {
		args = append(args, "-c:a:0", "copy", "-c:a:1", "aac")
	} else {
		args = append(args, "-c:a", "copy")
	}

	if subInput >= 0 {
		if format == "mp4" {
			args = append(args, "-c:s", "mov_text")
		} else {
			args = append(args, "-c:s", "srt")
		}
		if lang := strings.TrimSpace(options.SubtitleLang); lang != "" {
			args = append(args, "-metadata:s:s:0", "language="+lang)
		}
		if title := strings.TrimSpace(options.SubtitleTitle); title != "" {
			args = append(args, "-metadata:s:s:0", "title="+title)
		}
		args = append(args, "-disposition:s:0", "default")
	}
	if dubInput >= 0 {
		if lang := strings.TrimSpace(options.DubAudioLang); lang != "" {
			args = append(args, "-metadata:s:a:1", "language="+lang)
		}
		if title := strings.TrimSpace(options.DubAudioTitle); title != "" {
			args = append(args, "-metadata:s:a:1", "title="+title)
		}
	}

	if format == "mp4" {
		args = append(args, "-movflags", "+faststart", "-f", "mp4")
	} else {
		args = append(args, "-f", "matroska")
	}
	args = append(args, output)
	return args, nil
}

func needsAACTranscodeForMP4(audioPath string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(audioPath))) {
	case ".wav", ".flac", ".aiff", ".aif":
		return true
	default:
		return false
	}
}
