package events

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestStoreConcurrentAppendAndUnsubscribeNoPanic(t *testing.T) {
	store, err := NewStore("job_concurrent", filepath.Join(t.TempDir(), "events.jsonl"), 128)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for w := 0; w < 6; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if _, err := store.Append(TypeProgress, map[string]any{"worker": worker, "step": i}); err != nil {
					t.Errorf("append failed: %v", err)
					return
				}
			}
		}(w)
	}
	for s := 0; s < 10; s++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				ch, unsubscribe := store.Subscribe(4)
				select {
				case <-ch:
				default:
				}
				unsubscribe()
			}
		}()
	}
	wg.Wait()

	replayed, lost, err := store.Replay(0)
	if err != nil {
		t.Fatal(err)
	}
	if lost || len(replayed) != 240 {
		t.Fatalf("lost=%v len=%d, want 240", lost, len(replayed))
	}
	for i := 1; i < len(replayed); i++ {
		if replayed[i].ID <= replayed[i-1].ID {
			t.Fatalf("events out of order on disk: %d followed by %d", replayed[i-1].ID, replayed[i].ID)
		}
	}
}

func TestStoreReplayHandlesLargePayloadsOver64KB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	store, err := NewStore("job_large", path, 128)
	if err != nil {
		t.Fatal(err)
	}
	largeText := strings.Repeat("x", 120*1024)
	ev, err := store.Append(TypeLog, map[string]any{"message": largeText})
	if err != nil {
		t.Fatal(err)
	}

	replayed, lost, err := store.Replay(0)
	if err != nil {
		t.Fatal(err)
	}
	if lost || len(replayed) != 1 || replayed[0].ID != ev.ID {
		t.Fatalf("lost=%v len=%d", lost, len(replayed))
	}
}
