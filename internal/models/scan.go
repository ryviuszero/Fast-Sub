package models

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// LocalWeightMatch describes one reusable local model weight discovered on disk.
type LocalWeightMatch struct {
	ModelID    string `json:"model_id"`
	ModelName  string `json:"model_name"`
	SourcePath string `json:"source_path"`
	TargetPath string `json:"target_path"`
	SizeBytes  int64  `json:"size_bytes"`
	SHA256     string `json:"sha256"`
	Linked     bool   `json:"linked"`
	Mode       string `json:"mode"` // "matched", "hardlinked", "copied"
}

// LocalWeightScanResult summarizes scanning local model/cache directories for reusable weights.
type LocalWeightScanResult struct {
	ScannedRoots []string           `json:"scanned_roots"`
	Matches      []LocalWeightMatch `json:"matches"`
	ReusedCount  int                `json:"reused_count"`
	SavedBytes   int64              `json:"saved_bytes"`
}

type scanFileRequirement struct {
	entryIdx int
	plan     InstallPlan
	fileIdx  int
	file     PlanFile
}

// DefaultScanRoots returns deduplicated, existing model cache directories for the current OS.
func DefaultScanRoots() []string {
	var candidates []string
	home, _ := os.UserHomeDir()
	xdgCache := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME"))
	hfHome := strings.TrimSpace(os.Getenv("HF_HOME"))

	if hfHome != "" {
		candidates = append(candidates, filepath.Join(hfHome, "hub"))
	}
	if xdgCache != "" {
		candidates = append(candidates,
			filepath.Join(xdgCache, "huggingface", "hub"),
			filepath.Join(xdgCache, "whisper"),
			filepath.Join(xdgCache, "whisper.cpp"),
		)
	}
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".cache", "huggingface", "hub"),
			filepath.Join(home, ".cache", "whisper"),
			filepath.Join(home, ".cache", "whisper.cpp"),
			filepath.Join(home, ".local", "share", "pywhispercpp", "models"),
			filepath.Join(home, ".fastsub", "models"),
			filepath.Join(home, ".ollama", "models"),
			filepath.Join(home, ".lmstudio", "models"),
		)
		if runtime.GOOS == "darwin" {
			candidates = append(candidates,
				filepath.Join(home, "Library", "Caches", "huggingface", "hub"),
				filepath.Join(home, "Library", "Application Support", "whisper"),
				filepath.Join(home, "Library", "Application Support", "whisper.cpp"),
			)
		}
	}
	if runtime.GOOS == "windows" {
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			candidates = append(candidates,
				filepath.Join(localAppData, "huggingface", "hub"),
				filepath.Join(localAppData, "whisper"),
				filepath.Join(localAppData, "whisper.cpp"),
			)
		}
	}

	out := make([]string, 0, len(candidates))
	seen := make(map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		cleaned := canonicalPath(candidate)
		if cleaned == "" {
			continue
		}
		if _, ok := seen[cleaned]; ok {
			continue
		}
		info, err := os.Stat(cleaned)
		if err != nil || !info.IsDir() {
			continue
		}
		seen[cleaned] = struct{}{}
		out = append(out, cleaned)
	}
	return out
}

