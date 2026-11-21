//go:build contract

package contract

import (
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// G8: the /ws/settings and /ws/providers frames, byte for byte, and how
// many of them a client has by the time the HTTP answer arrives. Go
// broadcasts what it writes (settings, providers); what Node still
// broadcasts (the plugin lifecycle on /ws/settings, a plugin provider
// registering on /ws/providers) reaches Go's clients over the bridge
// (/__alma_go/sync-broadcast) instead of an upstream socket. A secrets
// change broadcasts nothing on either channel.

const g8PluginMain = `export async function activate(context) {
  const d = context.providers.register({
    id: 'mock', name: 'G8 Mock', authType: 'api_key', sdkType: 'openai-compatible',
    async isAuthenticated() { return true; },
    async getModels() { return [{ id: 'mock-g8', name: 'Mock G8', capabilities: { streaming: true } }]; },
    async getSDKConfig() { return { apiKey: 'g8-key', baseURL: 'http://127.0.0.1:9/v1' }; },
  });
  return { dispose() { d.dispose(); } };
}
`

var g8NoRebuild = regexp.MustCompile(`,"needsEmbeddingRebuild":(true|false)\}$`)

// g8Quiet returns the raw frames after mark once w has been quiet a while
// (synced first, so every frame sent before now is in).
func g8Quiet(w *ctWS, mark int, d time.Duration) []string {
	w.synced()
	time.Sleep(d)
	w.synced()
	return w.rawSince(mark)
}

func TestCtSettingsWsG8(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	// route: WS /ws/settings
	sa, sb := wsDial(t, "/ws/settings"), wsDial(t, "/ws/settings")
	// route: WS /ws/providers
	pa, pb := wsDial(t, "/ws/providers"), wsDial(t, "/ws/providers")
	rec := &b32Rec{repl: []string{llm.URL, "<LLM>"}}
	all := func(map[string]any) bool { return true }
	// byAnswer counts the frames each client of a pair holds right after
	// an answer: what the server sent before it.
	byAnswer := func(a, b *ctWS, ma, mb int) string {
		a.synced()
		b.synced()
		return strings.Join([]string{itoa(len(a.rawSince(ma))), itoa(len(b.rawSince(mb)))}, "/")
	}

	// ---- a settings write (Go's PUT; Node's in node mode).
	key := uniq("ct-g8")
	rec.repl = append(rec.repl, key, "<KEY>")
	ma, mb, mp := sa.mark(), sb.mark(), pa.mark()
	// route: PUT /api/settings
	res := c.put("/api/settings", map[string]any{"ctG8": key}).Want(200)
	rec.line("settings put: frames by the answer %s", byAnswer(sa, sb, ma, mb))
	fa := g9Frames(t, sa, ma, "settings_updated", isType("settings_updated"), all)
	fb := g9Frames(t, sb, mb, "settings_updated", isType("settings_updated"), all)
	rec.line("settings put: %d frames, both clients alike: %v", len(fa), strings.Join(fa, "\n") == strings.Join(fb, "\n"))
	answer := g8NoRebuild.ReplaceAllString(string(res.Body), "}")
	for _, raw := range fa {
		const pre = `{"type":"settings_updated","data":`
		i := strings.LastIndex(raw, `,"timestamp":"`)
		data := ""
		if strings.HasPrefix(raw, pre) && i > len(pre) {
			data = raw[len(pre):i]
		}
		rec.line("  prefix ok: %v, data is the answer without needsEmbeddingRebuild: %v, has the key: %v, suffix: %s",
			strings.HasPrefix(raw, pre), data == answer, strings.Contains(data, `"ctG8":"`+key+`"`),
			g9FrameTS.ReplaceAllString(raw[max(i, 0):], `"timestamp":"<TS>"}`))
	}
	rec.line("settings put: /ws/providers frames: %d", len(g8Quiet(pa, mp, 200*time.Millisecond)))

	// ---- theme_preview: relayed to the other clients only.
	ma, mb = sa.mark(), sb.mark()
	sa.send(map[string]any{"type": "theme_preview", "data": map[string]any{"themeId": key}, "z": 1})
	for _, raw := range g9Frames(t, sb, mb, "theme_preview", isType("theme_preview"), all) {
		rec.g9frame("theme_preview:", raw)
	}
	rec.line("theme_preview: back to the sender: %d", len(g8Quiet(sa, ma, 200*time.Millisecond)))

	// ---- a provider: create, update, delete.
	pid := uniq("ct-g8-prov")
	rec.repl = append(rec.repl, pid, "<PID>")
	provider := func(label string, typ string, do func() *ctResp) {
		ma, mb := pa.mark(), pb.mark()
		ms := sa.mark()
		r := do()
		rec.line("%s -> %d, frames by the answer %s", label, r.Status, byAnswer(pa, pb, ma, mb))
		fa := g9Frames(t, pa, ma, typ, isType(typ), all)
		fb := g9Frames(t, pb, mb, typ, isType(typ), all)
		rec.line("%s: %d frames, both clients alike: %v", label, len(fa), strings.Join(fa, "\n") == strings.Join(fb, "\n"))
		for _, raw := range fa {
			rec.g9frame("  ", raw)
		}
		rec.line("%s: /ws/settings frames: %d", label, len(g8Quiet(sa, ms, 200*time.Millisecond)))
	}
	// route: POST /api/providers
	provider("provider create", "provider_created", func() *ctResp {
		return c.post("/api/providers", map[string]any{
			"id": pid, "name": "CT G8", "type": "custom", "apiKey": "ct-key", "baseURL": llm.URL + "/v1",
			"enabled": true, "models": []string{"mock-g8"}, "apiFormat": "openai-chat",
		}).Want(201)
	})
	t.Cleanup(func() { c.del("/api/providers/" + esc(pid)) })
	// route: PUT /api/providers/:id
	provider("provider update", "provider_updated", func() *ctResp {
		return c.put("/api/providers/"+esc(pid), map[string]any{"enabled": false, "name": "CT G8 renamed"}).Want(200)
	})
	// route: DELETE /api/providers/:id
	provider("provider delete", "provider_deleted", func() *ctResp {
		return c.del("/api/providers/"+esc(pid)).Want(200, 204)
	})

	// ---- a secret: set, note only, delete — nothing on either channel.
	sname := "CT_G8_" + strings.ToUpper(strings.ReplaceAll(uniq("s"), "-", "_"))
	rec.repl = append(rec.repl, sname, "<SECRET>")
	t.Cleanup(func() { c.del("/api/secrets/" + esc(sname)) })
	for _, step := range []struct {
		label string
		do    func() *ctResp
	}{
		// route: POST /api/secrets
		{"secret set", func() *ctResp {
			return c.post("/api/secrets", map[string]any{"name": sname, "value": "g8-value", "note": "n1"})
		}},
		{"secret note", func() *ctResp {
			return c.post("/api/secrets", map[string]any{"name": sname, "note": "n2", "env": false})
		}},
		// route: DELETE /api/secrets/:name
		{"secret delete", func() *ctResp { return c.del("/api/secrets/" + esc(sname)) }},
	} {
		ms, mp := sa.mark(), pa.mark()
		r := step.do()
		rec.line("%s -> %d, /ws/settings frames: %d, /ws/providers frames: %d", step.label, r.Status,
			len(g8Quiet(sa, ms, 300*time.Millisecond)), len(g8Quiet(pa, mp, 0)))
	}

	// ---- Node's broadcasts: a provider plugin installed and removed.
	plug := ctPluginID("ct-g8")
	global := str(c.get("/api/plugins-path").Want(200).Obj()["globalPath"])
	rec.repl = append(rec.repl, global, "<PLUGINS>", plug, "<PLUGIN>")
	ms, mp := sa.mark(), pa.mark()
	ms2, mp2 := sb.mark(), pb.mark()
	dir := ctPluginFixture(t, plug, map[string]any{"type": "provider", "permissions": []any{"providers:manage"}}, g8PluginMain)
	rec.repl = append(rec.repl, dir, "<SRC>")
	// route: POST /api/plugins
	r := c.post("/api/plugins", map[string]any{"sourcePath": dir}).Want(201)
	t.Cleanup(func() { c.del("/api/plugins/" + esc(plug)) })
	sa.synced()
	rec.line("plugin install -> %d, /ws/settings frames by the answer: %d", r.Status, len(sa.rawSince(ms)))
	sf := g9Frames(t, sa, ms, "plugin_installed", isType("plugin_installed"), all)
	sf2 := g9Frames(t, sb, ms2, "plugin_installed", isType("plugin_installed"), all)
	rec.line("plugin install: both /ws/settings clients alike: %v", strings.Join(sf, "\n") == strings.Join(sf2, "\n"))
	for _, raw := range sf {
		rec.g9frame("  settings:", raw)
	}
	g9Frames(t, pa, mp, "provider_updated", isType("provider_updated"), all)
	pf := g8Quiet(pa, mp, 500*time.Millisecond)
	pfb := g8Quiet(pb, mp2, 0)
	rec.line("plugin install: /ws/providers frames: %d, both clients alike: %v", len(pf), strings.Join(pf, "\n") == strings.Join(pfb, "\n"))
	for _, raw := range pf {
		rec.g9frame("  providers:", raw)
	}

	ms, mp = sa.mark(), pa.mark()
	// route: DELETE /api/plugins/:id
	r = c.del("/api/plugins/" + esc(plug))
	sa.synced()
	rec.line("plugin uninstall -> %d, /ws/settings frames by the answer: %d", r.Status, len(sa.rawSince(ms)))
	for _, raw := range g9Frames(t, sa, ms, "plugin_uninstalled", isType("plugin_uninstalled"), all) {
		rec.g9frame("  settings:", raw)
	}
	g9Frames(t, pa, mp, "provider_updated", isType("provider_updated"), all)
	g9Frames(t, pa, mp, "provider_deleted", isType("provider_deleted"), all)
	// Sorted: Node sends provider_updated {} only once its plugin-set-node
	// post to Go has returned, so the route's provider_deleted may pass it
	// (it does when Node runs the route, as in go-proxy mode).
	pf = g8Quiet(pa, mp, 500*time.Millisecond)
	sort.Strings(pf)
	for _, raw := range pf {
		rec.g9frame("  providers:", raw)
	}

	goldenCompare(t, "settings_ws_g8.golden", rec.lines)
}
