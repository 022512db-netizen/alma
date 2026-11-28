package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/coder/websocket"
)

// The WebRTC bridge over the host socket (electron/iab-rtc-bridge.ts
// attachNativeHost, origin c37f69b0): Electron's server encodes a phone's
// video in a hidden Chromium page; the headless server has none, so the
// native app is the bridge. The page's messages travel wrapped:
//
//	host -> server : {type:'rtc_bridge', m:{t:'ready', codecs, motion, virtualDisplay}}  (after hello)
//	                 {type:'rtc_bridge', m:{t:'source'|'offer'|'ice'|'state'|'input'|'log'|'stats'|'vdisplay', id, ...}}
//	server -> host : {type:'rtc_bridge', m:{t:'create'|'frame'|'answer'|'ice'|'close'|'vdisplay', id, ...}}
//
// The server sends a session here only once ready came on this socket.

// slRtcHello announces the bridge (when the app is one) on a new socket.
func (h *BrIabHost) slRtcHello(ctx context.Context, c *websocket.Conn) {
	if h.SlRtcCodecs == nil || h.SlOnRtc == nil {
		return
	}
	codecs := h.SlRtcCodecs()
	if len(codecs) == 0 {
		return
	}
	// motion: the sessions open the negotiated pointer-move channel
	// (herdr.Z4MotionChannelID), so the server may tell the phone to use it.
	// virtualDisplay: it makes the display at the phone's shape
	// (app/sl_vdisplay.go), so the server may offer "Fit to phone screen".
	vd := h.SlRtcVirtualDisplay != nil && h.SlRtcVirtualDisplay()
	h.write(ctx, c, map[string]any{"type": "rtc_bridge", "m": map[string]any{"t": "ready", "codecs": codecs, "motion": true, "virtualDisplay": vd}})
}

// slRtcIn hands one server -> bridge message to SlOnRtc, in order.
func (h *BrIabHost) slRtcIn(data []byte) {
	var w struct {
		M json.RawMessage `json:"m"`
	}
	if h.SlOnRtc == nil || json.Unmarshal(data, &w) != nil || len(w.M) == 0 || w.M[0] != '{' {
		return
	}
	h.SlOnRtc(w.M)
}

// slRtcDown tells SlOnRtc the socket is gone (a nil message): the server
// has failed every session it had here.
func (h *BrIabHost) slRtcDown() {
	if h.SlOnRtc != nil {
		h.SlOnRtc(nil)
	}
}

// SlSendRtc sends one bridge -> server message. It blocks until written.
func (h *BrIabHost) SlSendRtc(ctx context.Context, m any) error {
	h.mu.Lock()
	c := h.conn
	h.mu.Unlock()
	if c == nil {
		return errors.New("host not connected")
	}
	b, err := json.Marshal(map[string]any{"type": "rtc_bridge", "m": m})
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.Write(wctx, websocket.MessageText, b)
}
