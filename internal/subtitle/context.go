package subtitle

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	defaultCJKMaxCPS   = 14.0
	defaultOtherMaxCPS = 22.0
	maxDuplicateGapSec = 2.5
)

// ContextOptions configures pure-Go Layer 1 subtitle context rules.
type ContextOptions struct {
	Lang               string
	DropHallucinations bool
	CollapseLoops      bool
	MaxCPS             float64
}

// ContextReport summarizes Layer 1 cleaning actions and readability warnings.
type ContextReport struct {
	DroppedHallucinations int      `json:"dropped_hallucinations"`
	CollapsedLoops        int      `json:"collapsed_loops"`
	HighCPSCues           int      `json:"high_cps_cues"`
	Warnings              []string `json:"warnings,omitempty"`
}

// DefaultContextOptions returns the standard Layer 1 subtitle rules for lang.
func DefaultContextOptions(lang string) ContextOptions {
	return ContextOptions{
		Lang:               lang,
		DropHallucinations: true,
		CollapseLoops:      true,
	}
}

var exactHallucinations = map[string]struct{}{
	"thank you for watching":               {},
	"thanks for watching":                  {},
	"thank you so much for watching":       {},
	"thanks for watching this video":       {},
	"please subscribe":                     {},
	"please like and subscribe":            {},
	"subscribe to my channel":              {},
	"subtitles by":                         {},
	"translated by":                        {},
	"captioned by":                         {},
	"amara.org":                            {},
	"subtitles by the amara.org community": {},
	"music":                                {},
	"music playing":                        {},
	"applause":                             {},
	"laughter":                             {},
	"silence":                              {},
	"inaudible":                            {},
	"请不吝点赞":                                {},
	"点赞关注":                                 {},
	"订阅转发":                                 {},
	"感谢观看":                                 {},
	"感谢收看":                                 {},
	"谢谢观看":                                 {},
	"谢谢收看":                                 {},
	"字幕由":                                  {},
	"字幕提供":                                 {},
	"请订阅":                                  {},
	"请点赞订阅":                                {},
	"欢迎订阅":                                 {},
	"中文字幕由":                                {},
	"谢谢大家":                                 {},
	"请不吝点赞 订阅 转发 打赏支持明镜与点点栏目": {},
	"ご視聴ありがとうございました":          {},
	"ご視聴ありがとうございます":           {},
	"チャンネル登録":                 {},
	"チャンネル登録よろしくお願いします":       {},
	"高評価よろしくお願いします":           {},
	"字幕作成": {},
}

// ApplyContextRules cleans hallucinations, stutter loops, and formatting noise idempotently.
func ApplyContextRules(segments []Segment, opts ContextOptions) ([]Segment, ContextReport) {
	if len(segments) == 0 {
		return nil, ContextReport{}
	}

	var report ContextReport
	cleaned := make([]Segment, 0, len(segments))

	for _, src := range segments {
		seg := cloneSegment(src)
		seg.Text = normalizeCueText(seg.Text)
		if seg.Text == "" {
			continue
		}

		if opts.DropHallucinations && isHallucinationCue(seg.Text) {
			report.DroppedHallucinations++
			continue
		}

		if opts.CollapseLoops {
			collapsed, count := collapseIntraCueLoops(seg.Text)
			if count > 0 {
				seg.Text = normalizeCueText(collapsed)
				report.CollapsedLoops += count
			}
		}

		if opts.CollapseLoops && len(cleaned) > 0 {
			prev := &cleaned[len(cleaned)-1]
			gap := seg.StartSec - prev.EndSec
			if gap >= -0.001 && gap <= maxDuplicateGapSec && sameCueText(prev.Text, seg.Text) {
				if seg.EndSec > prev.EndSec {
					prev.EndSec = seg.EndSec
				}
				report.CollapsedLoops++
				continue
			}
		}

		cleaned = append(cleaned, seg)
	}

	for i, seg := range cleaned {
		limit := resolveCPSLimit(seg.Text, opts)
		duration := seg.EndSec - seg.StartSec
		if duration <= 0 {
			continue
		}
		cps := float64(visibleRuneCount(seg.Text)) / duration
		if cps > limit {
			report.HighCPSCues++
			report.Warnings = append(report.Warnings, fmt.Sprintf("Cue %d exceeds reading speed (%.1f CPS > %.1f)", i+1, cps, limit))
		}
	}

	return cleaned, report
}

