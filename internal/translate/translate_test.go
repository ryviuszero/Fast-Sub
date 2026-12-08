package translate

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	fserrors "fast-sub/internal/errors"
)

func TestParseAndRenderSRTWithBOMAndModes(t *testing.T) {
	raw := "\uFEFF1\r\n00:00:01,000 --> 00:00:02,500\r\nHello\r\nworld\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\nBye\r\n"
	cues := ParseSRT(raw)
	if len(cues) != 2 {
		t.Fatalf("len(cues) = %d, want 2", len(cues))
	}
	if cues[0].Text != "Hello\nworld" || cues[1].Text != "Bye" {
		t.Fatalf("cues = %#v", cues)
	}
	translations := map[int]string{1: "你好世界", 2: "再见"}
	replaced := RenderSRT(cues, translations, ModeReplace)
	wantReplace := "1\n00:00:01,000 --> 00:00:02,500\n你好世界\n\n2\n00:00:03,000 --> 00:00:04,000\n再见\n\n"
	if replaced != wantReplace {
		t.Fatalf("replace got %q, want %q", replaced, wantReplace)
	}
	bilingual := RenderSRT(cues, translations, ModeBilingual)
	wantBilingual := "1\n00:00:01,000 --> 00:00:02,500\nHello\nworld\n你好世界\n\n2\n00:00:03,000 --> 00:00:04,000\nBye\n再见\n\n"
	if bilingual != wantBilingual {
		t.Fatalf("bilingual got %q, want %q", bilingual, wantBilingual)
	}
}

func TestParseAndRenderPlainTextPreservesNumericAndBlankLines(t *testing.T) {
	raw := "\uFEFFfirst\n\n2025\n42\n"
	layout, cues := ParsePlainTextLines(raw)
	if len(cues) != 3 {
		t.Fatalf("cues = %#v", cues)
	}
	if cues[1].Text != "2025" || cues[2].Text != "42" {
		t.Fatalf("numeric cues lost: %#v", cues)
	}
	out := RenderPlainTextLines(layout, cues, map[int]string{
		1: "第一\n行",
		2: "2025",
		3: "四十二",
	})
	if out != "第一 行\n\n2025\n四十二\n" {
		t.Fatalf("RenderPlainTextLines = %q", out)
	}
}

func TestParseChatJSONHandlesUnfencedArrayAndWrappers(t *testing.T) {
	arrayRaw := `[{"id":1,"text":"你好"},{"id":2,"text":"世界"}]`
	got, err := ParseChatJSON(arrayRaw, []int{1, 2})
	if err != nil {
		t.Fatalf("ParseChatJSON array error: %v", err)
	}
	if got[1] != "你好" || got[2] != "世界" {
		t.Fatalf("got = %#v", got)
	}

	fenced := "Here is the output:\n```json\n{\"translations\":[{\"id\":1,\"text\":\"甲\"},{\"id\":2,\"text\":\"乙\"}]}\n```"
	got, err = ParseChatJSON(fenced, []int{1, 2})
	if err != nil {
		t.Fatalf("ParseChatJSON fenced error: %v", err)
	}
	if got[1] != "甲" || got[2] != "乙" {
		t.Fatalf("fenced got = %#v", got)
	}

	single, err := ParseChatJSON("独自一句", []int{9})
	if err != nil || single[9] != "独自一句" {
		t.Fatalf("single fallback got = %#v err=%v", single, err)
	}
}

