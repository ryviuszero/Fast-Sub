package translate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	fserrors "fast-sub/internal/errors"
)

// OpenAIOptions configures native Go OpenAI-compatible chat subtitle translation.
type OpenAIOptions struct {
	BaseURL    string
	APIKey     string
	Model      string
	SourceLang string
	TargetLang string
	Mode       string
	BatchSize  int
	Timeout    time.Duration
	Client     *http.Client
	OnProgress func(done, total int)
}

type chatHTTPAbortError struct {
	appErr *fserrors.AppError
}

func (e *chatHTTPAbortError) Error() string {
	return e.appErr.Message
}

var markdownCodeFenceRE = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)\\s*```")

// TranslateOpenAI translates cues via an OpenAI-compatible /chat/completions endpoint.
func TranslateOpenAI(ctx context.Context, cues []Cue, opts OpenAIOptions) (map[int]string, []string, *fserrors.AppError) {
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		return nil, nil, fserrors.New(
			fserrors.CodeInvalidInput,
			"translating",
			"api-openai-chat requires an explicit model.",
			"Configure a model for api-openai-chat in provider settings and retry.",
			nil,
		)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 16
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}

	opts.BaseURL = baseURL
	opts.Model = model
	opts.BatchSize = batchSize
	opts.Timeout = timeout

	translations := make(map[int]string, len(cues))
	var warnings []string
	var lastParseErr error
	completed := 0

	for start := 0; start < len(cues); start += batchSize {
		end := start + batchSize
		if end > len(cues) {
			end = len(cues)
		}
		batch := cues[start:end]
		if err := translateChatBatchWithSplit(ctx, client, opts, batch, translations, &warnings, &lastParseErr); err != nil {
			var abortErr *chatHTTPAbortError
			if errors.As(err, &abortErr) {
				return nil, warnings, abortErr.appErr
			}
			return nil, warnings, fserrors.New(
				fserrors.CodeProviderUnavailable,
				"translating",
				fserrors.Redact(err.Error()),
				"Check API provider configuration and retry.",
				nil,
			)
		}
		completed += len(batch)
		if opts.OnProgress != nil {
			opts.OnProgress(completed, len(cues))
		}
	}

	if len(cues) > 0 && len(translations) == 0 {
		msg := "OpenAI-compatible translation produced no translated cues."
		if lastParseErr != nil {
			msg = fserrors.Redact(lastParseErr.Error())
		}
		return nil, warnings, fserrors.New(
			fserrors.CodeProviderUnavailable,
			"translating",
			msg,
			"Check model response formatting or provider status and retry.",
			nil,
		)
	}
	return translations, warnings, nil
}

func translateChatBatchWithSplit(
	ctx context.Context,
	client *http.Client,
	opts OpenAIOptions,
	batch []Cue,
	out map[int]string,
	warnings *[]string,
	lastParseErr *error,
) error {
	parsed, err := postChatBatch(ctx, client, opts, batch)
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
		if errLeft := translateChatBatchWithSplit(ctx, client, opts, batch[:mid], out, warnings, lastParseErr); errLeft != nil {
			return errLeft
		}
		return translateChatBatchWithSplit(ctx, client, opts, batch[mid:], out, warnings, lastParseErr)
	}
	*lastParseErr = err
	*warnings = append(*warnings, fmt.Sprintf("Cue %d kept original text: %s", batch[0].Index, fserrors.Redact(err.Error())))
	return nil
}

func postChatBatch(ctx context.Context, client *http.Client, opts OpenAIOptions, batch []Cue) (map[int]string, error) {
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
		"source_language": opts.SourceLang,
		"target_language": opts.TargetLang,
		"cues":            cuesPayload,
	})
	if err != nil {
		return nil, err
	}
	reqBody, err := json.Marshal(map[string]any{
		"model":       opts.Model,
		"temperature": 0,
		"messages": []map[string]string{
			{
				"role":    "system",
				"content": `Translate subtitle cues cleanly and naturally. Return a strict JSON array only: [{"id":1,"text":"..."}]. Preserve all ids and order.`,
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

	reqCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	endpoint := opts.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return nil, &chatHTTPAbortError{appErr: fserrors.New(
			fserrors.CodeInvalidInput,
			"translating",
			"OpenAI-compatible Base URL is invalid.",
			"Check the Provider Base URL and retry.",
			nil,
		)}
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(opts.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(opts.APIKey))
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, &chatHTTPAbortError{appErr: fserrors.New(fserrors.CodeCanceled, "translating", "job was canceled.", "", nil)}
		}
		return nil, &chatHTTPAbortError{appErr: fserrors.New(
			fserrors.CodeProviderUnavailable,
			"translating",
			"OpenAI-compatible chat request failed: "+fserrors.Redact(err.Error()),
			"Check network connectivity, Base URL, and timeout settings.",
			nil,
		)}
	}
	defer resp.Body.Close()
	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if readErr != nil {
		return nil, &chatHTTPAbortError{appErr: fserrors.New(
			fserrors.CodeProviderUnavailable,
			"translating",
			"failed to read OpenAI-compatible response body.",
			"Retry or inspect the API endpoint.",
			nil,
		)}
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, &chatHTTPAbortError{appErr: fserrors.New(
			fserrors.CodeMissingAPIKey,
			"translating",
			fmt.Sprintf("API key was rejected by endpoint (HTTP %d).", resp.StatusCode),
			"Verify your API key in provider settings and retry.",
			map[string]any{"http_status": resp.StatusCode},
		)}
	}
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusNotFound {
		return nil, &chatHTTPAbortError{appErr: fserrors.New(
			fserrors.CodeInvalidInput,
			"translating",
			fmt.Sprintf("API provider rejected request (HTTP %d): %s", resp.StatusCode, snippet(bodyBytes)),
			"Verify the model name and Base URL in provider settings.",
			map[string]any{"http_status": resp.StatusCode},
		)}
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &chatHTTPAbortError{appErr: fserrors.New(
			fserrors.CodeProviderUnavailable,
			"translating",
			"API rate limit reached (HTTP 429).",
			"Wait a moment or reduce batch size and retry.",
			map[string]any{"http_status": resp.StatusCode},
		)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &chatHTTPAbortError{appErr: fserrors.New(
			fserrors.CodeProviderUnavailable,
			"translating",
			fmt.Sprintf("API provider returned HTTP %d: %s", resp.StatusCode, snippet(bodyBytes)),
			"Check the API provider status and retry.",
			map[string]any{"http_status": resp.StatusCode},
		)}
	}

	content, err := extractMessageContent(bodyBytes)
	if err != nil {
		return nil, err
	}
	return ParseChatJSON(content, expectedIDs)
}

func extractMessageContent(raw []byte) (string, error) {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", fmt.Errorf("chat completion returned invalid JSON: %w", err)
	}
	choicesRaw, ok := payload["choices"].([]any)
	if !ok || len(choicesRaw) == 0 {
		return "", errors.New("chat completion response has no choices")
	}
	first, ok := choicesRaw[0].(map[string]any)
	if !ok {
		return "", errors.New("chat completion choice must be an object")
	}
	if legacyText, ok := first["text"].(string); ok && strings.TrimSpace(legacyText) != "" {
		return legacyText, nil
	}
	msg, ok := first["message"].(map[string]any)
	if !ok {
		return "", errors.New("chat completion message must be an object")
	}
	switch typed := msg["content"].(type) {
	case string:
		return typed, nil
	case []any:
		var parts []string
		for _, item := range typed {
			switch block := item.(type) {
			case string:
				if strings.TrimSpace(block) != "" {
					parts = append(parts, block)
				}
			case map[string]any:
				if text, ok := block["text"].(string); ok && strings.TrimSpace(text) != "" {
					parts = append(parts, text)
				} else if text, ok := block["content"].(string); ok && strings.TrimSpace(text) != "" {
					parts = append(parts, text)
				}
			}
		}
		joined := strings.TrimSpace(strings.Join(parts, "\n"))
		if joined != "" {
			return joined, nil
		}
	}
	return "", errors.New("chat completion message content must be text")
}

// ParseChatJSON decodes JSON arrays, wrapped objects, key maps, or single-cue fallback text.
func ParseChatJSON(raw string, expectedIDs []int) (map[int]string, error) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return nil, errors.New("provider returned an empty response")
	}
	if matches := markdownCodeFenceRE.FindStringSubmatch(cleaned); len(matches) == 2 {
		cleaned = strings.TrimSpace(matches[1])
	}

	if parsed, ok := tryDecodeChatPayload(cleaned, expectedIDs); ok {
		return parsed, nil
	}
	if sliced, ok := sliceOuterJSON(cleaned); ok {
		if parsed, ok := tryDecodeChatPayload(sliced, expectedIDs); ok {
			return parsed, nil
		}
	}

	if len(expectedIDs) == 1 {
		plain := strings.TrimSpace(cleaned)
		if plain != "" && !strings.HasPrefix(plain, "{") && !strings.HasPrefix(plain, "[") {
			return map[int]string{expectedIDs[0]: plain}, nil
		}
	}
	return nil, errors.New("could not parse provider JSON translation response")
}

func sliceOuterJSON(cleaned string) (string, bool) {
	arrStart := strings.IndexByte(cleaned, '[')
	objStart := strings.IndexByte(cleaned, '{')
	switch {
	case arrStart >= 0 && (objStart < 0 || arrStart < objStart):
		if arrEnd := strings.LastIndexByte(cleaned, ']'); arrEnd > arrStart {
			return cleaned[arrStart : arrEnd+1], true
		}
	case objStart >= 0:
		if objEnd := strings.LastIndexByte(cleaned, '}'); objEnd > objStart {
			return cleaned[objStart : objEnd+1], true
		}
	}
	return "", false
}

func tryDecodeChatPayload(raw string, expectedIDs []int) (map[int]string, bool) {
	var anyPayload any
	if err := json.Unmarshal([]byte(raw), &anyPayload); err != nil {
		return nil, false
	}
	switch typed := anyPayload.(type) {
	case []any:
		if len(expectedIDs) == 1 && len(typed) == 1 {
			if single, ok := typed[0].(string); ok && strings.TrimSpace(single) != "" {
				return map[int]string{expectedIDs[0]: strings.TrimSpace(single)}, true
			}
		}
		return extractItemsByID(typed, expectedIDs)
	case map[string]any:
		for _, key := range []string{"translations", "items", "cues"} {
			if arr, ok := typed[key].([]any); ok {
				if out, ok := extractItemsByID(arr, expectedIDs); ok {
					return out, true
				}
			}
		}
		expectedSet := make(map[int]struct{}, len(expectedIDs))
		for _, id := range expectedIDs {
			expectedSet[id] = struct{}{}
		}
		out := make(map[int]string, len(expectedIDs))
		for k, v := range typed {
			id, err := strconv.Atoi(strings.TrimSpace(k))
			if err != nil {
				continue
			}
			if _, ok := expectedSet[id]; !ok {
				continue
			}
			if text, ok := v.(string); ok && strings.TrimSpace(text) != "" {
				out[id] = strings.TrimSpace(text)
			}
		}
		if len(out) == len(expectedIDs) && len(expectedIDs) > 0 {
			return out, true
		}
	}
	return nil, false
}

func extractItemsByID(items []any, expectedIDs []int) (map[int]string, bool) {
	expectedSet := make(map[int]struct{}, len(expectedIDs))
	for _, id := range expectedIDs {
		expectedSet[id] = struct{}{}
	}
	out := make(map[int]string, len(expectedIDs))
	for _, item := range items {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, ok := anyToInt(obj["id"])
		if !ok {
			continue
		}
		if _, wanted := expectedSet[id]; !wanted {
			continue
		}
		text, ok := obj["text"].(string)
		if !ok || strings.TrimSpace(text) == "" {
			continue
		}
		out[id] = strings.TrimSpace(text)
	}
	if len(out) != len(expectedIDs) || len(expectedIDs) == 0 {
		return nil, false
	}
	return out, true
}

func anyToInt(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	case int:
		return typed, true
	case string:
		v, err := strconv.Atoi(strings.TrimSpace(typed))
		return v, err == nil
	default:
		return 0, false
	}
}

func snippet(raw []byte) string {
	text := fserrors.Redact(strings.TrimSpace(string(raw)))
	if len(text) > 240 {
		return text[:240]
	}
	return text
}
