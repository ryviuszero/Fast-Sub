package jobs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	fserrors "fast-sub/internal/errors"
	"fast-sub/internal/events"
)

func (m *Manager) recoverJobs() error {
	entries, err := os.ReadDir(m.root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		job, err := readJob(filepath.Join(m.root, id, "job.json"))
		if err != nil {
			continue
		}
		m.jobs[id] = &job
		if job.Status == StatusRunning || job.Status == StatusCanceling {
			appErr := fserrors.New(
				"daemon_restarted",
				"daemon",
				"daemon restarted while job was active.",
				"Recreate the job.",
				nil,
			)
			m.finishLocked(m.jobs[id], StatusInterrupted, "done", nil, appErr)
			m.appendEvent(id, events.TypeInterrupted, map[string]any{"status": StatusInterrupted, "error": appErr})
			_ = m.saveJob(id)
			continue
		}
		if job.Status == StatusCreated || job.Status == StatusQueued {
			req, err := readCreateRequest(filepath.Join(m.root, id, "request.json"))
			if err != nil {
				appErr := fserrors.New(
					"daemon_restarted_missing_request",
					"daemon",
					"daemon restarted but the queued job request could not be recovered.",
					"Recreate the job.",
					nil,
				)
				m.finishLocked(m.jobs[id], StatusInterrupted, "done", nil, appErr)
				m.appendEvent(id, events.TypeInterrupted, map[string]any{"status": StatusInterrupted, "error": appErr})
				_ = m.saveJob(id)
				continue
			}
			m.requests[id] = req
			if job.Status == StatusCreated {
				m.jobs[id].Status = StatusQueued
				m.jobs[id].Stage = "queued"
				_ = m.saveJob(id)
			}
			if job.Status == StatusCreated || job.Status == StatusQueued {
				m.queue = append(m.queue, id)
			}
		}
	}
	return nil
}

func (m *Manager) ensureJobFiles(id string, req CreateRequest) error {
	if err := os.MkdirAll(filepath.Join(m.jobDir(id), "logs"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(m.jobDir(id), "tmp"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(m.jobDir(id), "outputs"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(m.jobDir(id), "worker"), 0o700); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(m.jobDir(id), "request.json"), sanitizeRequest(req)); err != nil {
		return err
	}
	return m.saveJob(id)
}

func (m *Manager) saveJob(id string) error {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()

	m.mu.Lock()
	job := m.jobs[id]
	if job == nil {
		m.mu.Unlock()
		return nil
	}
	snapshot := cloneJobSnapshot(job)
	m.mu.Unlock()
	return writeJSON(filepath.Join(m.jobDir(id), "job.json"), snapshot)
}

func cloneJobSnapshot(job *Job) Job {
	snapshot := *job
	if job.Progress.Percent != nil {
		percentCopy := *job.Progress.Percent
		snapshot.Progress.Percent = &percentCopy
	}
	if job.StartedAt != nil {
		t := *job.StartedAt
		snapshot.StartedAt = &t
	}
	if job.FinishedAt != nil {
		t := *job.FinishedAt
		snapshot.FinishedAt = &t
	}
	if job.Result != nil {
		resCopy := *job.Result
		if job.Result.Warnings != nil {
			resCopy.Warnings = append([]string(nil), job.Result.Warnings...)
		}
		snapshot.Result = &resCopy
	}
	if job.Error != nil {
		errCopy := *job.Error
		snapshot.Error = &errCopy
	}
	return snapshot
}

func (m *Manager) eventStore(id string) (*events.Store, error) {
	m.mu.Lock()
	store := m.eventLogs[id]
	m.mu.Unlock()
	if store != nil {
		return store, nil
	}
	created, err := events.NewStore(id, filepath.Join(m.jobDir(id), "events.jsonl"), 128)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if existing := m.eventLogs[id]; existing != nil {
		m.mu.Unlock()
		return existing, nil
	}
	m.eventLogs[id] = created
	m.mu.Unlock()
	return created, nil
}

func (m *Manager) appendEvent(id, eventType string, data any) {
	if eventType == events.TypeLog {
		m.appendSystemLog(id, data)
	}
	store, err := m.eventStore(id)
	if err != nil {
		return
	}
	_, _ = store.Append(eventType, sanitizeAny(data))
}

func (m *Manager) appendSystemLog(id string, data any) {
	record, ok := data.(map[string]any)
	if !ok {
		return
	}
	logDir := filepath.Join(m.jobDir(id), "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return
	}
	file, err := os.OpenFile(filepath.Join(logDir, "system.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	timestamp, _ := record["time"].(string)
	level, _ := record["level"].(string)
	message, _ := record["message"].(string)
	_, _ = fmt.Fprintf(file, "%s [%s] %s\n", timestamp, level, fserrors.Redact(message))
}

func (m *Manager) jobDir(id string) string {
	return filepath.Join(m.root, id)
}

func readJob(path string) (Job, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Job{}, err
	}
	var job Job
	return job, json.Unmarshal(raw, &job)
}

func readCreateRequest(path string) (CreateRequest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return CreateRequest{}, err
	}
	var req CreateRequest
	return req, json.Unmarshal(raw, &req)
}

func writeJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*.json")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
