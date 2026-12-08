// Package downloads implements Fast Sub's native HTTP download backend.
package downloads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	metadataSuffix            = ".meta.json"
	defaultSegmentConnections = 8
	defaultMinSegmentBytes    = int64(4 * 1024 * 1024)
)

// Backend downloads one URL to a target .part file.
type Backend interface {
	Download(ctx context.Context, request Request) (Result, error)
}

// Request describes a resumable HTTP file download.
type Request struct {
	URL             string
	PartPath        string
	Client          *http.Client
	Label           string
	Progress        ProgressFunc
	Connections     int
	MinSegmentBytes int64
}

// ProgressFunc receives byte progress for one download.
type ProgressFunc func(label string, downloaded, total int64)

// Result captures download behavior needed by model installation reports.
type Result struct {
	URL           string `json:"url"`
	Path          string `json:"path"`
	BytesWritten  int64  `json:"bytes_written"`
	Resumed       bool   `json:"resumed"`
	Restarted     bool   `json:"restarted"`
	Segmented     bool   `json:"segmented,omitempty"`
	Connections   int    `json:"connections,omitempty"`
	StatusCode    int    `json:"status_code"`
	ETag          string `json:"etag,omitempty"`
	LastModified  string `json:"last_modified,omitempty"`
	AcceptRanges  string `json:"accept_ranges,omitempty"`
	ContentLength int64  `json:"content_length,omitempty"`
}

// HTTPBackend is the default native-http downloader.
type HTTPBackend struct {
	Client *http.Client
}

