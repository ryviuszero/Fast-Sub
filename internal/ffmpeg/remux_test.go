package ffmpeg

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	fserrors "fast-sub/internal/errors"
)

func TestRemuxArgsMKVSubtitleOnlyAndDubTrack(t *testing.T) {
	args, err := remuxArgs("movie.mp4", "subs.srt", ".movie.dubbed.mkv.tmp", RemuxOptions{
		Format:        "mkv",
		SubtitleLang:  "zho",
		SubtitleTitle: "Chinese",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantTail := []string{"-c:v", "copy", "-c:a", "copy", "-c:s", "srt", "-metadata:s:s:0", "language=zho", "-metadata:s:s:0", "title=Chinese", "-disposition:s:0", "default", "-f", "matroska", ".movie.dubbed.mkv.tmp"}
	if len(args) < len(wantTail) || !reflect.DeepEqual(args[len(args)-len(wantTail):], wantTail) {
		t.Fatalf("mkv tail args = %#v\nwant tail = %#v", args, wantTail)
	}

	dubArgs, err := remuxArgs("movie.mp4", "subs.srt", "out.mp4", RemuxOptions{
		Format:       "mp4",
		DubAudioPath: "dub.wav",
		DubAudioLang: "zho",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantDubTail := []string{"-c:v", "copy", "-c:a:0", "copy", "-c:a:1", "aac", "-c:s", "mov_text", "-disposition:s:0", "default", "-metadata:s:a:1", "language=zho", "-movflags", "+faststart", "-f", "mp4", "out.mp4"}
	if len(dubArgs) < len(wantDubTail) || !reflect.DeepEqual(dubArgs[len(dubArgs)-len(wantDubTail):], wantDubTail) {
		t.Fatalf("mp4 dub tail args = %#v\nwant tail = %#v", dubArgs, wantDubTail)
	}
}

func TestRemuxRejectsInvalidInputsAndFormats(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "clip.mp4")
	sub := filepath.Join(dir, "clip.srt")
	if err := os.WriteFile(video, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:01,000\nhi\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := Runner{}
	if _, appErr := r.Remux(context.Background(), video, "", filepath.Join(dir, "out.mkv"), RemuxOptions{}); appErr == nil || appErr.Code != fserrors.CodeInvalidInput {
		t.Fatalf("expected missing track error, got %#v", appErr)
	}
	if _, appErr := r.Remux(context.Background(), video, sub, filepath.Join(dir, "out.avi"), RemuxOptions{Format: "avi"}); appErr == nil || appErr.Code != fserrors.CodeInvalidInput {
		t.Fatalf("expected invalid format error, got %#v", appErr)
	}
	if _, appErr := r.Remux(context.Background(), filepath.Join(dir, "missing.mp4"), sub, filepath.Join(dir, "out.mkv"), RemuxOptions{Format: "mkv"}); appErr == nil || appErr.Code != fserrors.CodeInvalidInput {
		t.Fatalf("expected missing video error, got %#v", appErr)
	}
}
