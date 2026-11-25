package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// TestRemoteReadsRevalidate: a remote computer's thread tail and thread
// list are asked again with If-None-Match, and a 304 is the body read
// before (Discord: 羡鱼, a 2.1 MB thread read again on every return).
func TestRemoteReadsRevalidate(t *testing.T) {
	var mu sync.Mutex
	body := `{"id":"t1","title":"One","messages":[{"id":"m1","threadId":"t1","message":{"id":"m1","role":"user","parts":[{"type":"text","text":"hi"}]}}]}`
	var asked []string
	sent := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, r.Header.Get("If-None-Match"))
		tag := fmt.Sprintf(`W/"%x"`, len(body))
		if strings.HasPrefix(r.URL.Path, "/api/threads/") && r.URL.Query().Get("before") != "" {
			tag = ""
		}
		if tag != "" {
			w.Header().Set("ETag", tag)
			if r.Header.Get("If-None-Match") == tag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		sent++
		if r.URL.Path == "/api/threads" {
			fmt.Fprint(w, `[{"id":"t1","title":"One"}]`)
			return
		}
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	ctx := context.Background()

	c := NewClient(srv.URL)
	c.Remote = true
	for i := range 3 {
		th, err := c.ThreadWindow(ctx, "t1", 300, "", 0)
		if err != nil || th.Title != "One" || len(th.Messages) != 1 || th.Messages[0].Message.Parts[0].Text != "hi" {
			t.Fatalf("read %d: %+v %v", i, th, err)
		}
		th.Messages[0].Message.Parts[0].Text = "changed by the caller"
	}
	mu.Lock()
	if sent != 1 || asked[0] != "" || asked[1] == "" || asked[2] != asked[1] {
		t.Fatalf("bodies sent %d, If-None-Match %q", sent, asked)
	}
	mu.Unlock()

	// The body changed: sent again, and the new one is kept.
	mu.Lock()
	body = strings.Replace(body, `"One"`, `"Two!"`, 1)
	mu.Unlock()
	for range 2 {
		if th, err := c.ThreadWindow(ctx, "t1", 300, "", 0); err != nil || th.Title != "Two!" {
			t.Fatalf("%+v %v", th, err)
		}
	}
	mu.Lock()
	if sent != 2 {
		t.Fatalf("bodies sent %d", sent)
	}
	mu.Unlock()

	if _, err := c.Threads(ctx, false); err != nil {
		t.Fatal(err)
	}
	if l, err := c.Threads(ctx, false); err != nil || len(l) != 1 || l[0].ID != "t1" {
		t.Fatalf("%+v %v", l, err)
	}
	mu.Lock()
	if sent != 3 {
		t.Fatalf("the list was sent again: %d", sent)
	}
	mu.Unlock()

	// This computer's own server is not revalidated.
	local := NewClient(srv.URL)
	asked = nil
	for range 2 {
		if _, err := local.ThreadWindow(ctx, "t1", 300, "", 0); err != nil {
			t.Fatal(err)
		}
	}
	if asked[1] != "" {
		t.Fatal("a local read sent If-None-Match")
	}
}

func TestRevalidateBudget(t *testing.T) {
	old := revalidateBudget
	revalidateBudget = 10
	defer func() { revalidateBudget = old }()
	r := &revalidateCache{}
	r.put("a", "ta", []byte("aaaa"))
	r.put("b", "tb", []byte("bbbb"))
	r.get("a") // a is the more recent
	r.put("c", "tc", []byte("cccc"))
	if tag, _ := r.get("b"); tag != "" {
		t.Fatal("kept the least recent past the budget")
	}
	if tag, _ := r.get("a"); tag != "ta" {
		t.Fatal("dropped a recent one")
	}
	r.put("big", "x", make([]byte, 11))
	if tag, _ := r.get("big"); tag != "" || r.bytes > revalidateBudget {
		t.Fatalf("kept a body over the budget (%d bytes)", r.bytes)
	}
	r.put("a", "", []byte("a"))
	if tag, _ := r.get("a"); tag != "" {
		t.Fatal("kept a body with no tag")
	}
}
