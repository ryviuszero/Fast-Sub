package daemon

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServer_SubtitleReadWriteRoundTripAndExtensionGuard(t *testing.T) {
	server, err := New(Config{
		Token:   "test-token",
		JobRoot: t.TempDir(),
		Runner:  fakeRunner{},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(server)
	defer srv.Close()

	workDir := t.TempDir()
	srtPath := filepath.Join(workDir, "sample.srt")
	initialSRT := "1\n00:00:01,250 --> 00:00:03,750\nLine one\n\n2\n00:00:04,000 --> 00:00:06,500\nLine two\n\n"
	if err := os.WriteFile(srtPath, []byte(initialSRT), 0o600); err != nil {
		t.Fatal(err)
	}

	// Reject disallowed file extensions.
	badResp, badBody := request(t, srv.URL, http.MethodPost, "/v1/subtitles/read", "test-token", map[string]any{
		"path": filepath.Join(workDir, "secret.toml"),
	}, "")
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for .toml path, got %d body=%s", badResp.StatusCode, badBody)
	}

	// Read SRT and verify parsed timestamps & cues.
	readResp, readBody := request(t, srv.URL, http.MethodPost, "/v1/subtitles/read", "test-token", map[string]any{
		"path": srtPath,
	}, "")
	if readResp.StatusCode != http.StatusOK {
		t.Fatalf("read status=%d body=%s", readResp.StatusCode, readBody)
	}
	var readEnv struct {
		Result struct {
			Path        string             `json:"path"`
			DurationSec float64            `json:"duration_sec"`
			Cues        []studioCuePayload `json:"cues"`
		} `json:"result"`
	}
	if err := json.Unmarshal(readBody, &readEnv); err != nil {
		t.Fatal(err)
	}
	if len(readEnv.Result.Cues) != 2 || readEnv.Result.Cues[0].StartSec != 1.25 || readEnv.Result.Cues[1].EndSec != 6.5 {
		t.Fatalf("unexpected parsed cues: %+v", readEnv.Result)
	}
	if readEnv.Result.DurationSec != 6.5 {
		t.Fatalf("duration_sec = %v, want 6.5", readEnv.Result.DurationSec)
	}

	// Refuse overwrite=false on existing file.
	conflictResp, conflictBody := request(t, srv.URL, http.MethodPost, "/v1/subtitles/write", "test-token", map[string]any{
		"path":      srtPath,
		"overwrite": false,
		"cues":      readEnv.Result.Cues,
	}, "")
	if conflictResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 output_exists, got %d body=%s", conflictResp.StatusCode, conflictBody)
	}

	// Atomic write with overwrite=true and re-read.
	updatedCues := readEnv.Result.Cues
	updatedCues[0].Text = "Edited line one"
	writeResp, writeBody := request(t, srv.URL, http.MethodPost, "/v1/subtitles/write", "test-token", map[string]any{
		"path":      srtPath,
		"overwrite": true,
		"cues":      updatedCues,
	}, "")
	if writeResp.StatusCode != http.StatusOK {
		t.Fatalf("write status=%d body=%s", writeResp.StatusCode, writeBody)
	}
	saved, err := os.ReadFile(srtPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "Edited line one") || !strings.Contains(string(saved), "00:00:01,250 --> 00:00:03,750") {
		t.Fatalf("saved SRT content mismatch:\n%s", saved)
	}
}

