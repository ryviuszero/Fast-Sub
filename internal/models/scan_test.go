package models

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func testSHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestScanLocalWeightsMatchesAndHardlinksSingleFileModel(t *testing.T) {
	storeRoot := t.TempDir()
	cacheRoot := t.TempDir()

	payload := []byte("ggml-tiny-weights-payload-v1")
	hash := testSHA256Hex(payload)
	// Put inside HuggingFace-style blobs filename (renamed from ggml-tiny.bin) to prove hash+size matching works.
	blobDir := filepath.Join(cacheRoot, "models--ggerganov--whisper.cpp", "blobs")
	if err := os.MkdirAll(blobDir, 0o755); err != nil {
		t.Fatal(err)
	}
	srcFile := filepath.Join(blobDir, hash)
	if err := os.WriteFile(srcFile, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	manifest := Manifest{
		SchemaVersion: 1,
		Models: []ManifestEntry{
			{
				ID:            "whisper-tiny",
				Name:          "Whisper Tiny",
				Type:          "asr",
				Backend:       "whisper_cpp",
				ArtifactKind:  "weights",
				InstallLayout: "file",
				URLs:          []string{"https://example.com/ggml-tiny.bin"},
				SHA256:        hash,
				SizeBytes:     int64(len(payload)),
				RequiredFiles: []ManifestFile{
					{Path: "ggml-tiny.bin", SizeBytes: int64(len(payload)), SHA256: hash, URLs: []string{"https://example.com/ggml-tiny.bin"}},
				},
			},
		},
	}

	store := Store{Root: storeRoot}
	dry, err := store.ScanLocalWeights([]string{cacheRoot}, manifest, false)
	if err != nil {
		t.Fatalf("dry scan failed: %v", err)
	}
	if len(dry.ScannedRoots) != 1 || dry.ReusedCount != 0 || dry.SavedBytes != 0 {
		t.Fatalf("unexpected dry scan summary: %+v", dry)
	}
	if len(dry.Matches) != 1 || dry.Matches[0].ModelID != "whisper-tiny" || dry.Matches[0].Mode != "matched" || dry.Matches[0].Linked {
		t.Fatalf("unexpected dry matches: %+v", dry.Matches)
	}
	if store.Verify(manifest.Models[0]).Installed {
		t.Fatalf("dry scan must not install model")
	}

	applied, err := store.ScanLocalWeights([]string{cacheRoot}, manifest, true)
	if err != nil {
		t.Fatalf("apply scan failed: %v", err)
	}
	if applied.ReusedCount != 1 || applied.SavedBytes != int64(len(payload)) {
		t.Fatalf("unexpected applied scan summary: %+v", applied)
	}
	if len(applied.Matches) != 1 || !applied.Matches[0].Linked || applied.Matches[0].Mode != "hardlinked" {
		t.Fatalf("unexpected applied match: %+v", applied.Matches)
	}
	if status := store.Verify(manifest.Models[0]); !status.Installed {
		t.Fatalf("expected reused model to verify as installed: %+v", status)
	}
}

func TestScanLocalWeightsIgnoresWrongHashAndStoreRoot(t *testing.T) {
	storeRoot := t.TempDir()
	cacheRoot := t.TempDir()

	expected := []byte("real-model-bytes-1234")
	corrupt := []byte("fake-model-bytes-1234")
	if len(expected) != len(corrupt) {
		t.Fatal("test payloads must share length")
	}
	if err := os.WriteFile(filepath.Join(cacheRoot, "ggml-base.bin"), corrupt, 0o644); err != nil {
		t.Fatal(err)
	}

	manifest := Manifest{
		SchemaVersion: 1,
		Models: []ManifestEntry{
			{
				ID:            "whisper-base",
				Name:          "Whisper Base",
				Type:          "asr",
				Backend:       "whisper_cpp",
				ArtifactKind:  "weights",
				InstallLayout: "file",
				URLs:          []string{"https://example.com/ggml-base.bin"},
				SHA256:        testSHA256Hex(expected),
				SizeBytes:     int64(len(expected)),
				RequiredFiles: []ManifestFile{
					{Path: "ggml-base.bin", SizeBytes: int64(len(expected)), SHA256: testSHA256Hex(expected), URLs: []string{"https://example.com/ggml-base.bin"}},
				},
			},
		},
	}

	store := Store{Root: storeRoot}
	res, err := store.ScanLocalWeights([]string{storeRoot, cacheRoot, filepath.Join(cacheRoot, "missing-dir")}, manifest, true)
	if err != nil {
		t.Fatalf("scan failed: %v", err)
	}
	if len(res.ScannedRoots) != 1 {
		t.Fatalf("expected only existing external root scanned, got %v", res.ScannedRoots)
	}
	if len(res.Matches) != 0 || res.ReusedCount != 0 {
		t.Fatalf("expected corrupt file and storeRoot to be ignored, got %+v", res)
	}
}

func TestScanLocalWeightsMatchesDirectoryModelAndRejectsPartial(t *testing.T) {
	storeRoot := t.TempDir()
	cacheRoot := t.TempDir()

	encoder := []byte("encoder-onnx-bytes")
	decoder := []byte("decoder-onnx-bytes")

	snapDir := filepath.Join(cacheRoot, "models--sherpa", "snapshots", "main")
	blobDir := filepath.Join(cacheRoot, "models--sherpa", "blobs")
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(blobDir, 0o755); err != nil {
		t.Fatal(err)
	}
	blobEnc := filepath.Join(blobDir, "enc.blob")
	if err := os.WriteFile(blobEnc, encoder, 0o644); err != nil {
		t.Fatal(err)
	}
	relBlobEnc, err := filepath.Rel(snapDir, blobEnc)
	if err != nil {
		t.Fatal(err)
	}
	// Relative symlink in snapshots/main just like HuggingFace hub caches; scan snapDir directly to force symlink resolution.
	if err := os.Symlink(relBlobEnc, filepath.Join(snapDir, "encoder.onnx")); err != nil {
		t.Skipf("symlink unsupported in environment: %v", err)
	}
	cacheRoot = snapDir

	entry := ManifestEntry{
		ID:            "sensevoice-small",
		Name:          "SenseVoice Small",
		Type:          "asr",
		Backend:       "sherpa_onnx",
		ArtifactKind:  "weights",
		InstallLayout: "directory",
		SizeBytes:     int64(len(encoder) + len(decoder)),
		RequiredFiles: []ManifestFile{
			{Path: "encoder.onnx", SizeBytes: int64(len(encoder)), SHA256: testSHA256Hex(encoder), URLs: []string{"https://example.com/encoder.onnx"}},
			{Path: "decoder.onnx", SizeBytes: int64(len(decoder)), SHA256: testSHA256Hex(decoder), URLs: []string{"https://example.com/decoder.onnx"}},
		},
	}
	manifest := Manifest{SchemaVersion: 1, Models: []ManifestEntry{entry}}

	store := Store{Root: storeRoot}
	partial, err := store.ScanLocalWeights([]string{cacheRoot}, manifest, true)
	if err != nil {
		t.Fatalf("partial scan failed: %v", err)
	}
	if len(partial.Matches) != 0 || partial.ReusedCount != 0 {
		t.Fatalf("expected partial directory match to be rejected, got %+v", partial)
	}

	if err := os.WriteFile(filepath.Join(snapDir, "decoder.onnx"), decoder, 0o644); err != nil {
		t.Fatal(err)
	}
	complete, err := store.ScanLocalWeights([]string{cacheRoot}, manifest, true)
	if err != nil {
		t.Fatalf("complete scan failed: %v", err)
	}
	if complete.ReusedCount != 1 || len(complete.Matches) != 1 || !complete.Matches[0].Linked {
		t.Fatalf("expected complete directory match, got %+v", complete)
	}
	if status := store.Verify(entry); !status.Installed {
		t.Fatalf("expected complete reused directory model to verify: %+v", status)
	}
}

func TestDefaultScanRootsReturnsCleanSlice(t *testing.T) {
	roots := DefaultScanRoots()
	if roots == nil {
		t.Fatalf("DefaultScanRoots must never return nil")
	}
	seen := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		if _, dup := seen[root]; dup {
			t.Fatalf("duplicate root %q in %v", root, roots)
		}
		seen[root] = struct{}{}
	}
}
