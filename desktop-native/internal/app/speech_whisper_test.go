package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A helper that never answers (Discord: tangcuyu: a Linux transcription
// that ran for minutes) ends in an error once the request's time is up,
// instead of keeping the mic's spinner forever; the next request starts a
// fresh helper.
func TestWhisperRequestPastItsDeadlineStopsTheHelper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in helper is a shell script")
	}
	dir := t.TempDir()
	node := filepath.Join(dir, "node")
	if err := os.WriteFile(node, []byte("#!/bin/sh\necho 'whisper_init: stderr goes to the log' >&2\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALMA_WHISPER_NODE", node)
	t.Setenv("ALMA_WHISPER_MODULE", dir)
	w := &spNodeWhisper{ctx: context.Background()}
	defer w.Close()
	start := time.Now()
	_, err := w.call(map[string]any{"type": "transcribe"}, 300*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("err = %v, want the timeout error", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %v to give up", d)
	}
	if w.cmd != nil {
		t.Fatal("the helper is still kept after the timeout")
	}
	// A helper that dies by itself is not reported as a timeout.
	if err := os.WriteFile(node, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := w.call(map[string]any{"type": "init"}, time.Minute); err == nil || strings.Contains(err.Error(), "too long") {
		t.Fatalf("err = %v, want the worker-exited error", err)
	}
}

func TestWhisperTimeoutGrowsWithTheRecording(t *testing.T) {
	short := spTranscribeTimeout(spWAV(make([]float32, spWhisperRate), spWhisperRate))
	long := spTranscribeTimeout(spWAV(make([]float32, 60*spWhisperRate), spWhisperRate))
	if short < 2*time.Minute || long < short+5*time.Minute {
		t.Fatalf("timeouts %v (1 s) and %v (60 s)", short, long)
	}
	if n := spThreads(); n < 1 || n > 8 {
		t.Fatalf("spThreads() = %d", n)
	}
}

func TestWhisperLogWriterSendsWholeLines(t *testing.T) {
	var got []string
	l := &spLogWriter{}
	l.out = func(s string) { got = append(got, s) }
	l.Write([]byte("a\nb"))
	l.Write([]byte("c\r\n\nd"))
	if strings.Join(got, "|") != "a|bc" {
		t.Fatalf("lines %q", got)
	}
}
