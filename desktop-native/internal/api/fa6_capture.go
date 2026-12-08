package api

import (
	"context"
	"net/http"
)

// Fa6CaptureHostPath registers the native app's window capture with the
// server (server-patches/fa6-window-capture-host.patch): POST
// /api/window-capture (`alma capture`) is then answered from url.
const Fa6CaptureHostPath = "/api/window-capture/native-host"

// Fa6RegisterCaptureHost registers the app's loopback capture endpoint. A
// server without the patch answers 404. session is the graphical session
// the app runs in (Linux: DISPLAY, WAYLAND_DISPLAY, XAUTHORITY…), which the
// phone's remote screen uses when the server was started outside it
// (electron/screen-linux-session.ts); older servers ignore it.
func (c *Client) Fa6RegisterCaptureHost(ctx context.Context, url, token string, session map[string]string) error {
	body := map[string]any{"url": url, "token": token}
	if len(session) > 0 {
		body["session"] = session
	}
	return c.do(ctx, http.MethodPost, Fa6CaptureHostPath, body, nil)
}

// Fa6PowerPath takes the native app's power feed
// (server-patches/fa6-power-host.patch): the idle time and window focus
// for the phone push's at-the-desk check, and the lock / unlock / suspend /
// resume events for the activity recorder.
const Fa6PowerPath = "/api/native-power"

// Fa6Power posts one update: any of idleSeconds (float64), focused (bool),
// event (string).
func (c *Client) Fa6Power(ctx context.Context, update map[string]any) error {
	return c.do(ctx, http.MethodPost, Fa6PowerPath, update, nil)
}
