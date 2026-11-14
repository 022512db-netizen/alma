package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// An error toast offers Copy error, as T3Code's do: the title and
// description land on the clipboard and the toast goes.
func TestUx5ToastCopyError(t *testing.T) {
	a := New()
	defer a.Close()
	tt := ui.NewTester(a.View, 1280, 820)
	a.pushToast(toastError, "Failed to send", "upstream 502: bad gateway")
	for i := 0; i < 40; i++ { // let it slide in
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if err := tt.Click("Copy error"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "Failed to send\nupstream 502: bad gateway" {
		t.Fatalf("copied %q", got)
	}
	// Success toasts carry no such button.
	a.pushToast(toastSuccess, "Saved", "")
	for i := 0; i < 40; i++ { // the copied one has left
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if tt.HasText("Copy error") {
		t.Fatal("Copy error on a success toast")
	}
}
