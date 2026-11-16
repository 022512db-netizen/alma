package app

// A branch that fails says so in words, with the server's error beneath
// (after T3Code's "Show feedback when a response fork fails").

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestBranchFailureToast(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	a, _ := liveApp()
	a.client = api.NewClient(srv.URL)
	ch := make(chan func(), 4)
	a.post = func(f func()) { ch <- f }
	a.branchFrom("t1", "m1")
	select {
	case f := <-ch:
		f()
	case <-time.After(5 * time.Second):
		t.Fatal("the branch never came back")
	}
	if a.msgBranching {
		t.Fatal("still branching")
	}
	if len(a.toasts) == 0 {
		t.Fatal("no toast")
	}
	it := a.toasts[0]
	if it.kind != toastError || it.title != "Couldn't create the branch" || !strings.Contains(it.desc, "boom") && !strings.Contains(it.desc, "500") {
		t.Fatalf("toast %v %q %q", it.kind, it.title, it.desc)
	}
}
