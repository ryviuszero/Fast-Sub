package daemon

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	appconfig "fast-sub/internal/config"
	fserrors "fast-sub/internal/errors"
	"fast-sub/internal/paths"
	"fast-sub/internal/subtitle"
	"fast-sub/internal/translate"
)

const maxStudioSubtitleBytes int64 = 10 << 20

type studioCuePayload struct {
	Index    int     `json:"index"`
	Timing   string  `json:"timing"`
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
	Text     string  `json:"text"`
}

type readSubtitleRequest struct {
	Path string `json:"path"`
}

type writeSubtitleRequest struct {
	Path      string             `json:"path"`
	Cues      []studioCuePayload `json:"cues"`
	Content   string             `json:"content"`
	Overwrite bool               `json:"overwrite"`
}

type polishSubtitlesRequest struct {
	Mode            string             `json:"mode"`
	Preset          string             `json:"preset"`
	TargetLanguage  string             `json:"target_language"`
	Glossary        map[string]string  `json:"glossary"`
	BaseURL         string             `json:"base_url"`
	Model           string             `json:"model"`
	APIKeySecretRef string             `json:"api_key_secret_ref"`
	APIKey          string             `json:"api_key,omitempty"`
	Cues            []studioCuePayload `json:"cues"`
}

type polishSubtitleItem struct {
	Index   int    `json:"index"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Changed bool   `json:"changed"`
}

func (s *Server) handleSubtitleRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusNotFound, unknownRoute())
		return
	}
	var req readSubtitleRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "subtitles_read", "request body is invalid JSON.", "", nil))
		return
	}
	cleaned, _, appErr := validateStudioSubtitlePath(req.Path, "subtitles_read")
	if appErr != nil {
		writeAppError(w, appErr)
		return
	}
	if err := paths.ValidateInputFile(cleaned); err != nil {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "subtitles_read", err.Error(), "Choose an existing .srt, .vtt, or .txt subtitle file.", nil))
		return
	}
	info, err := os.Stat(cleaned)
	if err != nil {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "subtitles_read", err.Error(), "", nil))
		return
	}
	if info.Size() > maxStudioSubtitleBytes {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "subtitles_read", "subtitle file exceeds 10 MiB limit.", "", nil))
		return
	}

	rawBytes, err := os.ReadFile(cleaned)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fserrors.New(fserrors.CodeInvalidInput, "subtitles_read", err.Error(), "", nil))
		return
	}
	raw := string(rawBytes)
	parsed := translate.ParseSRT(raw)
	cues := make([]studioCuePayload, 0, len(parsed))
	durationSec := 0.0
	for i, cue := range parsed {
		startSec, endSec, ok := parseSRTTimingRange(cue.Timing)
		if !ok {
			startSec = float64(i) * 2.0
			endSec = startSec + 1.8
		}
		if endSec > durationSec {
			durationSec = endSec
		}
		cues = append(cues, studioCuePayload{
			Index:    cue.Index,
			Timing:   cue.Timing,
			StartSec: startSec,
			EndSec:   endSec,
			Text:     cue.Text,
		})
	}
	if len(cues) == 0 && strings.EqualFold(filepath.Ext(cleaned), ".txt") {
		_, plainCues := translate.ParsePlainTextLines(raw)
		for i, cue := range plainCues {
			startSec := float64(i) * 2.0
			endSec := startSec + 1.8
			durationSec = endSec
			cues = append(cues, studioCuePayload{
				Index:    cue.Index,
				Timing:   formatSRTTimingRange(startSec, endSec),
				StartSec: startSec,
				EndSec:   endSec,
				Text:     cue.Text,
			})
		}
	}

	writeOK(w, map[string]any{
		"path":         cleaned,
		"raw":          raw,
		"cues":         cues,
		"duration_sec": durationSec,
	})
}

func (s *Server) handleSubtitleWrite(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusNotFound, unknownRoute())
		return
	}
	var req writeSubtitleRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxStudioSubtitleBytes))
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "subtitles_write", "request body is invalid JSON.", "", nil))
		return
	}
	cleaned, ext, appErr := validateStudioSubtitlePath(req.Path, "subtitles_write")
	if appErr != nil {
		writeAppError(w, appErr)
		return
	}
	if !req.Overwrite {
		if _, err := os.Stat(cleaned); err == nil {
			writeAppError(w, fserrors.New(fserrors.CodeOutputExists, "subtitles_write", "output already exists: "+cleaned, "Pass overwrite=true or choose another path.", nil))
			return
		}
	}

	var rendered string
	segments := 0
	if len(req.Cues) > 0 {
		tCues := make([]translate.Cue, 0, len(req.Cues))
		for i, item := range req.Cues {
			text := strings.TrimSpace(item.Text)
			if text == "" {
				continue
			}
			idx := item.Index
			if idx <= 0 {
				idx = i + 1
			}
			timing := strings.TrimSpace(item.Timing)
			if timing == "" {
				start := math.Max(0, item.StartSec)
				end := item.EndSec
				if end <= start {
					end = start + 1.5
				}
				timing = formatSRTTimingRange(start, end)
			}
			tCues = append(tCues, translate.Cue{
				Index:  idx,
				Timing: timing,
				Text:   text,
			})
		}
		segments = len(tCues)
		rendered = translate.RenderSRT(tCues, nil, translate.ModeReplace)
		if ext == ".vtt" && !strings.HasPrefix(rendered, "WEBVTT") {
			rendered = "WEBVTT\n\n" + rendered
		}
	} else if strings.TrimSpace(req.Content) != "" {
		rendered = req.Content
		segments = len(translate.ParseSRT(rendered))
	} else {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "subtitles_write", "cues or content is required.", "", nil))
		return
	}

	dir := filepath.Dir(cleaned)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			writeError(w, http.StatusInternalServerError, fserrors.New(fserrors.CodePermissionDenied, "subtitles_write", err.Error(), "", nil))
			return
		}
	}
	tmp := paths.TempOutputPath(cleaned)
	if err := os.WriteFile(tmp, []byte(rendered), 0o600); err != nil {
		_ = os.Remove(tmp)
		writeError(w, http.StatusInternalServerError, fserrors.New(fserrors.CodePermissionDenied, "subtitles_write", err.Error(), "", nil))
		return
	}
	if err := os.Rename(tmp, cleaned); err != nil {
		_ = os.Remove(tmp)
		writeError(w, http.StatusInternalServerError, fserrors.New(fserrors.CodePermissionDenied, "subtitles_write", err.Error(), "", nil))
		return
	}

	writeOK(w, map[string]any{
		"path":          cleaned,
		"segments":      segments,
		"bytes_written": len([]byte(rendered)),
	})
}

func (s *Server) handleSubtitlePolish(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusNotFound, unknownRoute())
		return
	}
	var req polishSubtitlesRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxStudioSubtitleBytes))
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "polishing", "request body is invalid JSON.", "", nil))
		return
	}
	if strings.TrimSpace(req.APIKey) != "" {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "polishing", "raw api_key is not accepted; use api_key_secret_ref.", "Save credentials via /v1/secrets first.", nil))
		return
	}
	if len(req.Cues) == 0 {
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "polishing", "cues must not be empty.", "", nil))
		return
	}

	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = "local_rules"
	}
	preset := strings.TrimSpace(req.Preset)
	if preset == "" {
		preset = translate.PolishPresetNatural
	}
	switch preset {
	case translate.PolishPresetNatural, translate.PolishPresetAnime, translate.PolishPresetDubCompact:
	default:
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "polishing", fmt.Sprintf("unsupported polish preset: %s", preset), "Choose natural, anime, or dub_compact.", nil))
		return
	}

	switch mode {
	case "local_rules":
		polished, report := applyLayer1PolishToCues(req.Cues, req.TargetLanguage)
		warnings := report.Warnings
		if warnings == nil {
			warnings = []string{}
		}
		writeOK(w, map[string]any{
			"mode":     mode,
			"preset":   preset,
			"polished": polished,
			"warnings": warnings,
			"report":   report,
		})
		return

	case "local_ollama", "api_byok":
		baseURL := strings.TrimSpace(req.BaseURL)
		model := strings.TrimSpace(req.Model)
		apiKey := ""

		if mode == "local_ollama" {
			if baseURL == "" {
				baseURL = translate.DefaultOllamaBaseURL
			}
			if model == "" {
				model = "qwen2.5:7b"
			}
		} else {
			chatCfg := s.resolveChatProviderConfig()
			if baseURL == "" {
				baseURL = strings.TrimSpace(chatCfg.BaseURL)
			}
			if baseURL == "" {
				baseURL = "https://api.openai.com/v1"
			}
			if model == "" {
				model = strings.TrimSpace(chatCfg.Model)
			}
			if ref := strings.TrimSpace(req.APIKeySecretRef); ref != "" {
				secret, appErr := s.secrets.consume(ref, "api-openai-chat")
				if appErr != nil {
					writeAppError(w, appErr)
					return
				}
				apiKey = secret
			} else {
				for _, candidateEnv := range []string{chatCfg.APIKeyEnv, "FAST_SUB_OPENAI_CHAT_API_KEY", "OPENAI_API_KEY"} {
					if key := strings.TrimSpace(candidateEnv); key != "" {
						if envVal := strings.TrimSpace(os.Getenv(key)); envVal != "" {
							apiKey = envVal
							break
						}
					}
				}
			}
		}

		tCues := make([]translate.Cue, 0, len(req.Cues))
		origOrder := make([]studioCuePayload, 0, len(req.Cues))
		for i, c := range req.Cues {
			idx := c.Index
			if idx <= 0 {
				idx = i + 1
			}
			c.Index = idx
			origOrder = append(origOrder, c)
			tCues = append(tCues, translate.Cue{
				Index:  idx,
				Timing: c.Timing,
				Text:   c.Text,
			})
		}

		polishedMap, warnings, appErr := translate.PolishCues(r.Context(), tCues, translate.PolishOptions{
			BaseURL:    baseURL,
			APIKey:     apiKey,
			Model:      model,
			TargetLang: req.TargetLanguage,
			Preset:     preset,
			Glossary:   req.Glossary,
		})
		if appErr != nil {
			writeAppError(w, appErr)
			return
		}
		if warnings == nil {
			warnings = []string{}
		}

		items := make([]polishSubtitleItem, 0, len(origOrder))
		for _, c := range origOrder {
			before := strings.TrimSpace(c.Text)
			after := before
			if candidate, ok := polishedMap[c.Index]; ok && strings.TrimSpace(candidate) != "" {
				after = strings.TrimSpace(candidate)
			}
			items = append(items, polishSubtitleItem{
				Index:   c.Index,
				Before:  before,
				After:   after,
				Changed: after != before,
			})
		}
		writeOK(w, map[string]any{
			"mode":     mode,
			"preset":   preset,
			"polished": items,
			"warnings": warnings,
		})
		return

	default:
		writeError(w, http.StatusBadRequest, fserrors.New(fserrors.CodeInvalidInput, "polishing", fmt.Sprintf("unsupported polish mode: %s", mode), "Choose local_rules, local_ollama, or api_byok.", nil))
	}
}

func applyLayer1PolishToCues(cues []studioCuePayload, targetLang string) ([]polishSubtitleItem, subtitle.ContextReport) {
	opts := subtitle.DefaultContextOptions(targetLang)
	segments := make([]subtitle.Segment, len(cues))
	origIndices := make([]int, len(cues))
	for i, c := range cues {
		idx := c.Index
		if idx <= 0 {
			idx = i + 1
		}
		origIndices[i] = idx
		start := math.Max(0, c.StartSec)
		end := c.EndSec
		if end <= start {
			start = float64(i) * 3.0
			end = start + 1.5
		}
		// Preserve index tag in an uninspected Words entry so exact per-cue drops and collapses remain unambiguous.
		segments[i] = subtitle.Segment{
			StartSec: start,
			EndSec:   end,
			Text:     c.Text,
			Words:    []subtitle.Word{{Text: strconv.Itoa(idx)}},
		}
	}

	cleaned, report := subtitle.ApplyContextRules(segments, opts)
	byIndex := make(map[int]string, len(cleaned))
	for _, seg := range cleaned {
		if len(seg.Words) > 0 {
			if idx, err := strconv.Atoi(seg.Words[0].Text); err == nil {
				byIndex[idx] = seg.Text
			}
		}
	}

	items := make([]polishSubtitleItem, 0, len(cues))
	for i, c := range cues {
		idx := origIndices[i]
		before := strings.TrimSpace(c.Text)
		after, kept := byIndex[idx]
		if !kept {
			after = ""
		}
		items = append(items, polishSubtitleItem{
			Index:   idx,
			Before:  before,
			After:   after,
			Changed: !kept || after != before,
		})
	}
	return items, report
}

func (s *Server) resolveChatProviderConfig() appconfig.OpenAIProviderConfig {
	loaded, _, _ := appconfig.Load(s.cfg.ConfigPath, nil)
	cfg := openAIProviderConfig(loaded, "api-openai-chat")
	view := s.currentConfigView()
	if raw, ok := view.APIProviders["api-openai-chat"].(map[string]any); ok {
		cfg = openAIProviderConfigFromMap("api-openai-chat", raw, cfg)
	} else if view.OpenAICompatible != nil {
		cfg = openAIConfigFromView(view, cfg)
	}
	return cfg
}

func validateStudioSubtitlePath(rawPath, stage string) (string, string, *fserrors.AppError) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || strings.ContainsRune(trimmed, 0) {
		return "", "", fserrors.New(fserrors.CodeInvalidInput, stage, "valid subtitle path is required.", "", nil)
	}
	cleaned := filepath.Clean(trimmed)
	ext := strings.ToLower(filepath.Ext(cleaned))
	switch ext {
	case ".srt", ".vtt", ".txt":
		return cleaned, ext, nil
	default:
		return "", "", fserrors.New(fserrors.CodeInvalidInput, stage, "subtitle path must end with .srt, .vtt, or .txt.", "Choose a supported subtitle file.", nil)
	}
}

func parseSRTTimingRange(timing string) (float64, float64, bool) {
	parts := strings.SplitN(timing, "-->", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	startToken := strings.Fields(strings.TrimSpace(parts[0]))
	endToken := strings.Fields(strings.TrimSpace(parts[1]))
	if len(startToken) == 0 || len(endToken) == 0 {
		return 0, 0, false
	}
	startSec, ok1 := parseTimestampSeconds(startToken[0])
	endSec, ok2 := parseTimestampSeconds(endToken[0])
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	return startSec, endSec, true
}

func parseTimestampSeconds(token string) (float64, bool) {
	norm := strings.ReplaceAll(strings.TrimSpace(token), ".", ",")
	mainAndMs := strings.SplitN(norm, ",", 2)
	hms := strings.Split(mainAndMs[0], ":")
	var hours, mins, secs int
	var err error
	switch len(hms) {
	case 3:
		hours, err = strconv.Atoi(hms[0])
		if err != nil {
			return 0, false
		}
		mins, err = strconv.Atoi(hms[1])
		if err != nil {
			return 0, false
		}
		secs, err = strconv.Atoi(hms[2])
		if err != nil {
			return 0, false
		}
	case 2:
		mins, err = strconv.Atoi(hms[0])
		if err != nil {
			return 0, false
		}
		secs, err = strconv.Atoi(hms[1])
		if err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	ms := 0
	if len(mainAndMs) == 2 {
		frac := mainAndMs[1]
		for len(frac) < 3 {
			frac += "0"
		}
		if len(frac) > 3 {
			frac = frac[:3]
		}
		ms, err = strconv.Atoi(frac)
		if err != nil {
			return 0, false
		}
	}
	return float64(hours*3600+mins*60+secs) + float64(ms)/1000.0, true
}

func formatSRTTimingRange(startSec, endSec float64) string {
	return formatSRTTimestamp(startSec) + " --> " + formatSRTTimestamp(endSec)
}

func formatSRTTimestamp(sec float64) string {
	totalMillis := int64(math.Round(math.Max(0, sec) * 1000))
	hours := totalMillis / 3600000
	totalMillis %= 3600000
	mins := totalMillis / 60000
	totalMillis %= 60000
	secs := totalMillis / 1000
	millis := totalMillis % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", hours, mins, secs, millis)
}