// ApplyStartMicroLead shifts cue start timestamps earlier by leadSec without crossing 0 or previous cues.
func ApplyStartMicroLead(segments []Segment, leadSec float64) ([]Segment, int) {
	if len(segments) == 0 {
		return nil, 0
	}
	out := make([]Segment, len(segments))
	moved := 0
	for i, src := range segments {
		seg := cloneSegment(src)
		if leadSec > 0 && !math.IsNaN(seg.StartSec) && !math.IsInf(seg.StartSec, 0) {
			minStart := 0.0
			if i > 0 {
				minStart = out[i-1].EndSec
			}
			shifted := seg.StartSec - leadSec
			if shifted < minStart {
				shifted = minStart
			}
			if shifted < seg.StartSec-1e-9 {
				seg.StartSec = shifted
				moved++
			}
		}
		out[i] = seg
	}
	return out, moved
}

func cloneSegment(src Segment) Segment {
	seg := src
	if len(src.Words) > 0 {
		seg.Words = make([]Word, len(src.Words))
		copy(seg.Words, src.Words)
	}
	return seg
}

func normalizeCueText(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	rawLines := strings.Split(normalized, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		trimmed := collapseHorizontalSpaces(line)
		trimmed = normalizeDuplicatePunctuation(trimmed)
		trimmed = strings.TrimSpace(trimmed)
		if trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return strings.Join(lines, "\n")
}

func collapseHorizontalSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) && r != '\n' {
			if !inSpace && b.Len() > 0 {
				b.WriteByte(' ')
			}
			inSpace = true
			continue
		}
		inSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func normalizeDuplicatePunctuation(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	var prev rune
	for _, r := range s {
		if isCollapsiblePunct(r) && r == prev {
			continue
		}
		b.WriteRune(r)
		prev = r
	}
	return b.String()
}

func isCollapsiblePunct(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '、', ',', '!', '?':
		return true
	default:
		return false
	}
}

func isHallucinationCue(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return true
	}
	lowerRaw := strings.ToLower(trimmed)
	switch lowerRaw {
	case "[music]", "(music)", "[applause]", "(applause)", "[laughter]", "(laughter)", "[silence]", "(silence)", "【音乐】", "[音乐]", "(音乐)":
		return true
	}
	if isOnlySymbolsOrSpace(trimmed) {
		return true
	}

	key := normalizeHallucinationKey(trimmed)
	if key == "" {
		return true
	}
	if _, ok := exactHallucinations[key]; ok {
		return true
	}
	// Bounded short watermark prefixes only (never drop real multi-clause dialogue).
	if (strings.HasPrefix(key, "subtitles by ") || strings.HasPrefix(key, "translated by ")) && utf8.RuneCountInString(key) <= 48 {
		return true
	}
	if (strings.HasPrefix(key, "字幕由") || strings.HasPrefix(key, "中文字幕由")) && utf8.RuneCountInString(key) <= 24 {
		return true
	}
	if strings.HasPrefix(key, "请不吝点赞") && utf8.RuneCountInString(key) <= 32 {
		return true
	}
	return false
}

func isOnlySymbolsOrSpace(s string) bool {
	hasContent := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			hasContent = true
			break
		}
	}
	return !hasContent
}

func normalizeHallucinationKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	return collapseHorizontalSpaces(s)
}

