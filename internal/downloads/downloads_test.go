package downloads

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultHTTPClientDoesNotSetWholeDownloadTimeout(t *testing.T) {
	client := defaultHTTPClient()
	if client.Timeout != 0 {
		t.Fatalf("default client should not cap whole model downloads, got %s", client.Timeout)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("default transport = %T", client.Transport)
	}
	if transport.ResponseHeaderTimeout <= 0 {
		t.Fatal("default client should still bound response header waits")
	}
}

func TestHTTPBackendResumeWithRange(t *testing.T) {
	payload := []byte("hello world")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		if r.Method == http.MethodHead {
			return
		}
		if r.Header.Get("Range") != "bytes=5-" {
			t.Fatalf("Range = %q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", "bytes 5-10/11")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[5:])
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	if err := os.WriteFile(part, payload[:5], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(part, metadata{URL: server.URL, ETag: `"v1"`}); err != nil {
		t.Fatal(err)
	}
	result, err := HTTPBackend{}.Download(context.Background(), Request{URL: server.URL, PartPath: part})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Resumed || result.Restarted {
		t.Fatalf("result = %#v", result)
	}
	raw, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(payload) {
		t.Fatalf("part = %q", raw)
	}
}

func TestHTTPBackendRestartsWhenETagChanges(t *testing.T) {
	payload := []byte("new payload")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"new"`)
		if r.Method == http.MethodHead {
			return
		}
		if r.Header.Get("Range") != "" {
			t.Fatalf("Range should be cleared after ETag change, got %q", r.Header.Get("Range"))
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	if err := os.WriteFile(part, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(part, metadata{URL: server.URL, ETag: `"old"`}); err != nil {
		t.Fatal(err)
	}
	result, err := HTTPBackend{}.Download(context.Background(), Request{URL: server.URL, PartPath: part})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resumed || !result.Restarted {
		t.Fatalf("result = %#v", result)
	}
	raw, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(payload) {
		t.Fatalf("part = %q", raw)
	}
}

func TestHTTPBackendRestartsWhenValidatorMissing(t *testing.T) {
	payload := []byte("new payload")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			return
		}
		if r.Header.Get("Range") != "" {
			t.Fatalf("Range should be cleared when prior ETag cannot be confirmed, got %q", r.Header.Get("Range"))
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	if err := os.WriteFile(part, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(part, metadata{URL: server.URL, ETag: `"old"`}); err != nil {
		t.Fatal(err)
	}
	result, err := HTTPBackend{}.Download(context.Background(), Request{URL: server.URL, PartPath: part})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resumed || !result.Restarted {
		t.Fatalf("result = %#v", result)
	}
}

func TestHTTPBackendRestartsWhenMetadataMissing(t *testing.T) {
	payload := []byte("new payload")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			return
		}
		if r.Header.Get("Range") != "" {
			t.Fatalf("Range should be cleared when metadata is missing, got %q", r.Header.Get("Range"))
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	if err := os.WriteFile(part, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := HTTPBackend{}.Download(context.Background(), Request{URL: server.URL, PartPath: part})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resumed || !result.Restarted {
		t.Fatalf("result = %#v", result)
	}
}

func TestHTTPBackendRestartsWhenMetadataHasNoValidators(t *testing.T) {
	payload := []byte("new payload")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			return
		}
		if r.Header.Get("Range") != "" {
			t.Fatalf("Range should be cleared when metadata has no validators, got %q", r.Header.Get("Range"))
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	if err := os.WriteFile(part, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(part, metadata{URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	result, err := HTTPBackend{}.Download(context.Background(), Request{URL: server.URL, PartPath: part})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resumed || !result.Restarted {
		t.Fatalf("result = %#v", result)
	}
}

func TestHTTPBackendRedactsCredentialURLInErrors(t *testing.T) {
	part := filepath.Join(t.TempDir(), "model.bin.part")
	_, err := HTTPBackend{}.Download(context.Background(), Request{
		URL:      "http://user:pass@127.0.0.1:1/model.bin?token=secret",
		PartPath: part,
	})
	if err == nil {
		t.Fatal("expected download error")
	}
	message := err.Error()
	if strings.Contains(message, "user") || strings.Contains(message, "pass") || strings.Contains(message, "token=secret") {
		t.Fatalf("error leaked credential URL: %s", message)
	}
}

func TestHTTPBackendRedactsMalformedURLInErrors(t *testing.T) {
	part := filepath.Join(t.TempDir(), "model.bin.part")
	_, err := HTTPBackend{}.Download(context.Background(), Request{
		URL:      "http://user:pass@%zz/model.bin?token=secret",
		PartPath: part,
	})
	if err == nil {
		t.Fatal("expected malformed URL error")
	}
	message := err.Error()
	if strings.Contains(message, "user") || strings.Contains(message, "pass") || strings.Contains(message, "token=secret") {
		t.Fatalf("error leaked malformed URL secret: %s", message)
	}
}

func TestHTTPBackendInterruptedDownloadPersistsMetadataAndResumes(t *testing.T) {
	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		if r.Method == http.MethodHead {
			return
		}
		attempts++
		if attempts == 1 {
			w.Header().Set("Content-Length", "36")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:10])
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			// Abort connection early so client observes unexpected EOF after writing 10 bytes.
			if hijacker, ok := w.(http.Hijacker); ok {
				conn, _, err := hijacker.Hijack()
				if err == nil {
					_ = conn.Close()
				}
			}
			return
		}
		if r.Header.Get("Range") != "bytes=10-" {
			t.Fatalf("expected Range bytes=10-, got %q", r.Header.Get("Range"))
		}
		w.Header().Set("Content-Range", "bytes 10-35/36")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[10:])
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	if _, err := (HTTPBackend{}).Download(context.Background(), Request{URL: server.URL, PartPath: part}); err == nil {
		t.Fatal("expected first interrupted download to fail")
	}
	meta, err := readMetadata(part)
	if err != nil || meta.ETag != `"v1"` {
		t.Fatalf("expected metadata persisted before body EOF, got meta=%#v err=%v", meta, err)
	}

	result, err := (HTTPBackend{}).Download(context.Background(), Request{URL: server.URL, PartPath: part})
	if err != nil {
		t.Fatalf("second download failed: %v", err)
	}
	if !result.Resumed {
		t.Fatalf("expected second download to resume, got %#v", result)
	}
	got, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("got %q, want %q", got, payload)
	}
}

func TestHTTPBackendRestartsOn416RangeNotSatisfiable(t *testing.T) {
	payload := []byte("fresh-payload")
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		if r.Method == http.MethodHead {
			return
		}
		requests = append(requests, r.Header.Get("Range"))
		if r.Header.Get("Range") != "" {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	if err := os.WriteFile(part, []byte("oversized-stale-partial-file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(part, metadata{URL: server.URL, ETag: `"v1"`}); err != nil {
		t.Fatal(err)
	}

	result, err := (HTTPBackend{}).Download(context.Background(), Request{URL: server.URL, PartPath: part})
	if err != nil {
		t.Fatal(err)
	}
	if result.Resumed || !result.Restarted {
		t.Fatalf("expected restart after 416, got %#v", result)
	}
	if len(requests) != 2 || requests[0] == "" || requests[1] != "" {
		t.Fatalf("expected ranged GET then clean GET, got %#v", requests)
	}
	got, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("got %q, want %q", got, payload)
	}
}

