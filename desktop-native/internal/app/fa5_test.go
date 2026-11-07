package app

import (
	"testing"
	"time"
)

func TestFa5PasteStamp(t *testing.T) {
	at := time.Date(2026, 11, 6, 9, 5, 7, 42e6, time.FixedZone("x", 8*3600))
	if got, want := fa5PasteStamp(at), "2026-11-06T01-05-07-042Z"; got != want {
		t.Errorf("fa5PasteStamp = %q, want %q", got, want)
	}
}

func TestFa5UpdaterErr(t *testing.T) {
	fa5Upd.open, fa5Upd.status, fa5Upd.err = false, "", ""
	u := &aboutUpdate{status: "error", detail: "stale"}
	if got := fa5UpdaterErr(false, u); got != "" {
		t.Errorf("closed dialog took an error: %q", got)
	}
	if got := fa5UpdaterErr(true, u); got != "" {
		t.Errorf("an error already there when the dialog opens is no event: %q", got)
	}
	u.status = "checking"
	fa5UpdaterErr(true, u)
	u.status, u.detail = "error", "net::ERR_INTERNET_DISCONNECTED"
	if got := fa5UpdaterErr(true, u); got != u.detail {
		t.Errorf("check error while open = %q, want %q", got, u.detail)
	}
	u.status = "downloading"
	if got := fa5UpdaterErr(true, u); got != "" {
		t.Errorf("downloading kept the error: %q", got)
	}
	u.status, u.detail = "error", ""
	if got := fa5UpdaterErr(true, u); got == "" {
		t.Error("an error with no detail must fall back to updater.downloadFailed")
	}
	fa5Upd.open, fa5Upd.status, fa5Upd.err = false, "", ""
}
