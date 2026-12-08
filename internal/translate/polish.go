package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	fserrors "fast-sub/internal/errors"
)

const (
	PolishPresetNatural    = "natural"
	PolishPresetAnime      = "anime"
	PolishPresetDubCompact = "dub_compact"

	DefaultOllamaBaseURL = "http://127.0.0.1:11434/v1"
	defaultOllamaModel   = "qwen2.5:7b"
)

// PolishOptions configures Pure Go Layer 2 LLM subtitle context polishing via OpenAI-compatible or local Ollama endpoints.
type PolishOptions struct {
	BaseURL    string
	APIKey     string
	Model      string
	TargetLang string
	Preset     string
	Glossary   map[string]string
	BatchSize  int
	Timeout    time.Duration
	Client     *http.Client
	OnProgress func(done, total int)
}

// PolishCues polishes subtitle cues using a local Ollama server or a remote BYOK OpenAI-compatible endpoint.
func PolishCues(ctx context.Context, cues []Cue, opts PolishOptions) (map[int]string, []string, *fserrors.AppError) {
	if len(cues) == 0 {
		return map[int]string{}, nil, nil
	}

	baseURL := strings.TrimSpace(opts.BaseURL)
	if baseURL == "" {
		baseURL = DefaultOllamaBaseURL
	}
	parsedURL, err := url.Parse(baseURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || strings.TrimSpace(parsedURL.Host) == "" {
		return nil, nil, fserrors.New(
			fserrors.CodeInvalidInput,
			"polishing",
			"Subtitle polish base URL is invalid.",
			"Use http://127.0.0.1:11434/v1 for local Ollama or a valid HTTPS API endpoint.",
			nil,
		)
	}

	loopback := isLoopbackEndpoint(parsedURL)
	apiKey := strings.TrimSpace(opts.APIKey)
	if !loopback && apiKey == "" {
		return nil, nil, fserrors.New(
			fserrors.CodeMissingAPIKey,
			"polishing",
			"API key is required for non-local subtitle polishing endpoints.",
			"Configure your API key in Settings -> Providers or use local Ollama.",
			nil,
		)
	}

	model := strings.TrimSpace(opts.Model)
	if model == "" {
		if loopback {
			model = defaultOllamaModel
		} else {
			return nil, nil, fserrors.New(
				fserrors.CodeInvalidInput,
				"polishing",
				"Subtitle polish model name is required.",
				"Select a model name (for example gpt-4o-mini or deepseek-chat).",
				nil,
			)
		}
	}

	preset := strings.TrimSpace(opts.Preset)
	if preset == "" {
		preset = PolishPresetNatural
	}
	switch preset {
	case PolishPresetNatural, PolishPresetAnime, PolishPresetDubCompact:
	default:
		return nil, nil, fserrors.New(
			fserrors.CodeInvalidInput,
			"polishing",
			fmt.Sprintf("Unsupported context polish preset %q.", preset),
			"Choose one of natural, anime, or dub_compact.",
			nil,
		)
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 20
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}

	opts.BaseURL = strings.TrimRight(baseURL, "/")
	opts.APIKey = apiKey
	opts.Model = model
	opts.Preset = preset
	opts.BatchSize = batchSize
	opts.Timeout = timeout

	out := make(map[int]string, len(cues))
	var warnings []string
	var lastParseErr error
	completed := 0

	for start := 0; start < len(cues); start += batchSize {
		end := start + batchSize
		if end > len(cues) {
			end = len(cues)
		}
		batch := cues[start:end]
		if err := polishBatchWithSplit(ctx, client, opts, batch, out, &warnings, &lastParseErr); err != nil {
			var abortErr *chatHTTPAbortError
			if errors.As(err, &abortErr) {
				return nil, warnings, abortErr.appErr
			}
			return nil, warnings, fserrors.New(
				fserrors.CodeProviderUnavailable,
				"polishing",
				redactPolishSecret(err.Error(), opts.APIKey),
				"Verify the Ollama service or remote OpenAI-compatible API endpoint and retry.",
				nil,
			)
		}
		completed += len(batch)
		if opts.OnProgress != nil {
			opts.OnProgress(completed, len(cues))
		}
	}

	if len(cues) > 0 && len(out) == 0 {
		msg := "Context polish produced no updated cues."
		if lastParseErr != nil {
			msg = redactPolishSecret(lastParseErr.Error(), opts.APIKey)
		}
		return nil, warnings, fserrors.New(
			fserrors.CodeProviderUnavailable,
			"polishing",
			msg,
			"Check model JSON formatting or provider health and retry.",
			nil,
		)
	}

	return out, warnings, nil
}

func polishBatchWithSplit(
	ctx context.Context,
	client *http.Client,
	opts PolishOptions,
	batch []Cue,
	out map[int]string,
	warnings *[]string,
	lastParseErr *error,
) error {
	parsed, err := postPolishBatch(ctx, client, opts, batch)
	if err == nil {
		for id, text := range parsed {
			out[id] = text
		}
		return nil
	}
	var abortErr *chatHTTPAbortError
	if errors.As(err, &abortErr) {
		return abortErr
	}
	if len(batch) > 1 {
		mid := len(batch) / 2
		if mid < 1 {
			mid = 1
		}
		if errLeft := polishBatchWithSplit(ctx, client, opts, batch[:mid], out, warnings, lastParseErr); errLeft != nil {
			return errLeft
		}
		return polishBatchWithSplit(ctx, client, opts, batch[mid:], out, warnings, lastParseErr)
	}
	*lastParseErr = err
	*warnings = append(*warnings, fmt.Sprintf("Cue %d kept original text: %s", batch[0].Index, redactPolishSecret(err.Error(), opts.APIKey)))
	return nil
}

func postPolishBatch(ctx context.Context, client *http.Client, opts PolishOptions, batch []Cue) (map[int]string, error) {
	cuesPayload := make([]map[string]any, 0, len(batch))
	expectedIDs := make([]int, 0, len(batch))
	for _, cue := range batch {
		expectedIDs = append(expectedIDs, cue.Index)
		cuesPayload = append(cuesPayload, map[string]any{
			"id":   cue.Index,
			"text": cue.Text,
		})
	}

	userPayload, err := json.Marshal(map[string]any{
		"target_language": strings.TrimSpace(opts.TargetLang),
		"preset":          opts.Preset,
		"cues":            cuesPayload,
	})
	if err != nil {
		return nil, err
	}

	reqBody, err := json.Marshal(map[string]any{
		"model":       opts.Model,
		"temperature": 0.2,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": buildPolishSystemPrompt(opts.Preset, opts.TargetLang, opts.Glossary),
			},
			{
				"role":    "user",
				"content": string(userPayload),
			},
		},
	})
	if err != nil {
		return nil, err
	}

	endpoint := opts.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if opts.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+opts.APIKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := redactPolishSecret(snippet(body), opts.APIKey)
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return nil, &chatHTTPAbortError{appErr: fserrors.New(
				fserrors.CodeAPIFailed,
				"polishing",
				fmt.Sprintf("Polish endpoint rejected credentials (HTTP %d): %s", resp.StatusCode, detail),
				"Verify the configured API key and retry.",
				nil,
			)}
		case http.StatusBadRequest:
			return nil, &chatHTTPAbortError{appErr: fserrors.New(
				fserrors.CodeAPIFailed,
				"polishing",
				fmt.Sprintf("Polish endpoint rejected request (HTTP 400): %s", detail),
				"Verify the selected model name and endpoint URL.",
				nil,
			)}
		case http.StatusTooManyRequests:
			return nil, &chatHTTPAbortError{appErr: fserrors.New(
				fserrors.CodeProviderUnavailable,
				"polishing",
				fmt.Sprintf("Polish endpoint rate-limited the request (HTTP 429): %s", detail),
				"Wait briefly or lower concurrency and retry.",
				nil,
			)}
		default:
			return nil, fmt.Errorf("polish HTTP %d: %s", resp.StatusCode, detail)
		}
	}

	content, err := extractMessageContent(body)
	if err != nil {
		return nil, err
	}
	return ParseChatJSON(content, expectedIDs)
}