func TestTranslateOpenAIServerFlows(t *testing.T) {
	t.Run("happy batch translation", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Header.Get("Authorization") != "Bearer sk-test" {
				t.Fatalf("auth = %q", r.Header.Get("Authorization"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": `[{"id":1,"text":"一"},{"id":2,"text":"二"}]`,
					},
				}},
			})
		}))
		defer srv.Close()

		got, warnings, appErr := TranslateOpenAI(context.Background(), []Cue{
			{Index: 1, Text: "one"},
			{Index: 2, Text: "two"},
		}, OpenAIOptions{
			BaseURL:    srv.URL,
			APIKey:     "sk-test",
			Model:      "gpt-test",
			SourceLang: "en",
			TargetLang: "zh",
			BatchSize:  16,
		})
		if appErr != nil {
			t.Fatalf("unexpected error: %#v", appErr)
		}
		if len(warnings) != 0 || calls.Load() != 1 || got[1] != "一" || got[2] != "二" {
			t.Fatalf("calls=%d warnings=%v got=%#v", calls.Load(), warnings, got)
		}
	})

	t.Run("401 aborts immediately with single request", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
		}))
		defer srv.Close()

		_, _, appErr := TranslateOpenAI(context.Background(), []Cue{
			{Index: 1, Text: "a"},
			{Index: 2, Text: "b"},
			{Index: 3, Text: "c"},
			{Index: 4, Text: "d"},
		}, OpenAIOptions{
			BaseURL:    srv.URL,
			APIKey:     "bad",
			Model:      "gpt-test",
			SourceLang: "en",
			TargetLang: "zh",
			BatchSize:  4,
		})
		if appErr == nil || appErr.Code != fserrors.CodeMissingAPIKey {
			t.Fatalf("appErr = %#v", appErr)
		}
		if calls.Load() != 1 {
			t.Fatalf("expected 1 request before abort, got %d", calls.Load())
		}
	})

	t.Run("malformed multi-cue batch splits and recovers", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.Unmarshal(body, &req)
			var user struct {
				Cues []struct {
					ID   int    `json:"id"`
					Text string `json:"text"`
				} `json:"cues"`
			}
			_ = json.Unmarshal([]byte(req.Messages[1].Content), &user)
			content := "not valid json at all"
			if len(user.Cues) == 1 {
				items := []map[string]any{{"id": user.Cues[0].ID, "text": "译-" + user.Cues[0].Text}}
				raw, _ := json.Marshal(items)
				content = string(raw)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{"content": content},
				}},
			})
		}))
		defer srv.Close()

		got, _, appErr := TranslateOpenAI(context.Background(), []Cue{
			{Index: 1, Text: "one"},
			{Index: 2, Text: "two"},
		}, OpenAIOptions{
			BaseURL:    srv.URL,
			APIKey:     "sk-test",
			Model:      "gpt-test",
			SourceLang: "en",
			TargetLang: "zh",
			BatchSize:  2,
		})
		if appErr != nil {
			t.Fatalf("unexpected error: %#v", appErr)
		}
		if calls.Load() != 3 || got[1] != "译-one" || got[2] != "译-two" {
			t.Fatalf("calls=%d got=%#v", calls.Load(), got)
		}
	})
}

func TestTranslateWebSubprocessHelper(t *testing.T) {
	cues := []Cue{{Index: 1, Text: "hello"}, {Index: 2, Text: "world"}}
	env := func(key string) string {
		if key == "PATH" {
			return os.Getenv("PATH")
		}
		return ""
	}
	t.Setenv("GO_WANT_WEB_HELPER", "1")

	got, warnings, appErr := TranslateWeb(context.Background(), cues, WebOptions{
		Provider:      "web-bing",
		SourceLang:    "en",
		TargetLang:    "zh",
		HelperCommand: os.Args[0],
		HelperArgs:    []string{"-test.run=TestWebHelperProcess"},
		Env: func(key string) string {
			if key == "GO_WANT_WEB_HELPER" || key == "GO_WANT_WEB_HELPER_MODE" {
				return os.Getenv(key)
			}
			return env(key)
		},
		Timeout: 5 * time.Second,
	})
	if appErr != nil || len(warnings) != 0 || got[1] != "你好" || got[2] != "你好" {
		t.Fatalf("got=%#v warnings=%v appErr=%#v", got, warnings, appErr)
	}

	t.Setenv("GO_WANT_WEB_HELPER_MODE", "rate_limited")
	_, _, appErr = TranslateWeb(context.Background(), cues, WebOptions{
		Provider:      "web-google",
		SourceLang:    "en",
		TargetLang:    "zh",
		HelperCommand: os.Args[0],
		HelperArgs:    []string{"-test.run=TestWebHelperProcess"},
		Timeout:       5 * time.Second,
	})
	if appErr == nil || appErr.Code != fserrors.CodeProviderUnavailable {
		t.Fatalf("expected provider_unavailable, got %#v", appErr)
	}
}

func TestWebHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_WEB_HELPER") != "1" {
		return
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil || len(raw) == 0 {
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return
	}
	if _, ok := payload["provider"]; !ok {
		return
	}
	if os.Getenv("GO_WANT_WEB_HELPER_MODE") == "rate_limited" {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"schema_version": 1,
			"ok":             false,
			"error": map[string]any{
				"code":        "rate_limited",
				"message":     "too many requests",
				"action_hint": "try later",
			},
		})
		os.Exit(0)
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"schema_version": 1,
		"ok":             true,
		"text":           "你好",
	})
	os.Exit(0)
}
