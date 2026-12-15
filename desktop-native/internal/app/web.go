//go:build !js

package app

// webBuild: this is the desktop app (web_js.go is the browser's).
const webBuild = false

// webFileUI is webBuild, overridable by tests so desktop `go test` can
// exercise the browser file menus and download paths directly.
var webFileUI = webBuild

// webDownloadURLHook, set by tests, captures browser download triggers.
var webDownloadURLHook func(url, filename string)

// webDownloadURL triggers a browser download of url as filename (web_js.go).
func webDownloadURL(u, filename string) {
	if webDownloadURLHook != nil {
		webDownloadURLHook(u, filename)
	}
}
