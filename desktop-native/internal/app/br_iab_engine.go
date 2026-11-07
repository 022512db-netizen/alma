package app

// What the IAB host can ask of a page beyond brIabPage, when the engine has
// it: the DevTools protocol (WebView2), and the page zoom and user agent
// (every engine). Test fakes implement whichever they model.

import (
	"encoding/json"
	"errors"

	"github.com/egoist/mygo"
)

// brIabDevPage speaks the DevTools protocol.
type brIabDevPage interface {
	HasDevTools() bool
	DevTools(method string, params json.RawMessage) (json.RawMessage, error)
}

// brIabZoomPage scales the page and changes its user agent.
type brIabZoomPage interface {
	Zoom() float64
	SetZoom(f float64)
	SetUserAgent(ua string)
}

func (p brIabView) HasDevTools() bool { return p.v.Page().HasDevTools() }
func (p brIabView) DevTools(method string, params json.RawMessage) (json.RawMessage, error) {
	return p.v.Page().CallDevTools(method, params)
}
func (p brIabView) Zoom() float64          { return p.v.Page().ZoomFactor() }
func (p brIabView) SetZoom(f float64)      { p.v.Page().SetZoomFactor(f) }
func (p brIabView) SetUserAgent(ua string) { p.v.Page().SetUserAgent(ua) }

// brIabHasCDP: the page's engine has the real protocol.
func brIabHasCDP(p brIabPage) bool {
	d, ok := p.(brIabDevPage)
	return ok && d.HasDevTools()
}

// brIabSend is IabManager.sendCommand on an engine with the protocol.
func brIabSend(p brIabPage, method string, params any) (map[string]any, error) {
	d, ok := p.(brIabDevPage)
	if !ok || !d.HasDevTools() {
		return nil, mygo.ErrNoDevTools
	}
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	res, err := d.DevTools(method, raw)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if len(res) > 0 {
		if err := json.Unmarshal(res, &out); err != nil {
			return nil, errors.New("bad DevTools result: " + err.Error())
		}
	}
	return out, nil
}
