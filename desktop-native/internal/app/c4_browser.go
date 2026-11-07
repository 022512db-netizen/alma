package app

// c4_browser.go: the browser panel's page events origin handles in
// BrowserTabView / PreviewContainer that bpWire did not:
//
//   - did-navigate-in-page (pushState, replaceState, #hash) refreshes the
//     tab's URL and back/forward state (onNavState), so the address bar
//     and the arrows follow single-page apps;
//   - a full navigation closes the guest context menu, drops the
//     selection strip and stops element inspect (onDidNavigate);
//   - downloads are saved to the Downloads folder, numbered when the name
//     is taken, with a toast that reveals the file.

import (
	"path/filepath"

	"github.com/egoist/mygo"

	"github.com/yetone/alma/desktop-native/internal/i18n"
)

// c4WireTab adds the tab's in-page navigation, full-navigation and
// download listeners (bp_state.go bpWire).
func (a *App) c4WireTab(w *bpWs, t *bpTab, refresh func()) {
	if t.view == nil {
		return
	}
	pg := t.view.Page()
	t.offs = append(t.offs,
		z4OnInPageNav(pg, func(string) { refresh() }, refresh), // z4_inpage.go: once, as in Electron
		pg.OnDidNavigate(func(string) {
			a.update(func() { a.c4PageReplaced(t) })
		}),
		// A listener keeps the untrusted page's downloads (mygo cancels
		// them without one); the default path is Downloads/<name>.
		pg.OnWillDownload(a.k1DlWill), // k1_download.go: the Save dialog
		pg.OnDownloadDone(func(d *mygo.Download) {
			path, err := d.Path, d.Err
			a.update(func() { a.k1DlDone(path, err) })
		}),
	)
}

// c4PageReplaced is onDidNavigate: the document the menu, the selection
// and the inspect overlay belonged to is gone.
func (a *App) c4PageReplaced(t *bpTab) {
	z := a.bzS()
	if z.menuTab == t.id {
		z.menu.close()
	}
	if z.selTab == t.id {
		z.sel, z.selKey = nil, ""
	}
	if b := a.bpS(); b.inspecting && b.inspectTab == t.id {
		b.inspectSeq++
		b.inspecting, b.inspectTab = false, ""
	}
}

// c4DownloadDone tells the user where the file went.
func (a *App) c4DownloadDone(path string, err error) {
	if err != nil {
		a.pushToast(toastError, i18n.T("browser.downloadFailed", "Download failed"), err.Error())
		return
	}
	if path == "" {
		return
	}
	a.showSuccess(i18n.T("browser.downloaded", "Downloaded"), filepath.Base(path))
	if len(a.toasts) > 0 {
		a.toasts[0].action = artRevealLabel()
		a.toasts[0].onAction = func() { mygo.Shell.ShowItemInFolder(path) }
	}
}
