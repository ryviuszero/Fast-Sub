// Package translate provides native Go subtitle parsing and translation providers.
package translate

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	ModeReplace   = "replace"
	ModeBilingual = "bilingual"
)

// Cue represents one parsed SRT subtitle block.
type Cue struct {
	Index  int
	Timing string
	Text   string
}

// PlainTextLine tracks original line boundaries for plain-text translation.
type PlainTextLine struct {
	Text         string
	Translatable bool
}

// ParseSRT parses SRT content into sequential subtitle cues.
func ParseSRT(raw string) []Cue {
	normalized := normalizeNewlines(strings.TrimPrefix(raw, "\uFEFF"))
	lines := strings.Split(normalized, "\n")
	var blocks [][]string
	var current []string
	flush := func() {
		if len(current) > 0 {
			blocks = append(blocks, current)
			current = nil
		}
	}
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		current = append(current, line)
	}
	flush()

	cues := make([]Cue, 0, len(blocks))
	for _, block := range blocks {
		timingIdx := -1
		for i, line := range block {
			if strings.Contains(line, " --> ") {
				timingIdx = i
				break
			}
		}
		if timingIdx < 0 || timingIdx+1 >= len(block) {
			continue
		}
		var textLines []string
		for _, line := range block[timingIdx+1:] {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				textLines = append(textLines, trimmed)
			}
		}
		if len(textLines) == 0 {
			continue
		}
		cues = append(cues, Cue{
			Index:  len(cues) + 1,
			Timing: strings.TrimSpace(block[timingIdx]),
			Text:   strings.Join(textLines, "\n"),
		})
	}
	return cues
}

// RenderSRT renders cues and translations back into an SRT document.
func RenderSRT(cues []Cue, translations map[int]string, mode string) string {
	var out strings.Builder
	written := 0
	for _, cue := range cues {
		orig := strings.TrimSpace(cue.Text)
		trans := strings.TrimSpace(translations[cue.Index])
		text := ""
		if mode == ModeBilingual {
			switch {
			case orig != "" && trans != "":
				text = orig + "\n" + trans
			case orig != "":
				text = orig
			default:
				text = trans
			}
		} else {
			if trans != "" {
				text = trans
			} else {
				text = orig
			}
		}
		if text == "" {
			continue
		}
		written++
		fmt.Fprintf(&out, "%d\n%s\n%s\n\n", written, cue.Timing, text)
	}
	return out.String()
}

// ParsePlainTextLines splits plain text into lines and translatable cues without stripping numeric lines.
func ParsePlainTextLines(raw string) ([]PlainTextLine, []Cue) {
	normalized := normalizeNewlines(strings.TrimPrefix(raw, "\uFEFF"))
	parts := strings.Split(normalized, "\n")
	layout := make([]PlainTextLine, 0, len(parts))
	cues := make([]Cue, 0, len(parts))
	for _, line := range parts {
		trimmed := strings.TrimSpace(line)
		translatable := trimmed != ""
		layout = append(layout, PlainTextLine{
			Text:         trimmed,
			Translatable: translatable,
		})
		if translatable {
			cues = append(cues, Cue{
				Index: len(cues) + 1,
				Text:  trimmed,
			})
		}
	}
	return layout, cues
}

// RenderPlainTextLines renders translated cues back into their original plain-text line layout.
func RenderPlainTextLines(layout []PlainTextLine, cues []Cue, translations map[int]string) string {
	lines := make([]string, 0, len(layout))
	cueIdx := 0
	for _, line := range layout {
		if !line.Translatable {
			lines = append(lines, "")
			continue
		}
		if cueIdx < len(cues) {
			cue := cues[cueIdx]
			cueIdx++
			if translated := CollapseLines(translations[cue.Index]); translated != "" {
				lines = append(lines, translated)
				continue
			}
		}
		lines = append(lines, line.Text)
	}
	return strings.Join(lines, "\n")
}

// CollapseLines joins multi-line text with single spaces for line-oriented plain-text output.
func CollapseLines(text string) string {
	normalized := normalizeNewlines(text)
	parts := strings.Split(normalized, "\n")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return strings.TrimSpace(strings.Join(kept, " "))
}

// ParseCueIndex extracts an integer cue index if needed by callers.
func ParseCueIndex(raw string) (int, bool) {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	return v, err == nil && v > 0
}

// WriteAtomic writes content to target using a same-directory temp file and rename.
func WriteAtomic(target string, content []byte) error {
	dir := filepath.Dir(target)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(dir, ".fast-sub-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func normalizeNewlines(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}
