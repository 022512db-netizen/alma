package mobilerelay

import (
	"errors"
	"io"
	"testing"
)

// alma-relay#31: "terminated" alone told nobody what cut the stream.
func TestFailureKeepsTheCause(t *testing.T) {
	if got := failure(terminated, io.ErrUnexpectedEOF); got != "terminated: unexpected EOF" {
		t.Fatalf("failure = %q", got)
	}
	if got := failure(fetchFailed, nil); got != "fetch failed" {
		t.Fatalf("failure(nil) = %q", got)
	}
	long := errors.New(string(make([]byte, 500)))
	if got := failure(fetchFailed, long); len(got) != 300 {
		t.Fatalf("len = %d, want 300", len(got))
	}
	if got := logPath("/api/x?token=secret"); got != "/api/x" {
		t.Fatalf("logPath = %q", got)
	}
}
