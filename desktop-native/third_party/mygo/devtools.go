package mygo

import (
	"encoding/json"
	"errors"

	"github.com/egoist/mygo/internal/platform"
)

// ErrNoDevTools is returned by Page.CallDevTools on an engine without the
// Chrome DevTools Protocol (WKWebView, WebKitGTK).
var ErrNoDevTools = errors.New("mygo: this web engine has no DevTools Protocol")

// HasDevTools reports whether Page.CallDevTools works on this page's
// engine.
func (p *Page) HasDevTools() bool {
	if p.w.content != nil {
		return false
	}
	return pageGet(p.w, func(n platform.Window) bool {
		_, ok := nativePage(n).(platform.DevToolsCaller)
		return ok
	})
}

// CallDevTools calls a Chrome DevTools Protocol method on the page, as
// WebView2's CallDevToolsProtocolMethod does, and returns its result
// object. params nil is {}. Engines without the protocol return
// ErrNoDevTools.
func (p *Page) CallDevTools(method string, params json.RawMessage) (json.RawMessage, error) {
	if p.w.content != nil {
		return nil, errNoPage
	}
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	type result struct {
		out string
		err error
	}
	ch := make(chan result, 1)
	sent := false
	p.w.do(func(n platform.Window) {
		dc, ok := nativePage(n).(platform.DevToolsCaller)
		if !ok {
			return
		}
		sent = true
		dc.CallDevTools(method, string(params), func(out string, err error) { deliver(ch, result{out, err}) })
	})
	if p.w.IsDestroyed() {
		return nil, errDestroyed
	}
	if !sent {
		return nil, ErrNoDevTools
	}
	r := await(ch)
	if r.err != nil {
		return nil, r.err
	}
	return json.RawMessage(r.out), nil
}
