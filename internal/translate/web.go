package translate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	fserrors "fast-sub/internal/errors"
	"fast-sub/internal/procutil"
)

// WebOptions configures direct Go invocation of desktop/web-translate-helper.
type WebOptions struct {
	Provider          string
	SourceLang        string
	TargetLang        string
	HelperCommand     string
	HelperArgs        []string
	ElectronRunAsNode bool
	Env               func(string) string
	Timeout           time.Duration
	SleepBetween      time.Duration
	OnProgress        func(done, total int)
}

type webHelperError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	ActionHint string `json:"action_hint"`
}

type webHelperResponse struct {
	SchemaVersion int             `json:"schema_version"`
	OK            bool            `json:"ok"`
	Text          string          `json:"text"`
	Error         *webHelperError `json:"error"`
}

// TranslateWeb translates cues directly through the packaged Node/Electron web helper.
func TranslateWeb(ctx context.Context, cues []Cue, opts WebOptions) (map[int]string, []string, *fserrors.AppError) {
	if strings.TrimSpace(opts.HelperCommand) == "" || len(opts.HelperArgs) == 0 {
		return nil, nil, fserrors.New(
			fserrors.CodeMissingDependency,
			"translating",
			"Packaged web translation helper is not configured.",
			"Repair or reinstall Fast Sub, or choose local/API translation.",
			map[string]any{"provider": opts.Provider},
		)
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	env := buildWebHelperEnv(opts.ElectronRunAsNode, opts.Env)
	translations := make(map[int]string, len(cues))
	var warnings []string

	for index, cue := range cues {
		if ctx.Err() != nil {
			return nil, warnings, fserrors.New(fserrors.CodeCanceled, "translating", "job was canceled.", "", nil)
		}
		translated, code, message, actionHint := translateOneWebCue(ctx, opts, timeout, env, cue.Text)
		if code == "" {
			translations[cue.Index] = translated
		} else {
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil, warnings, fserrors.New(fserrors.CodeCanceled, "translating", "job was canceled.", "", nil)
			}
			if isFatalWebError(code) {
				return nil, warnings, fserrors.New(
					MapWebErrorCode(code),
					"translating",
					fserrors.Redact(message),
					actionHint,
					map[string]any{"provider": opts.Provider, "helper_code": code},
				)
			}
			warnings = append(warnings, fmt.Sprintf("Cue %d kept original text (%s): %s", cue.Index, code, fserrors.Redact(message)))
			if len(cues) == 1 || (index == len(cues)-1 && len(translations) == 0) {
				return nil, warnings, fserrors.New(
					MapWebErrorCode(code),
					"translating",
					fserrors.Redact(message),
					actionHint,
					map[string]any{"provider": opts.Provider, "helper_code": code},
				)
			}
		}
		if opts.OnProgress != nil {
			opts.OnProgress(index+1, len(cues))
		}
		if opts.SleepBetween > 0 && index+1 < len(cues) {
			select {
			case <-ctx.Done():
				return nil, warnings, fserrors.New(fserrors.CodeCanceled, "translating", "job was canceled.", "", nil)
			case <-time.After(opts.SleepBetween):
			}
		}
	}
	return translations, warnings, nil
}

func translateOneWebCue(
	ctx context.Context,
	opts WebOptions,
	timeout time.Duration,
	env []string,
	text string,
) (string, string, string, string) {
	reqPayload, err := json.Marshal(map[string]any{
		"schema_version":  1,
		"provider":        opts.Provider,
		"text":            text,
		"from_language":   opts.SourceLang,
		"to_language":     opts.TargetLang,
		"timeout_seconds": timeout.Seconds(),
	})
	if err != nil {
		return "", "invalid_input", err.Error(), "Review the translation settings and try again."
	}

	callCtx, cancel := context.WithTimeout(ctx, timeout+5*time.Second)
	defer cancel()
	completed := procutil.RunWithInput(callCtx, opts.HelperCommand, opts.HelperArgs, env, reqPayload, 0)
	if errors.Is(ctx.Err(), context.Canceled) {
		return "", "canceled", "job was canceled.", ""
	}
	if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
		return "", "provider_timeout", fmt.Sprintf("%s timed out after %.0fs.", opts.Provider, timeout.Seconds()), "Try again later or choose local/API translation."
	}

	var resp webHelperResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(completed.Stdout)), &resp); err != nil {
		if completed.Err != nil {
			detail := strings.TrimSpace(completed.Stderr)
			if detail == "" {
				detail = completed.Err.Error()
			}
			return "", "helper_start_failed", "Web translation helper failed: " + fserrors.Redact(detail), "Repair or reinstall Fast Sub, or choose local/API translation."
		}
		return "", "provider_response_changed", "Web translation helper returned invalid JSON.", "Try again later or choose local/API translation."
	}
	if resp.OK && strings.TrimSpace(resp.Text) != "" {
		return resp.Text, "", "", ""
	}
	if resp.Error != nil {
		code := strings.TrimSpace(resp.Error.Code)
		if code == "" {
			code = "provider_failed"
		}
		msg := strings.TrimSpace(resp.Error.Message)
		if msg == "" {
			msg = "Web translation failed."
		}
		return "", code, msg, strings.TrimSpace(resp.Error.ActionHint)
	}
	return "", "provider_failed", "Web translation returned an empty result.", "Try again later or choose local/API translation."
}

func isFatalWebError(code string) bool {
	switch code {
	case "missing_dependency", "missing_helper", "missing_node_runtime", "helper_start_failed", "region_blocked", "rate_limited", "invalid_input":
		return true
	default:
		return false
	}
}

// MapWebErrorCode translates helper error codes into canonical Fast Sub AppError codes.
func MapWebErrorCode(code string) string {
	switch code {
	case "missing_dependency", "missing_helper", "missing_node_runtime", "helper_start_failed":
		return fserrors.CodeMissingDependency
	case "invalid_input", "invalid_options":
		return fserrors.CodeInvalidInput
	case "canceled":
		return fserrors.CodeCanceled
	default:
		return fserrors.CodeProviderUnavailable
	}
}

func buildWebHelperEnv(electronRunAsNode bool, getenv func(string) string) []string {
	if getenv == nil {
		getenv = os.Getenv
	}
	keep := []string{"PATH", "PATHEXT", "SYSTEMROOT", "WINDIR", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "TEMP", "TMP", "GO_WANT_WEB_HELPER", "GO_WANT_WEB_HELPER_MODE"}
	env := make([]string, 0, len(keep)+1)
	for _, key := range keep {
		if value := getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	if electronRunAsNode {
		env = append(env, "ELECTRON_RUN_AS_NODE=1")
	}
	return env
}