func collapseIntraCueLoops(text string) (string, int) {
	lines := strings.Split(text, "\n")
	totalCollapsed := 0
	for i, line := range lines {
		updated, count := collapseLineWordLoops(line)
		totalCollapsed += count
		updated, clauseCount := collapseLineClauseLoops(updated)
		totalCollapsed += clauseCount
		lines[i] = updated
	}
	return strings.Join(lines, "\n"), totalCollapsed
}

func collapseLineWordLoops(line string) (string, int) {
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return line, 0
	}
	kept := make([]string, 0, len(fields))
	collapsed := 0
	i := 0
	for i < len(fields) {
		key := normalizeWordToken(fields[i])
		j := i + 1
		if key != "" {
			for j < len(fields) && normalizeWordToken(fields[j]) == key {
				j++
			}
		}
		runLen := j - i
		if runLen >= 3 {
			kept = append(kept, fields[i])
			collapsed += runLen - 1
		} else {
			kept = append(kept, fields[i:j]...)
		}
		i = j
	}
	if collapsed == 0 {
		return line, 0
	}
	return strings.Join(kept, " "), collapsed
}

func normalizeWordToken(token string) string {
	trimmed := strings.TrimFunc(strings.ToLower(token), func(r rune) bool {
		return unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	return trimmed
}

func collapseLineClauseLoops(line string) (string, int) {
	type clausePart struct {
		text string
		sep  string
	}
	var parts []clausePart
	var cur strings.Builder
	for _, r := range line {
		if r == '，' || r == '、' || r == ',' {
			parts = append(parts, clausePart{text: strings.TrimSpace(cur.String()), sep: string(r)})
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 || len(parts) > 0 {
		parts = append(parts, clausePart{text: strings.TrimSpace(cur.String()), sep: ""})
	}
	if len(parts) < 3 {
		return line, 0
	}

	var kept []clausePart
	collapsed := 0
	i := 0
	for i < len(parts) {
		key := strings.ToLower(parts[i].text)
		j := i + 1
		if key != "" && utf8.RuneCountInString(key) <= 16 {
			for j < len(parts) && strings.ToLower(parts[j].text) == key {
				j++
			}
		}
		runLen := j - i
		if runLen >= 3 {
			// Keep the first clause with the trailing separator of the final dropped element if needed.
			chosen := parts[i]
			if parts[j-1].sep == "" {
				chosen.sep = ""
			} else {
				chosen.sep = parts[j-1].sep
			}
			kept = append(kept, chosen)
			collapsed += runLen - 1
		} else {
			kept = append(kept, parts[i:j]...)
		}
		i = j
	}
	if collapsed == 0 {
		return line, 0
	}

	var out strings.Builder
	for idx, p := range kept {
		if idx > 0 && p.text != "" && needsSpaceAfterClauseSep(kept[idx-1].sep, p.text) {
			out.WriteByte(' ')
		}
		out.WriteString(p.text)
		out.WriteString(p.sep)
	}
	return strings.TrimSpace(out.String()), collapsed
}

func needsSpaceAfterClauseSep(sep, nextText string) bool {
	if sep != "," {
		return false
	}
	r, _ := utf8.DecodeRuneInString(nextText)
	return r != utf8.RuneError && r < unicode.MaxASCII
}

func sameCueText(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func resolveCPSLimit(text string, opts ContextOptions) float64 {
	if opts.MaxCPS > 0 {
		return opts.MaxCPS
	}
	if isCJKDominant(text, opts.Lang) {
		return defaultCJKMaxCPS
	}
	return defaultOtherMaxCPS
}

func isCJKDominant(text, lang string) bool {
	cjk := 0
	latin := 0
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			cjk++
		case unicode.IsLetter(r):
			latin++
		}
	}
	if cjk == 0 {
		return false
	}
	lowerLang := strings.ToLower(strings.TrimSpace(lang))
	if strings.HasPrefix(lowerLang, "zh") || strings.HasPrefix(lowerLang, "ja") || strings.HasPrefix(lowerLang, "ko") {
		return cjk >= latin
	}
	return cjk >= latin
}

func visibleRuneCount(text string) int {
	count := 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		count++
	}
	return count
}
