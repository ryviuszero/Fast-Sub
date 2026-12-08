package downloads

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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

func TestHTTPBackendSegmentedDownload(t *testing.T) {
	payload := bytes.Repeat([]byte("fast-sub-segmented-chunk-0123456789!"), 2000) // ~72 KiB
	var mu sync.Mutex
	rangeHeaders := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"seg-v1"`)
		w.Header().Set("Accept-Ranges", "bytes")
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		rng := r.Header.Get("Range")
		mu.Lock()
		rangeHeaders = append(rangeHeaders, rng)
		mu.Unlock()
		if !strings.HasPrefix(rng, "bytes=") {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			_, _ = w.Write(payload)
			return
		}
		var start, end int
		if _, err := fmt.Sscanf(strings.TrimPrefix(rng, "bytes="), "%d-%d", &start, &end); err != nil {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if start < 0 || end >= len(payload) || end < start {
			http.Error(w, "out of range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(payload[start : end+1])
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	result, err := (HTTPBackend{}).Download(context.Background(), Request{
		URL:             server.URL,
		PartPath:        part,
		Connections:     4,
		MinSegmentBytes: 8192,
	})
	if err != nil {
		t.Fatalf("segmented download failed: %v", err)
	}
	if !result.Segmented || result.Connections != 4 || result.BytesWritten != int64(len(payload)) {
		t.Fatalf("unexpected segmented result = %#v", result)
	}
	if len(rangeHeaders) < 4 {
		t.Fatalf("expected >= 4 range requests, got %#v", rangeHeaders)
	}
	got, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	wantSum := sha256.Sum256(payload)
	gotSum := sha256.Sum256(got)
	if !bytes.Equal(gotSum[:], wantSum[:]) {
		t.Fatalf("sha256 mismatch: got %s, want %s", hex.EncodeToString(gotSum[:]), hex.EncodeToString(wantSum[:]))
	}
}

func TestHTTPBackendSegmentedFallsBackWithoutAcceptRanges(t *testing.T) {
	payload := bytes.Repeat([]byte("no-range-support-"), 1024)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Header.Get("Range") != "" {
			t.Fatalf("unexpected Range header when Accept-Ranges absent: %q", r.Header.Get("Range"))
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	result, err := (HTTPBackend{}).Download(context.Background(), Request{
		URL:             server.URL,
		PartPath:        part,
		Connections:     4,
		MinSegmentBytes: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Segmented {
		t.Fatalf("expected single-stream fallback, got %#v", result)
	}
	got, err := os.ReadFile(part)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch")
	}
}

func TestHTTPBackendSegmentedAbortsCleanlyOnSegmentError(t *testing.T) {
	payload := bytes.Repeat([]byte("err-seg-"), 2048)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		if strings.HasPrefix(r.Header.Get("Range"), "bytes=0-") {
			var start, end int
			_, _ = fmt.Sscanf(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "%d-%d", &start, &end)
			w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[start : end+1])
			return
		}
		http.Error(w, "segment failure", http.StatusInternalServerError)
	}))
	defer server.Close()

	part := filepath.Join(t.TempDir(), "model.bin.part")
	_, err := (HTTPBackend{}).Download(context.Background(), Request{
		URL:             server.URL,
		PartPath:        part,
		Connections:     4,
		MinSegmentBytes: 4096,
	})
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 segment error, got %v", err)
	}
	if _, statErr := os.Stat(part); !os.IsNotExist(statErr) {
		t.Fatalf("expected failed sparse part file removed, stat err = %v", statErr)
	}
}
