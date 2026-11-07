package app

// k1_download.go: a page download in the browser panel, as origin has it.
//
// Origin registers no will-download listener for the sidebar <webview>
// (only IabManager.download hooks the session for `alma iab download`), so
// Electron's default routine runs: Chromium starts writing the file to a
// temporary path at once and asks where to save it with the system Save
// dialog (default: the suggested name in Downloads); Cancel throws the file
// away. Origin draws no progress UI for it anywhere (no DownloadItem
// 'updated' listener, no setProgressBar) — c4's "no progress" gap had no
// origin counterpart.
//
// mygo decides a download's path synchronously on the engine's callback, so
// the dialog cannot block it: the download goes to a private temp file
// while the dialog is up, and lands where the user chose once both are
// done. c4's toasts stay on top (done with Reveal, or the error): origin
// shows nothing after the dialog, the toast is the native app's only extra.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
)

type k1Dl struct {
	url, tmpDir, tmp string
	done             bool  // the engine finished (or failed)
	err              error // why it failed
	chosen           bool  // the Save dialog closed
	dest             string
	over             bool // settled: moved, canceled or failed
}

var (
	k1DlMu    sync.Mutex
	k1DlItems = map[string]*k1Dl{} // temp path -> download
)

// k1DlAsk shows the Save dialog (Electron's default will-download path);
// tests replace it.
var k1DlAsk = func(a *App, def string) (string, error) {
	win := a.win
	if win == nil {
		return "", errors.New("no window")
	}
	return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, DefaultPath: def})
}

// k1DlWill is the tab's OnWillDownload (c4_browser.go): the file goes to a
// temp path and the Save dialog opens, defaulting to e.Path (mygo's
// Downloads/<name>, numbered when taken). Runs on the engine's callback.
func (a *App) k1DlWill(e *mygo.DownloadEvent) {
	def := e.Path
	if def == "" {
		if home, err := os.UserHomeDir(); err == nil {
			def = filepath.Join(home, "Downloads", e.SuggestedName)
		}
	}
	dir, err := os.MkdirTemp("", "alma-download-")
	if err != nil {
		return // keep mygo's default: straight into Downloads
	}
	name := e.SuggestedName
	if name == "" {
		name = "download"
	}
	it := &k1Dl{url: e.URL, tmpDir: dir, tmp: filepath.Join(dir, name)}
	e.Path = it.tmp
	k1DlMu.Lock()
	k1DlItems[it.tmp] = it
	k1DlMu.Unlock()
	go func() {
		dest, err := k1DlAsk(a, def)
		if err != nil {
			dest = ""
		}
		a.update(func() { a.k1DlChosen(it.tmp, dest) })
	}()
}

// k1DlDone is the tab's OnDownloadDone: one of ours settles, anything
// else (no temp dir could be made) keeps c4's toast.
func (a *App) k1DlDone(path string, err error) {
	k1DlMu.Lock()
	it := k1DlItems[path]
	k1DlMu.Unlock()
	if it == nil {
		a.c4DownloadDone(path, err)
		return
	}
	it.done, it.err = true, err
	a.k1DlSettle(it)
}

// k1DlChosen is the Save dialog's answer: a path, or "" for Cancel.
func (a *App) k1DlChosen(tmp, dest string) {
	k1DlMu.Lock()
	it := k1DlItems[tmp]
	k1DlMu.Unlock()
	if it == nil {
		return
	}
	it.chosen, it.dest = true, dest
	a.k1DlSettle(it)
}

func (a *App) k1DlSettle(it *k1Dl) {
	if it.over {
		return
	}
	switch {
	case it.done && it.err != nil:
		// Failed before or after the dialog: say so once, drop the partial.
		it.over = true
		a.k1DlForget(it)
		if !it.chosen || it.dest != "" {
			a.c4DownloadDone("", it.err)
		}
	case it.chosen && it.dest == "":
		// Canceled: the partial goes once the engine lets go of it.
		if it.done {
			it.over = true
			a.k1DlForget(it)
		}
	case it.chosen && it.done:
		it.over = true
		src, dest := it.tmp, it.dest
		go func() {
			err := k1DlMove(src, dest)
			a.update(func() {
				a.k1DlForget(it)
				if err != nil {
					a.c4DownloadDone("", err)
					return
				}
				a.c4DownloadDone(dest, nil)
			})
		}()
	}
}

// k1DlForget drops the record and the temp directory.
func (a *App) k1DlForget(it *k1Dl) {
	k1DlMu.Lock()
	delete(k1DlItems, it.tmp)
	k1DlMu.Unlock()
	os.RemoveAll(it.tmpDir)
}

// k1DlMove renames src to dest, copying across volumes; the dialog has
// already confirmed replacing a file at dest.
func k1DlMove(src, dest string) error {
	if os.Rename(src, dest) == nil {
		return nil
	}
	// Another volume (EXDEV) or a rename the OS refuses: copy instead.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dest)
		return err
	}
	return out.Close()
}

// k1DlPending is the number of downloads waiting on the dialog or the
// engine (tests).
func k1DlPending() int {
	k1DlMu.Lock()
	defer k1DlMu.Unlock()
	return len(k1DlItems)
}