func TestServer_SubtitlePolishLocalRulesOllamaAndBYOK(t *testing.T) {
	server, err := New(Config{
		Token:   "test-token",
		JobRoot: t.TempDir(),
		Runner:  fakeRunner{},
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(server)
	defer srv.Close()

	// 1. Layer 1 offline rules
	rulesResp, rulesBody := request(t, srv.URL, http.MethodPost, "/v1/subtitles/polish", "test-token", map[string]any{
		"mode":            "local_rules",
		"target_language": "en",
		"cues": []map[string]any{
			{"index": 1, "start_sec": 0.0, "end_sec": 1.2, "text": "Thank you for watching!"},
			{"index": 2, "start_sec": 2.0, "end_sec": 4.0, "text": "Wait, wait, wait, wait don't go yet!!"},
		},
	}, "")
	if rulesResp.StatusCode != http.StatusOK {
		t.Fatalf("local_rules status=%d body=%s", rulesResp.StatusCode, rulesBody)
	}
	var rulesEnv struct {
		Result struct {
			Mode     string               `json:"mode"`
			Polished []polishSubtitleItem `json:"polished"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rulesBody, &rulesEnv); err != nil {
		t.Fatal(err)
	}
	if len(rulesEnv.Result.Polished) != 2 ||
		rulesEnv.Result.Polished[0].After != "" ||
		!rulesEnv.Result.Polished[0].Changed ||
		rulesEnv.Result.Polished[1].After != "Wait, don't go yet!" {
		t.Fatalf("unexpected local_rules result: %+v", rulesEnv.Result.Polished)
	}

	// 2. Layer 2 Local Ollama (mock loopback server, no API key required)
	ollamaMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected auth header for local Ollama: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"items\":[{\"id\":1,\"text\":\"Polished by Ollama.\"}]}"}}]}`))
	}))
	defer ollamaMock.Close()

	ollamaResp, ollamaBody := request(t, srv.URL, http.MethodPost, "/v1/subtitles/polish", "test-token", map[string]any{
		"mode":            "local_ollama",
		"preset":          "anime",
		"target_language": "en",
		"base_url":        ollamaMock.URL + "/v1",
		"model":           "qwen2.5:7b",
		"cues": []map[string]any{
			{"index": 1, "text": "Draft line"},
		},
	}, "")
	if ollamaResp.StatusCode != http.StatusOK {
		t.Fatalf("local_ollama status=%d body=%s", ollamaResp.StatusCode, ollamaBody)
	}
	if !strings.Contains(string(ollamaBody), "Polished by Ollama.") {
		t.Fatalf("missing Ollama output in %s", ollamaBody)
	}

	// 3. Reject raw api_key and succeed with /v1/secrets -> api_key_secret_ref
	rawRejectResp, rawRejectBody := request(t, srv.URL, http.MethodPost, "/v1/subtitles/polish", "test-token", map[string]any{
		"mode":    "api_byok",
		"api_key": "sk-raw-secret",
		"cues":    []map[string]any{{"index": 1, "text": "hello"}},
	}, "")
	if rawRejectResp.StatusCode != http.StatusBadRequest || !strings.Contains(string(rawRejectBody), "raw api_key") {
		t.Fatalf("expected raw api_key rejection, got %d body=%s", rawRejectResp.StatusCode, rawRejectBody)
	}

	var sawAuth string
	byokMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		_, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"items\":[{\"id\":1,\"text\":\"Polished by BYOK.\"}]}"}}]}`))
	}))
	defer byokMock.Close()

	secResp, secBody := request(t, srv.URL, http.MethodPost, "/v1/secrets", "test-token", map[string]any{
		"schema_version": 1,
		"provider_id":    "api-openai-chat",
		"secret":         "sk-secret-ref-value",
	}, "")
	if secResp.StatusCode != http.StatusOK {
		t.Fatalf("secrets status=%d body=%s", secResp.StatusCode, secBody)
	}
	var secEnv struct {
		Result struct {
			SecretRef string `json:"secret_ref"`
		} `json:"result"`
	}
	if err := json.Unmarshal(secBody, &secEnv); err != nil {
		t.Fatal(err)
	}

	byokResp, byokBody := request(t, srv.URL, http.MethodPost, "/v1/subtitles/polish", "test-token", map[string]any{
		"mode":               "api_byok",
		"preset":             "dub_compact",
		"target_language":    "en",
		"base_url":           byokMock.URL + "/v1",
		"model":              "gpt-4o-mini",
		"api_key_secret_ref": secEnv.Result.SecretRef,
		"cues":               []map[string]any{{"index": 1, "text": "Draft BYOK"}},
	}, "")
	if byokResp.StatusCode != http.StatusOK {
		t.Fatalf("api_byok status=%d body=%s", byokResp.StatusCode, byokBody)
	}
	if sawAuth != "Bearer sk-secret-ref-value" {
		t.Fatalf("expected BYOK Authorization header from secret_ref, got %q", sawAuth)
	}
	if !strings.Contains(string(byokBody), "Polished by BYOK.") {
		t.Fatalf("missing BYOK output in %s", byokBody)
	}
}
