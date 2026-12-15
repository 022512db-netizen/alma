//go:build js

package app

import "syscall/js"

// webBuild: the app runs in a browser tab served by alma-server (main_js.go).
const webBuild = true

var webFileUI = webBuild

var webDownloadURLHook func(url, filename string)

// webDownloadURL triggers a browser download of u as filename via a hidden
// <a href="..." download="..."> click so the browser streams the response
// straight to disk without buffering the file in WebAssembly memory.
func webDownloadURL(u, filename string) {
	if webDownloadURLHook != nil {
		webDownloadURLHook(u, filename)
		return
	}
	if u == "" {
		return
	}
	doc := js.Global().Get("document")
	body := doc.Get("body")
	if body.IsNull() || body.IsUndefined() {
		return
	}
	a := doc.Call("createElement", "a")
	a.Set("href", u)
	if filename != "" {
		a.Set("download", filename)
	}
	a.Set("rel", "noopener")
	a.Get("style").Set("display", "none")
	body.Call("appendChild", a)
	a.Call("click")
	a.Call("remove")
}
