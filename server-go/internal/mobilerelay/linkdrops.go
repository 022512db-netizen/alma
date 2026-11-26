package mobilerelay

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// LinkDropsPath takes the phone's account of its links that went away
// (ios-native Relay/LinkDropJournal.swift, Android LinkDropJournal.kt),
// sent over the next link that comes up. It is written to mobile-relay.log
// next to the Mac's own relay and tunnel lines, so a "the relay keeps
// dropping" report can be read in one place: the relay closed it, the phone
// changed networks, its heartbeat found it dead, ...
const LinkDropsPath = "/api/mobile-relay/link-drops"

// maxLinkDrops bounds one report (the phone keeps 40).
const maxLinkDrops = 60

func (s *Service) linkDrops(w http.ResponseWriter, r *http.Request, b []byte, over bool) error {
	if s.Relay == nil {
		return httpx.ErrDefer
	}
	in, ok := body(r, b, over)
	if !ok {
		httpx.Error(w, r, 400, "Invalid JSON")
		return nil
	}
	lines := LinkDropLines(in)
	for _, l := range lines {
		s.Relay.Log("warn", l)
	}
	out := jsonx.NewObject()
	out.Set("ok", true)
	out.Set("logged", float64(len(lines)))
	httpx.JSON(w, r, 200, out)
	return nil
}

// Log writes one line to the relay log.
func (rt *Runtime) Log(level string, parts ...string) { rt.log.Log(level, parts...) }

// LinkDropLines renders a report as log lines:
//
//	phone link drop (iPad16,3) at 2026-11-26T07:39:20.120Z: heartbeat on relay, up 312.4s, wifi(…) — no pong to two pings
func LinkDropLines(in *jsonx.Object) []string {
	device := clip(str(in.Val("device")), 40)
	drops, _ := in.Val("drops").([]any)
	if len(drops) > maxLinkDrops {
		drops = drops[len(drops)-maxLinkDrops:]
	}
	var lines []string
	for _, d := range drops {
		o, ok := d.(*jsonx.Object)
		if !ok {
			continue
		}
		cause := clip(str(o.Val("cause")), 40)
		if cause == "" {
			continue
		}
		var b strings.Builder
		b.WriteString("phone link drop")
		if device != "" {
			fmt.Fprintf(&b, " (%s)", device)
		}
		if at := clip(str(o.Val("at")), 40); at != "" {
			fmt.Fprintf(&b, " at %s", at)
		}
		fmt.Fprintf(&b, ": %s", cause)
		if route := clip(str(o.Val("route")), 20); route != "" {
			fmt.Fprintf(&b, " on %s", route)
		}
		if lived, ok := o.Val("lived").(float64); ok {
			fmt.Fprintf(&b, ", up %.1fs", lived)
		}
		if net := clip(str(o.Val("network")), 120); net != "" {
			fmt.Fprintf(&b, ", %s", net)
		}
		if detail := clip(str(o.Val("detail")), 300); detail != "" {
			fmt.Fprintf(&b, " — %s", detail)
		}
		lines = append(lines, b.String())
	}
	return lines
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// clip keeps a line from a phone to one line of bounded length.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > n {
		s = string([]rune(s)[:n]) + "…"
	}
	return s
}