// ScanLocalWeights walks roots looking for SHA256-verified weights matching uninstalled manifest entries.
// When apply is true, complete matches are linked (hardlink with copy fallback) into the managed store.
func (s Store) ScanLocalWeights(roots []string, manifest Manifest, apply bool) (LocalWeightScanResult, error) {
	result := LocalWeightScanResult{
		ScannedRoots: make([]string, 0),
		Matches:      make([]LocalWeightMatch, 0),
	}

	if len(roots) == 0 {
		roots = DefaultScanRoots()
	}

	storeRoot := canonicalPath(s.Root)
	scanRoots := make([]string, 0, len(roots))
	seenRoots := make(map[string]struct{}, len(roots))
	for _, root := range roots {
		cleaned := canonicalPath(root)
		if cleaned == "" {
			continue
		}
		if _, ok := seenRoots[cleaned]; ok {
			continue
		}
		if storeRoot != "" && cleaned == storeRoot {
			continue
		}
		info, err := os.Stat(cleaned)
		if err != nil || !info.IsDir() {
			continue
		}
		seenRoots[cleaned] = struct{}{}
		scanRoots = append(scanRoots, cleaned)
	}
	result.ScannedRoots = scanRoots
	if len(scanRoots) == 0 {
		return result, nil
	}

	entries := make([]ManifestEntry, 0, len(manifest.Models))
	plans := make([]InstallPlan, 0, len(manifest.Models))
	bySize := make(map[int64][]scanFileRequirement)
	byBaseNameNoSize := make(map[string][]scanFileRequirement)
	byHashNoSize := make([]scanFileRequirement, 0)

	for _, entry := range manifest.Models {
		if !entry.SupportedOnCurrentPlatform() {
			continue
		}
		if s.Verify(entry).Installed {
			continue
		}
		plan, err := s.Plan(entry)
		if err != nil || len(plan.Files) == 0 {
			continue
		}
		entryIdx := len(entries)
		entries = append(entries, entry)
		plans = append(plans, plan)
		for fileIdx, pf := range plan.Files {
			req := scanFileRequirement{
				entryIdx: entryIdx,
				plan:     plan,
				fileIdx:  fileIdx,
				file:     pf,
			}
			if pf.SizeBytes > 0 {
				bySize[pf.SizeBytes] = append(bySize[pf.SizeBytes], req)
			} else {
				base := strings.ToLower(filepath.Base(pf.Path))
				if base != "" {
					byBaseNameNoSize[base] = append(byBaseNameNoSize[base], req)
				}
				byHashNoSize = append(byHashNoSize, req)
			}
		}
	}

	if len(entries) == 0 {
		return result, nil
	}

	// matched[entryIdx][fileIdx] = source path
	matched := make([]map[int]string, len(entries))
	for i := range matched {
		matched[i] = make(map[int]string)
	}
	hashCache := make(map[string]string)

	getHash := func(path string) (string, bool) {
		key := canonicalPath(path)
		if key == "" {
			key = path
		}
		if h, ok := hashCache[key]; ok {
			return h, h != ""
		}
		h, err := sha256File(path)
		if err != nil {
			hashCache[key] = ""
			return "", false
		}
		hashCache[key] = strings.ToLower(h)
		return hashCache[key], true
	}

	for _, root := range scanRoots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if storeRoot != "" && isSubpath(storeRoot, canonicalPath(path)) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == stagingDirName || name == lockDirName {
					return filepath.SkipDir
				}
				return nil
			}
			info, statErr := os.Stat(path)
			if statErr != nil || !info.Mode().IsRegular() {
				return nil
			}

			size := info.Size()
			candidates := append([]scanFileRequirement{}, bySize[size]...)
			if len(byBaseNameNoSize) > 0 {
				if named := byBaseNameNoSize[strings.ToLower(d.Name())]; len(named) > 0 {
					candidates = append(candidates, named...)
				} else if len(byHashNoSize) > 0 && size > 0 {
					// Keep zero-size fallback bounded to base-name hits so unrelated files are never hashed.
					_ = byHashNoSize
				}
			}
			if len(candidates) == 0 {
				return nil
			}

			actualHash, ok := getHash(path)
			if !ok {
				return nil
			}
			for _, req := range candidates {
				if _, already := matched[req.entryIdx][req.fileIdx]; already {
					continue
				}
				if strings.EqualFold(actualHash, req.file.SHA256) {
					matched[req.entryIdx][req.fileIdx] = path
				}
			}
			return nil
		})
		if err != nil {
			return result, err
		}
	}

	for entryIdx, entry := range entries {
		plan := plans[entryIdx]
		if len(matched[entryIdx]) != len(plan.Files) {
			continue
		}

		primarySrc := matched[entryIdx][0]
		targetPath := plan.TargetDir
		if entry.ManifestType() == "file" && len(plan.Files) == 1 {
			targetPath = filepath.Join(plan.TargetDir, filepath.FromSlash(plan.Files[0].Path))
		}
		primaryHash := strings.ToLower(plan.Files[0].SHA256)
		totalSize := plan.TotalSizeBytes
		if totalSize <= 0 {
			for i := range plan.Files {
				if info, err := os.Stat(matched[entryIdx][i]); err == nil {
					totalSize += info.Size()
				}
			}
		}

		match := LocalWeightMatch{
			ModelID:    entry.ID,
			ModelName:  entry.Name,
			SourcePath: primarySrc,
			TargetPath: targetPath,
			SizeBytes:  totalSize,
			SHA256:     primaryHash,
			Linked:     false,
			Mode:       "matched",
		}

		if apply {
			mode, err := s.applyLocalWeightMatch(entry, plan, matched[entryIdx])
			if err != nil {
				return result, err
			}
			match.Linked = true
			match.Mode = mode
			result.ReusedCount++
			result.SavedBytes += totalSize
		}

		result.Matches = append(result.Matches, match)
	}

	sort.Slice(result.Matches, func(i, j int) bool {
		return result.Matches[i].ModelID < result.Matches[j].ModelID
	})

	return result, nil
}

