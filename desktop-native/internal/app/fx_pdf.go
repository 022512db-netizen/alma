package app

import "sync"

// PdfPreview remembers the page each PDF was left on in localStorage under
// `alma:pdf-page:${filePath}` (the workspace-relative path, whatever the
// workspace), so reopening it — or restarting Alma — continues there. The
// native preview kept it in apPdfPages for the run only; these keep the
// same keys in ui-prefs.json too.

var (
	fxPdfPagesMu sync.Mutex
	fxPdfSaved   = map[string]int{} // what was last written, per path
)

const fxPdfPageKey = "alma:pdf-page:"

// fxPdfPage is the page key's PDF at path was left on, 0 when none.
func fxPdfPage(key, path string) int {
	if n := apPdfPages[key]; n > 0 {
		return n
	}
	var n int
	if artPrefGet(fxPdfPageKey+path, &n) && n > 0 {
		return n
	}
	return 0
}

// fxPdfPageSave stores page for path when it changed.
func fxPdfPageSave(key, path string, page int) {
	fxPdfPagesMu.Lock()
	defer fxPdfPagesMu.Unlock()
	if page < 1 {
		return
	}
	if fxPdfSaved[path] == page {
		return
	}
	var n int
	if artPrefGet(fxPdfPageKey+path, &n) && n == page {
		fxPdfSaved[path] = page
		return
	}
	fxPdfSaved[path] = page
	artPrefSet(fxPdfPageKey+path, page)
}
