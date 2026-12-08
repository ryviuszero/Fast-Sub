package translate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	fserrors "fast-sub/internal/errors"
)

func TestPolishCuesAllowsLocalOllamaWithoutAPIKeyAndAppliesSortedGlossary(t *testing.T) {
	var sawAuthHeader atomic.Bool
	var capturedSystemPrompt string
	var progressCalls int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "" {
			sawAuthHeader.Store(true)
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		if req.Model != defaultOllamaModel {
			t.Fatalf("expected default Ollama model %q, got %q", defaultOllamaModel, req.Model)
		}
		capturedSystemPrompt = req.Messages[0].Content
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"items\":[{\"id\":1,\"text\":\"芙莉莲走吧。\"},{\"id\":2,\"text\":\"菲伦紧随其后。\"}]}"}}]}`))
	}))
	defer srv.Close()

	cues := []Cue{
		{Index: 1, Text: "Frieren let's go"},
		{Index: 2, Text: "Fern follows"},
	}
	res, warnings, appErr := PolishCues(context.Background(), cues, PolishOptions{
		BaseURL:    srv.URL + "/v1",
		TargetLang: "zh",
		Preset:     PolishPresetDubCompact,
		Glossary: map[string]string{
			"Zoltraak": "一般攻击魔法",
			"Frieren":  "芙莉莲",
			"Fern":     "菲伦",
		},
		OnProgress: func(done, total int) {
			if total != 2 || done <= 0 {
				t.Fatalf("unexpected progress (%d/%d)", done, total)
			}
			progressCalls++
		},
	})
	if appErr != nil {
		t.Fatalf("unexpected appErr: %#v", appErr)
	}
	if len(warnings) != 0 || progressCalls != 1 {
		t.Fatalf("warnings=%v progressCalls=%d", warnings, progressCalls)
	}
	if sawAuthHeader.Load() {
		t.Fatalf("expected Authorization header omitted for unauthenticated loopback Ollama")
	}
	if res[1] != "芙莉莲走吧。" || res[2] != "菲伦紧随其后。" {
		t.Fatalf("unexpected polish output: %#v", res)
	}
	idxFern := strings.Index(capturedSystemPrompt, "- Fern => 菲伦")
	idxFrieren := strings.Index(capturedSystemPrompt, "- Frieren => 芙莉莲")
	idxZol := strings.Index(capturedSystemPrompt, "- Zoltraak => 一般攻击魔法")
	if idxFern < 0 || idxFrieren <= idxFern || idxZol <= idxFrieren {
		t.Fatalf("glossary not deterministically sorted in prompt:\n%s", capturedSystemPrompt)
	}
	if !strings.Contains(capturedSystemPrompt, "dub_compact") {
		t.Fatalf("expected dub_compact guidance in system prompt:\n%s", capturedSystemPrompt)
	}
}

func TestPolishCuesRequiresAPIKeyForNonLoopback(t *testing.T) {
	_, _, appErr := PolishCues(context.Background(), []Cue{{Index: 1, Text: "hello"}}, PolishOptions{
		BaseURL: "https://api.example.com/v1",
		Model:   "gpt-4o-mini",
		Preset:  PolishPresetAnime,
	})
	if appErr == nil || appErr.Code != fserrors.CodeMissingAPIKey {
		t.Fatalf("expected CodeMissingAPIKey for remote endpoint without key, got %#v", appErr)
	}
}

func TestPolishCuesSplitsBatchOnMalformedResponseAndRedactsSecrets(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		userMsg := req.Messages[1].Content

		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			// Batch of 2 fails to parse so it splits cleanly into two single-cue calls.
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"not-json"}}]}`))
			return
		}
		if strings.Contains(userMsg, `"id":1`) {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"items\":[{\"id\":1,\"text\":\"Polished cue one.\"}]}"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"wrong_key\":true}"}}]}`))
	}))
	defer srv.Close()

	cues := []Cue{
		{Index: 1, Text: "Cue one"},
		{Index: 2, Text: "Cue two"},
	}
	res, warnings, appErr := PolishCues(context.Background(), cues, PolishOptions{
		BaseURL: srv.URL + "/v1",
		Model:   "qwen2.5:7b",
	})
	if appErr != nil {
		t.Fatalf("expected batch split to recover cue 1 with warning for cue 2, got err: %#v", appErr)
	}
	if res[1] != "Polished cue one." {
		t.Fatalf("expected cue 1 polished, got %#v", res)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Cue 2") {
		t.Fatalf("expected warning for cue 2 fallback, got %v", warnings)
	}

	// Verify API key redaction when non-2xx echoes a secret back.
	secretKey := "custom-super-secret-xyz987"
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("invalid token: Bearer " + secretKey + " / sk-abc1234567890"))
	}))
	defer errSrv.Close()

	_, _, authErr := PolishCues(context.Background(), []Cue{{Index: 1, Text: "hi"}}, PolishOptions{
		BaseURL: errSrv.URL + "/v1",
		APIKey:  secretKey,
		Model:   "gpt-4o-mini",
	})
	if authErr == nil || authErr.Code != fserrors.CodeAPIFailed {
		t.Fatalf("expected CodeAPIFailed, got %#v", authErr)
	}
	if strings.Contains(authErr.Message, secretKey) || strings.Contains(authErr.Message, "sk-abc1234567890") {
		t.Fatalf("secret leaked in PolishCues error: %q", authErr.Message)
	}
}
