package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunTranslateSRTUsesPythonCLIBridge(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.srt")
	output := filepath.Join(dir, "input.zh.srt")
	if err := os.WriteFile(input, []byte("1\n00:00:00,000 --> 00:00:01,000\nhello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"FAST_SUB_PYTHON_CLI":      fmt.Sprintf("%q -test.run=TestTranslateCLIHelper --", os.Args[0]),
		"GO_WANT_TRANSLATE_HELPER": "1",
		"PATH":                     os.Getenv("PATH"),
		"PATHEXT":                  os.Getenv("PATHEXT"),
		"SYSTEMROOT":               os.Getenv("SYSTEMROOT"),
		"WINDIR":                   os.Getenv("WINDIR"),
		"TEMP":                     os.Getenv("TEMP"),
		"TMP":                      os.Getenv("TMP"),
	}
	modelDir := filepath.Join(dir, "nllb-model")
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runner := DefaultRunner{
		Env: func(key string) string { return env[key] },
		ModelLookup: func(modelID, providerID string) (string, error) {
			if modelID != "nllb-200-distilled-600m-ct2-int8" || providerID != "local-nllb-ct2" {
				t.Fatalf("unexpected lookup %q %q", modelID, providerID)
			}
			return modelDir, nil
		},
	}
	result, appErr := runner.runTranslateSRT(context.Background(), CreateRequest{
		Type:           "translate_srt",
		InputPath:      input,
		OutputPath:     output,
		Provider:       "local-nllb-ct2",
		Language:       "en",
		TargetLanguage: "zh",
	}, func(Update) {})
	if appErr != nil {
		t.Fatalf("runTranslateSRT error = %#v", appErr)
	}
	if result.OutputPath != output || result.Provider != "local-nllb-ct2" || result.Segments != 1 {
		t.Fatalf("result = %#v", result)
	}
	if raw, err := os.ReadFile(output); err != nil || !strings.Contains(string(raw), "你好") {
		t.Fatalf("output raw=%q err=%v", raw, err)
	}
}

func TestRunTranslateSRTAcceptsPlainTextInput(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "notes.txt")
	output := filepath.Join(dir, "notes.translated.txt")
	if err := os.WriteFile(input, []byte("hello\n\n2025\nworld"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"FAST_SUB_WEB_TRANSLATE_HELPER_COMMAND": os.Args[0],
		"FAST_SUB_WEB_TRANSLATE_HELPER_ARGS":    `["-test.run=^TestRunnerWebHelperProcess$"]`,
		"GO_WANT_WEB_HELPER":                    "1",
		"PATH":                                  os.Getenv("PATH"),
		"PATHEXT":                               os.Getenv("PATHEXT"),
		"SYSTEMROOT":                            os.Getenv("SYSTEMROOT"),
		"WINDIR":                                os.Getenv("WINDIR"),
		"TEMP":                                  os.Getenv("TEMP"),
		"TMP":                                   os.Getenv("TMP"),
	}
	runner := DefaultRunner{
		Env: func(key string) string { return env[key] },
	}
	result, appErr := runner.runTranslateSRT(context.Background(), CreateRequest{
		Type:           "translate_srt",
		InputPath:      input,
		Provider:       "web-bing",
		Language:       "en",
		TargetLanguage: "zh",
		Options:        map[string]any{"yes": true},
	}, func(Update) {})
	if appErr != nil {
		t.Fatalf("runTranslateSRT error = %#v", appErr)
	}
	if result.OutputPath != output || result.Segments != 3 {
		t.Fatalf("result = %#v", result)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) != "你好\n\n你好\n你好" {
		t.Fatalf("translated text = %q", raw)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.translated.srt")); !os.IsNotExist(err) {
		t.Fatalf("unexpected SRT sidecar err=%v", err)
	}
}

func TestRunTranslateSRTPlainTextPreservesLineLayout(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "notes.txt")
	output := filepath.Join(dir, "notes.translated.txt")
	if err := os.WriteFile(input, []byte("first\n\nsecond\nthird\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"FAST_SUB_PYTHON_CLI":      fmt.Sprintf("%q -test.run=TestTranslateCLIHelper --", os.Args[0]),
		"GO_WANT_TRANSLATE_HELPER": "1",
		"PATH":                     os.Getenv("PATH"),
		"PATHEXT":                  os.Getenv("PATHEXT"),
		"SYSTEMROOT":               os.Getenv("SYSTEMROOT"),
		"WINDIR":                   os.Getenv("WINDIR"),
		"TEMP":                     os.Getenv("TEMP"),
		"TMP":                      os.Getenv("TMP"),
	}
	modelDir := filepath.Join(dir, "nllb-model")
	if err := os.MkdirAll(modelDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runner := DefaultRunner{
		Env: func(key string) string { return env[key] },
		ModelLookup: func(modelID, providerID string) (string, error) {
			if modelID != "nllb-200-distilled-600m-ct2-int8" || providerID != "local-nllb-ct2" {
				t.Fatalf("unexpected lookup %q %q", modelID, providerID)
			}
			return modelDir, nil
		},
	}
	_, appErr := runner.runTranslateSRT(context.Background(), CreateRequest{
		Type:           "translate_srt",
		InputPath:      input,
		OutputPath:     output,
		Provider:       "local-nllb-ct2",
		Language:       "ko",
		TargetLanguage: "zh",
	}, func(Update) {})
	if appErr != nil {
		t.Fatalf("runTranslateSRT error = %#v", appErr)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "你好\n\n你好\n你好\n" {
		t.Fatalf("translated text = %q", raw)
	}
}

func TestTranslatedCueTextsToPlainTextCollapsesProviderNewlinesPerSourceLine(t *testing.T) {
	layout := []plainTextLineLayout{
		{Text: "first", Translatable: true},
		{Text: "", Translatable: false},
		{Text: "second", Translatable: true},
	}
	got := translatedCueTextsToPlainText([]string{
		"你好\n世界",
		"第二\n行",
	}, layout)
	if got != "你好 世界\n\n第二 行" {
		t.Fatalf("translated text = %q", got)
	}
}

func TestRunTranslateSRTRequiresRemoteConfirmation(t *testing.T) {
	runner := DefaultRunner{}
	_, appErr := runner.runTranslateSRT(context.Background(), CreateRequest{
		Type:      "translate_srt",
		InputPath: "input.srt",
		Provider:  "api-openai-chat",
	}, func(Update) {})
	if appErr == nil || appErr.Code != "invalid_input" {
		t.Fatalf("appErr = %#v", appErr)
	}
}

func TestRunTranslateSRTRequiresWebHelper(t *testing.T) {
	runner := DefaultRunner{Env: func(key string) string {
		switch key {
		case "FAST_SUB_PYTHON_CLI":
			return fmt.Sprintf("%q -test.run=TestTranslateCLIHelper --", os.Args[0])
		default:
			return ""
		}
	}}
	_, appErr := runner.runTranslateSRT(context.Background(), CreateRequest{
		Type:      "translate_srt",
		InputPath: "input.srt",
		Provider:  "web-bing",
		Options:   map[string]any{"yes": true},
	}, func(Update) {})
	if appErr == nil || appErr.Code != "missing_dependency" {
		t.Fatalf("appErr = %#v", appErr)
	}
}

func TestTranslateEnvIncludesWebHelperEnv(t *testing.T) {
	env := translateEnv("web-google", func(key string) string {
		switch key {
		case "FAST_SUB_WEB_TRANSLATE_HELPER_COMMAND":
			return "node"
		case "FAST_SUB_WEB_TRANSLATE_HELPER_ARGS":
			return `["helper.mjs"]`
		case "ELECTRON_RUN_AS_NODE":
			return "1"
		default:
			return ""
		}
	})
	if !hasString(env, "FAST_SUB_WEB_TRANSLATE_HELPER_COMMAND=node") {
		t.Fatalf("helper command env missing: %#v", env)
	}
	if !hasString(env, `FAST_SUB_WEB_TRANSLATE_HELPER_ARGS=["helper.mjs"]`) {
		t.Fatalf("helper args env missing: %#v", env)
	}
	if !hasString(env, "ELECTRON_RUN_AS_NODE=1") {
		t.Fatalf("electron node env missing: %#v", env)
	}
}

func TestValidateWebTranslationHelperMissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-helper.mjs")
	runner := DefaultRunner{Env: func(key string) string {
		switch key {
		case "FAST_SUB_WEB_TRANSLATE_HELPER_COMMAND":
			return "node"
		case "FAST_SUB_WEB_TRANSLATE_HELPER_ARGS":
			return fmt.Sprintf("[%q]", missing)
		default:
			return ""
		}
	}}
	appErr := runner.validateWebTranslationHelper("web-google")
	if appErr == nil || appErr.Code != "missing_dependency" {
		t.Fatalf("appErr = %#v", appErr)
	}
}

func TestValidateWebTranslationHelperRequiresArgs(t *testing.T) {
	for name, args := range map[string]string{
		"missing": "",
		"empty":   "[]",
	} {
		t.Run(name, func(t *testing.T) {
			runner := DefaultRunner{Env: func(key string) string {
				switch key {
				case "FAST_SUB_WEB_TRANSLATE_HELPER_COMMAND":
					return "node"
				case "FAST_SUB_WEB_TRANSLATE_HELPER_ARGS":
					return args
				default:
					return ""
				}
			}}
			appErr := runner.validateWebTranslationHelper("web-bing")
			if appErr == nil || appErr.Code != "missing_dependency" {
				t.Fatalf("appErr = %#v", appErr)
			}
		})
	}
}

func TestResolveTranslateCLIAddsProviderExtraForUV(t *testing.T) {
	runner := DefaultRunner{Env: func(key string) string {
		if key == "FAST_SUB_PYTHON_CLI" {
			return "uv run fast-sub"
		}
		return ""
	}}
	command, args, appErr := runner.resolveTranslateCLI("local-nllb-ct2")
	if appErr != nil {
		t.Fatal(appErr)
	}
	if command != "uv" || strings.Join(args, " ") != "run --extra local-translate fast-sub" {
		t.Fatalf("command=%q args=%q", command, strings.Join(args, " "))
	}
}

func TestResolveTranslateCLIPackagedRuntimeDoesNotUsePATHFallback(t *testing.T) {
	runner := DefaultRunner{Env: func(key string) string {
		if key == "FAST_SUB_PACKAGED_RUNTIME_ONLY" {
			return "1"
		}
		return ""
	}}
	_, _, appErr := runner.resolveTranslateCLI("local-nllb-ct2")
	if appErr == nil || appErr.Code != "missing_dependency" {
		t.Fatalf("appErr = %#v", appErr)
	}
}

func TestTranslateEnvDefaultsUVCacheDir(t *testing.T) {
	env := translateEnv("local-nllb-ct2", func(key string) string {
		switch key {
		case "PATH":
			return "bin"
		default:
			return ""
		}
	})
	if !hasString(env, "UV_CACHE_DIR=.uv-cache") {
		t.Fatalf("env = %#v", env)
	}
	if !hasString(env, "PYTHONUTF8=1") || !hasString(env, "PYTHONIOENCODING=utf-8:replace") {
		t.Fatalf("python utf8 env missing: %#v", env)
	}
}

func TestParseTranslateJSONReadsErrorEnvelope(t *testing.T) {
	parsed, err := parseTranslateJSON([]byte(`{"ok":false,"error":{"code":"missing_dependency","stage":"translate","message":"local-nllb-ct2 requires ctranslate2","action_hint":"Install local translation extra."}}`))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Code != "missing_dependency" || parsed.Message != "local-nllb-ct2 requires ctranslate2" || parsed.ActionHint != "Install local translation extra." {
		t.Fatalf("parsed = %#v", parsed)
	}
}

func TestTranslateArgsIncludesTimeout(t *testing.T) {
	runner := DefaultRunner{
		ModelLookup: func(modelID, providerID string) (string, error) {
			if modelID != "nllb-200-distilled-600m-ct2-int8" || providerID != "local-nllb-ct2" {
				t.Fatalf("unexpected lookup %q %q", modelID, providerID)
			}
			return "C:\\models\\nllb", nil
		},
	}
	args, appErr := runner.translateArgs(
		CreateRequest{
			Provider: "web-google",
			Options:  map[string]any{"timeout": 12.5, "yes": true},
		},
		"input.srt",
		"web-google",
		"en",
		"zh",
		"out.srt",
	)
	if appErr != nil {
		t.Fatalf("translateArgs error = %#v", appErr)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--timeout 12.5") {
		t.Fatalf("args = %q", joined)
	}
}

func TestTranslateArgsUsesProviderDefaultBatchSizes(t *testing.T) {
	runner := DefaultRunner{
		ModelLookup: func(modelID, providerID string) (string, error) {
			if modelID != "nllb-200-distilled-600m-ct2-int8" || providerID != "local-nllb-ct2" {
				t.Fatalf("unexpected lookup %q %q", modelID, providerID)
			}
			return "C:\\models\\nllb", nil
		},
		Env: func(key string) string {
			if key == "OPENAI_MODEL" {
				return "chat-model"
			}
			return ""
		},
	}
	cases := []struct {
		name     string
		provider string
		options  map[string]any
		want     string
	}{
		{name: "local default", provider: "local-nllb-ct2", want: "--batch-size 32"},
		{name: "api default", provider: "api-openai-chat", options: map[string]any{"yes": true}, want: "--batch-size 16"},
		{name: "web default", provider: "web-bing", options: map[string]any{"yes": true}, want: "--batch-size 1"},
		{name: "explicit override", provider: "local-nllb-ct2", options: map[string]any{"batch_size": 100}, want: "--batch-size 100"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args, appErr := runner.translateArgs(
				CreateRequest{Provider: tc.provider, Options: tc.options},
				"input.srt",
				tc.provider,
				"en",
				"zh",
				"out.srt",
			)
			if appErr != nil {
				t.Fatalf("translateArgs error = %#v", appErr)
			}
			if joined := strings.Join(args, " "); !strings.Contains(joined, tc.want) {
				t.Fatalf("args = %q, want %q", joined, tc.want)
			}
		})
	}
}

func TestTranslateCLIHelper(t *testing.T) {
	if os.Getenv("GO_WANT_TRANSLATE_HELPER") != "1" {
		return
	}
	input := ""
	output := ""
	args := os.Args
	for index, arg := range args {
		if arg == "--output" && index+1 < len(args) {
			output = args[index+1]
		}
		if arg == "translate" && index+1 < len(args) {
			input = args[index+1]
		}
	}
	if output == "" {
		fmt.Fprintln(os.Stderr, "missing --output")
		os.Exit(2)
	}
	cues := 1
	if input != "" {
		if raw, err := os.ReadFile(input); err == nil {
			cues = strings.Count(string(raw), " --> ")
			if cues < 1 {
				cues = 1
			}
		}
	}
	var out strings.Builder
	for index := 0; index < cues; index++ {
		start := index * 2
		end := start + 2
		fmt.Fprintf(&out, "%d\n%s --> %s\n你好\n\n", index+1, srtTimestamp(start), srtTimestamp(end))
	}
	if err := os.WriteFile(output, []byte(out.String()), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf(`{"srt_path":%q,"provider":"local-nllb-ct2","source_language":"en","target_language":"zh","cues_count":%d,"warnings":[]}`+"\n", output, cues)
	os.Exit(0)
}

func TestRunTranslateSRTNativeOpenAIChat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-runner-test" {
			t.Fatalf("auth = %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `[{"id":1,"text":"你好世界"}]`,
				},
			}},
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	input := filepath.Join(dir, "in.srt")
	output := filepath.Join(dir, "out.srt")
	if err := os.WriteFile(input, []byte("1\n00:00:00,000 --> 00:00:01,500\nhello world\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := DefaultRunner{
		Env: func(key string) string {
			if key == "FAST_SUB_OPENAI_BASE_URL" {
				return srv.URL
			}
			return ""
		},
	}
	result, appErr := runner.runTranslateSRT(context.Background(), CreateRequest{
		Type:           "translate_srt",
		InputPath:      input,
		OutputPath:     output,
		Provider:       "api-openai-chat",
		Model:          "gpt-test",
		Language:       "en",
		TargetLanguage: "zh",
		Options:        map[string]any{"yes": true},
		Extra:          map[string]string{"openai_chat_api_key": "sk-runner-test"},
	}, func(Update) {})
	if appErr != nil {
		t.Fatalf("runTranslateSRT error = %#v", appErr)
	}
	if result.OutputPath != output || result.Segments != 1 {
		t.Fatalf("result = %#v", result)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "你好世界") {
		t.Fatalf("output = %q", raw)
	}
}

func TestTranslateExtraOmitsWebTranslateAndPreservesNumericSRTText(t *testing.T) {
	if got := translateExtra("web-bing"); got != "" {
		t.Fatalf("translateExtra(web-bing) = %q, want empty", got)
	}
	if got := translateExtra("web-google"); got != "" {
		t.Fatalf("translateExtra(web-google) = %q, want empty", got)
	}
	if got := translateExtra("local-nllb-ct2"); got != "local-translate" {
		t.Fatalf("translateExtra(local-nllb-ct2) = %q", got)
	}
	cues := translatedSRTCueTexts("1\n00:00:00,000 --> 00:00:02,000\nfirst\n\n2\n00:00:02,000 --> 00:00:04,000\n2025\n")
	if len(cues) != 2 || cues[0] != "first" || cues[1] != "2025" {
		t.Fatalf("cues = %#v", cues)
	}
}

func TestRunnerWebHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_WEB_HELPER") != "1" {
		return
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil || len(raw) == 0 {
		return
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"schema_version": 1,
		"ok":             true,
		"text":           "你好",
	})
	os.Exit(0)
}