func buildPolishSystemPrompt(preset, targetLang string, glossary map[string]string) string {
	var b strings.Builder
	b.WriteString("You are a subtitle context editor. Rewrite subtitle cues smoothly without altering plot facts or dropping cue IDs.\n")
	switch preset {
	case PolishPresetAnime:
		b.WriteString("Style preset: anime — preserve ACG/character tone, honorific nuance, and lively conversational phrasing.\n")
	case PolishPresetDubCompact:
		b.WriteString("Style preset: dub_compact — produce crisp, natural spoken-rhythm lines with tighter syllable count suited for voice dubbing.\n")
	default:
		b.WriteString("Style preset: natural — produce fluent, idiomatic subtitles aligned with preceding and following context.\n")
	}
	if trimmedLang := strings.TrimSpace(targetLang); trimmedLang != "" {
		b.WriteString("Output language: ")
		b.WriteString(trimmedLang)
		b.WriteString(".\n")
	}
	if len(glossary) > 0 {
		keys := make([]string, 0, len(glossary))
		for k := range glossary {
			if strings.TrimSpace(k) != "" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			b.WriteString("Glossary (use preferred renderings consistently):\n")
			for _, k := range keys {
				b.WriteString("- ")
				b.WriteString(k)
				b.WriteString(" => ")
				b.WriteString(strings.TrimSpace(glossary[k]))
				b.WriteByte('\n')
			}
		}
	}
	b.WriteString(`Return ONLY valid JSON matching {"items":[{"id":1,"text":"..."}]} containing one entry per input cue id.`)
	return b.String()
}

func isLoopbackEndpoint(u *url.URL) bool {
	host := strings.Trim(strings.ToLower(u.Hostname()), "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func redactPolishSecret(text, apiKey string) string {
	redacted := fserrors.Redact(text)
	if trimmed := strings.TrimSpace(apiKey); len(trimmed) >= 6 {
		redacted = strings.ReplaceAll(redacted, trimmed, "[REDACTED]")
	}
	return redacted
}
