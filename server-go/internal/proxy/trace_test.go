package proxy

import "testing"

func TestTracePath(t *testing.T) {
	for in, want := range map[string]string{
		"/api/threads/thread-1763712345-abc/messages": "/api/threads/:id/messages",
		"/api/threads":                  "/api/threads",
		"/api/v1/models":                "/api/v1/models",
		"/api/gallery/2026-11-22/a.png": "/api/gallery/:id/a.png",
		"/api/plugins/my-plugin/config": "/api/plugins/my-plugin/config",
	} {
		if got := TracePath(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}