func (s Store) applyLocalWeightMatch(entry ManifestEntry, plan InstallPlan, sources map[int]string) (string, error) {
	release, err := s.acquireLock(entry, 15*time.Minute)
	if err != nil {
		return "", err
	}
	defer release()

	if s.Verify(entry).Installed {
		return "already_installed", nil
	}

	staging := plan.StagingDir
	if err := os.RemoveAll(staging); err != nil {
		return "", fmt.Errorf("reset staging dir %s: %w", staging, err)
	}
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return "", fmt.Errorf("create staging dir %s: %w", staging, err)
	}
	defer func() { _ = os.RemoveAll(staging) }()

	linkedAny := false
	copiedAny := false
	for fileIdx, pf := range plan.Files {
		srcPath := sources[fileIdx]
		realSrc := srcPath
		if resolved, err := filepath.EvalSymlinks(srcPath); err == nil && resolved != "" {
			realSrc = resolved
		}
		stageTarget, err := safeJoin(staging, pf.Path)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(stageTarget), 0o700); err != nil {
			return "", fmt.Errorf("create staged dir for %s: %w", pf.Path, err)
		}
		if err := os.Link(realSrc, stageTarget); err == nil {
			linkedAny = true
			continue
		}
		if err := copyFileAtomic(realSrc, stageTarget); err != nil {
			return "", fmt.Errorf("copy local weight %s: %w", realSrc, err)
		}
		copiedAny = true
	}

	final := plan.TargetDir
	if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return "", fmt.Errorf("create model parent dir: %w", err)
	}
	backup := final + ".bak-scan"
	_ = os.RemoveAll(backup)
	hadFinal := false
	if _, err := os.Stat(final); err == nil {
		if err := os.Rename(final, backup); err != nil {
			return "", fmt.Errorf("move existing incomplete model dir: %w", err)
		}
		hadFinal = true
	}
	if err := os.Rename(staging, final); err != nil {
		if hadFinal {
			_ = os.Rename(backup, final)
		}
		return "", fmt.Errorf("publish reused model %s: %w", entry.ID, err)
	}
	if hadFinal {
		_ = os.RemoveAll(backup)
	}

	status := s.Verify(entry)
	if !status.Installed {
		return "", fmt.Errorf("reused weight verification failed for %s: %s", entry.ID, status.Message)
	}
	if linkedAny && !copiedAny {
		return "hardlinked", nil
	}
	return "copied", nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	part := dst + ".part"
	out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return closeErr
	}
	return os.Rename(part, dst)
}

func canonicalPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return filepath.Clean(trimmed)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(abs)
}

func isSubpath(parent, target string) bool {
	if parent == "" || target == "" {
		return false
	}
	if parent == target {
		return true
	}
	rel, err := filepath.Rel(parent, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}