type metadata struct {
	URL          string `json:"url"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
}

type segmentedProbe struct {
	Total        int64
	ETag         string
	LastModified string
	AcceptRanges string
}

// Download retrieves request.URL into request.PartPath, resuming when safe.
func (b HTTPBackend) Download(ctx context.Context, request Request) (Result, error) {
	client := request.Client
	if client == nil {
		client = b.Client
	}
	if client == nil {
		client = defaultHTTPClient()
	}
	if request.URL == "" {
		return Result{}, fmt.Errorf("download URL is empty")
	}
	if request.PartPath == "" {
		return Result{}, fmt.Errorf("part path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(request.PartPath), 0o700); err != nil {
		return Result{}, fmt.Errorf("create part directory: %w", err)
	}

	restarted := false
	resumeFrom := fileSize(request.PartPath)
	meta, metaErr := readMetadata(request.PartPath)
	if resumeFrom > 0 && metaErr != nil {
		if err := removePartAndMeta(request.PartPath); err != nil {
			return Result{}, err
		}
		resumeFrom = 0
		restarted = true
	}
	if resumeFrom > 0 && shouldRestartForMetadata(ctx, client, request.URL, meta) {
		if err := removePartAndMeta(request.PartPath); err != nil {
			return Result{}, err
		}
		resumeFrom = 0
		restarted = true
	}

	connections := request.Connections
	if connections <= 0 {
		connections = defaultSegmentConnections
	}
	minSegmentBytes := request.MinSegmentBytes
	if minSegmentBytes <= 0 {
		minSegmentBytes = defaultMinSegmentBytes
	}
	if resumeFrom == 0 && connections > 1 {
		if probe, ok := probeSegmented(ctx, client, request.URL, minSegmentBytes); ok {
			result, segErr, canFallback := downloadSegmented(ctx, client, request, probe, connections, restarted)
			if segErr == nil {
				return result, nil
			}
			if !canFallback || ctx.Err() != nil {
				return Result{}, segErr
			}
		}
	}

	resp, err := doDownloadRequest(ctx, client, request.URL, resumeFrom)
	if err != nil {
		return Result{}, err
	}
	if resumeFrom > 0 && resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		_ = resp.Body.Close()
		if err := removePartAndMeta(request.PartPath); err != nil {
			return Result{}, err
		}
		resumeFrom = 0
		restarted = true
		resp, err = doDownloadRequest(ctx, client, request.URL, 0)
		if err != nil {
			return Result{}, err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("download %s returned HTTP %d", RedactURL(request.URL), resp.StatusCode)
	}

	appendMode := resumeFrom > 0 && resp.StatusCode == http.StatusPartialContent
	if resumeFrom > 0 && !appendMode {
		if err := removePartAndMeta(request.PartPath); err != nil {
			return Result{}, err
		}
		resumeFrom = 0
		restarted = true
	}
	flags := os.O_CREATE | os.O_WRONLY
	if appendMode {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	file, err := os.OpenFile(request.PartPath, flags, 0o600)
	if err != nil {
		return Result{}, fmt.Errorf("open part file: %w", err)
	}
	newMeta := metadata{
		URL:          request.URL,
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
	}
	_ = writeMetadata(request.PartPath, newMeta)
	startFrom := resumeFrom
	currentDownloaded := resumeFrom
	total := responseTotal(resp.Header.Get("Content-Length"), startFrom, appendMode)
	label := request.Label
	if label == "" {
		label = filepath.Base(request.PartPath)
	}
	emitProgress(request.Progress, label, currentDownloaded, total)
	written, copyErr := copyWithProgress(file, resp.Body, func(delta int64) {
		currentDownloaded += delta
		emitProgress(request.Progress, label, currentDownloaded, total)
	})
	closeErr := file.Close()
	if copyErr != nil {
		return Result{}, fmt.Errorf("write part file: %w", copyErr)
	}
	if closeErr != nil {
		return Result{}, fmt.Errorf("close part file: %w", closeErr)
	}
	return Result{
		URL:           RedactURL(request.URL),
		Path:          request.PartPath,
		BytesWritten:  startFrom + written,
		Resumed:       appendMode,
		Restarted:     restarted,
		StatusCode:    resp.StatusCode,
		ETag:          newMeta.ETag,
		LastModified:  newMeta.LastModified,
		AcceptRanges:  resp.Header.Get("Accept-Ranges"),
		ContentLength: contentLength(resp.Header.Get("Content-Length")),
	}, nil
}

func probeSegmented(ctx context.Context, client *http.Client, rawURL string, minSegmentBytes int64) (segmentedProbe, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return segmentedProbe{}, false
	}
	resp, err := client.Do(req)
	if err != nil {
		return segmentedProbe{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return segmentedProbe{}, false
	}
	acceptRanges := resp.Header.Get("Accept-Ranges")
	if !strings.Contains(strings.ToLower(acceptRanges), "bytes") {
		return segmentedProbe{}, false
	}
	total := contentLength(resp.Header.Get("Content-Length"))
	if total < minSegmentBytes || total <= 1 {
		return segmentedProbe{}, false
	}
	return segmentedProbe{
		Total:        total,
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
		AcceptRanges: acceptRanges,
	}, true
}

func downloadSegmented(
	ctx context.Context,
	client *http.Client,
	request Request,
	probe segmentedProbe,
	connections int,
	restarted bool,
) (Result, error, bool) {
	if int64(connections) > probe.Total {
		connections = int(probe.Total)
	}
	file, err := os.OpenFile(request.PartPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return Result{}, fmt.Errorf("open part file: %w", err), true
	}
	if err := file.Truncate(probe.Total); err != nil {
		_ = file.Close()
		_ = removePartAndMeta(request.PartPath)
		return Result{}, fmt.Errorf("allocate part file: %w", err), true
	}
	newMeta := metadata{
		URL:          request.URL,
		ETag:         probe.ETag,
		LastModified: probe.LastModified,
	}
	_ = writeMetadata(request.PartPath, newMeta)

	label := request.Label
	if label == "" {
		label = filepath.Base(request.PartPath)
	}
	emitProgress(request.Progress, label, 0, probe.Total)

	segCtx, segCancel := context.WithCancel(ctx)
	defer segCancel()

	chunkSize := probe.Total / int64(connections)
	remainder := probe.Total % int64(connections)

	var wg sync.WaitGroup
	var totalWritten atomic.Int64
	var progressMu sync.Mutex
	var errOnce sync.Once
	var firstErr error
	var fallback atomic.Bool

	recordErr := func(err error, allowFallback bool) {
		if allowFallback {
			fallback.Store(true)
		}
		errOnce.Do(func() {
			firstErr = err
		})
		segCancel()
	}

	var cursor int64
	for i := 0; i < connections; i++ {
		size := chunkSize
		if int64(i) < remainder {
			size++
		}
		start := cursor
		end := start + size - 1
		cursor += size

		wg.Add(1)
		go func(start, end, expected int64) {
			defer wg.Done()
			req, reqErr := http.NewRequestWithContext(segCtx, http.MethodGet, request.URL, nil)
			if reqErr != nil {
				recordErr(fmt.Errorf("invalid download URL: %s", RedactURL(request.URL)), false)
				return
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
			resp, doErr := client.Do(req)
			if doErr != nil {
				recordErr(fmt.Errorf("download %s failed: request failed", RedactURL(request.URL)), false)
				return
			}
			defer resp.Body.Close()

			if resp.StatusCode == http.StatusOK {
				recordErr(fmt.Errorf("download %s returned HTTP 200 without range partial content", RedactURL(request.URL)), true)
				return
			}
			if resp.StatusCode != http.StatusPartialContent {
				recordErr(fmt.Errorf("download %s returned HTTP %d", RedactURL(request.URL), resp.StatusCode), false)
				return
			}

			var segmentWritten int64
			offset := start
			buf := make([]byte, 64*1024)
			for {
				nr, readErr := resp.Body.Read(buf)
				if nr > 0 {
					if segmentWritten+int64(nr) > expected {
						recordErr(fmt.Errorf("segment %d-%d exceeded expected size", start, end), false)
						return
					}
					nw, writeErr := file.WriteAt(buf[:nr], offset)
					if nw > 0 {
						offset += int64(nw)
						segmentWritten += int64(nw)
						done := totalWritten.Add(int64(nw))
						progressMu.Lock()
						emitProgress(request.Progress, label, done, probe.Total)
						progressMu.Unlock()
					}
					if writeErr != nil {
						recordErr(fmt.Errorf("write part file: %w", writeErr), false)
						return
					}
					if nw != nr {
						recordErr(io.ErrShortWrite, false)
						return
					}
				}
				if readErr == io.EOF {
					break
				}
				if readErr != nil {
					recordErr(fmt.Errorf("write part file: %w", readErr), false)
					return
				}
			}
			if segmentWritten != expected {
				recordErr(fmt.Errorf("segment %d-%d incomplete: wrote %d of %d bytes", start, end, segmentWritten, expected), false)
			}
		}(start, end, size)
	}

	wg.Wait()
	closeErr := file.Close()
	if firstErr != nil {
		_ = removePartAndMeta(request.PartPath)
		return Result{}, firstErr, fallback.Load()
	}
	if closeErr != nil {
		_ = removePartAndMeta(request.PartPath)
		return Result{}, fmt.Errorf("close part file: %w", closeErr), false
	}

	return Result{
		URL:           RedactURL(request.URL),
		Path:          request.PartPath,
		BytesWritten:  probe.Total,
		Restarted:     restarted,
		Segmented:     true,
		Connections:   connections,
		StatusCode:    http.StatusPartialContent,
		ETag:          probe.ETag,
		LastModified:  probe.LastModified,
		AcceptRanges:  probe.AcceptRanges,
		ContentLength: probe.Total,
	}, nil, false
}

func doDownloadRequest(ctx context.Context, client *http.Client, rawURL string, resumeFrom int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid download URL: %s", RedactURL(rawURL))
	}
	if resumeFrom > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", resumeFrom))
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s failed: request failed", RedactURL(rawURL))
	}
	return resp, nil
}

func defaultHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   30 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          16,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   30 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}
}

// Sha256File returns the lowercase SHA-256 digest for a file.
func Sha256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func shouldRestartForMetadata(ctx context.Context, client *http.Client, url string, old metadata) bool {
	if old.URL != "" && old.URL != url {
		return true
	}
	if old.ETag == "" && old.LastModified == "" {
		return true
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return true
	}
	resp, err := client.Do(req)
	if err != nil {
		return true
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return true
	}
	etag := resp.Header.Get("ETag")
	lastModified := resp.Header.Get("Last-Modified")
	if old.ETag != "" && etag == "" {
		return true
	}
	if old.LastModified != "" && lastModified == "" {
		return true
	}
	if old.ETag != "" && etag != "" && old.ETag != etag {
		return true
	}
	if old.LastModified != "" && lastModified != "" && old.LastModified != lastModified {
		return true
	}
	return false
}

// RedactURL removes credentials and query strings from URLs before error output.
func RedactURL(value string) string {
	parsed, err := url.Parse(value)
	if err != nil {
		return "[redacted-url]"
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	return parsed.String()
}

func readMetadata(partPath string) (metadata, error) {
	var meta metadata
	raw, err := os.ReadFile(partPath + metadataSuffix)
	if err != nil {
		return meta, err
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return metadata{}, err
	}
	return meta, nil
}

func writeMetadata(partPath string, meta metadata) error {
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return os.WriteFile(partPath+metadataSuffix, raw, 0o600)
}

func removePartAndMeta(partPath string) error {
	if err := os.Remove(partPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove partial download: %w", err)
	}
	if err := os.Remove(partPath + metadataSuffix); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove partial metadata: %w", err)
	}
	return nil
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0
	}
	return info.Size()
}

func contentLength(value string) int64 {
	if value == "" {
		return 0
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}

func responseTotal(contentLengthHeader string, resumeFrom int64, appendMode bool) int64 {
	length := contentLength(contentLengthHeader)
	if length <= 0 {
		return 0
	}
	if appendMode {
		return resumeFrom + length
	}
	return length
}

func copyWithProgress(dst io.Writer, src io.Reader, progress func(delta int64)) (int64, error) {
	buffer := make([]byte, 64*1024)
	var written int64
	for {
		nr, readErr := src.Read(buffer)
		if nr > 0 {
			nw, writeErr := dst.Write(buffer[:nr])
			if nw > 0 {
				written += int64(nw)
				progress(int64(nw))
			}
			if writeErr != nil {
				return written, writeErr
			}
			if nr != nw {
				return written, io.ErrShortWrite
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				return written, nil
			}
			return written, readErr
		}
	}
}

func emitProgress(progress ProgressFunc, label string, downloaded, total int64) {
	if progress != nil {
		progress(label, downloaded, total)
	}
}
