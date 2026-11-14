//go:build contract

package contract

import (
	"testing"
	"time"
)

func TestSettingsGetPutMerge(t *testing.T) {
	c := newClient(t)
	key := uniq("ct")
	// route: GET /api/settings
	before := c.get("/api/settings").Want(200).Obj()
	_ = before

	// route: PUT /api/settings
	got := ctPatchSettings(t, c, map[string]any{"ctContract": map[string]any{key: map[string]any{"a": 1.0}}})
	if dig(got, "ctContract", key, "a") != 1.0 {
		t.Fatalf("PUT response lacks the patch: %v", got["ctContract"])
	}
	// A second PUT deep-merges: sibling keys survive.
	got = c.put("/api/settings", map[string]any{"ctContract": map[string]any{key: map[string]any{"b": "x"}}}).Want(200).Obj()
	if dig(got, "ctContract", key, "a") != 1.0 || dig(got, "ctContract", key, "b") != "x" {
		t.Fatalf("PUT did not deep-merge: %v", dig(got, "ctContract", key))
	}
	after := c.get("/api/settings").Want(200).Obj()
	if dig(after, "ctContract", key, "a") != 1.0 || dig(after, "ctContract", key, "b") != "x" {
		t.Fatalf("GET after PUT: %v", dig(after, "ctContract", key))
	}
}

func TestSettingsPutInvalid(t *testing.T) {
	c := newClient(t)
	// route: PUT /api/settings
	// A JSON string sent as application/json (express.json is strict). A
	// body with no JSON content type is no body at all, which Express now
	// reads as {}: an empty, successful update.
	r := c.put("/api/settings", "not an object")
	if r.Status != 400 {
		t.Fatalf("PUT a JSON string: status %d, want 400; body %.300s", r.Status, r.Body)
	}
}

func TestSettingsWSBroadcast(t *testing.T) {
	c := newClient(t)
	// route: WS /ws/settings
	a := wsDial(t, "/ws/settings")
	b := wsDial(t, "/ws/settings")
	key := uniq("ct")
	mark := a.mark()
	ctPatchSettings(t, c, map[string]any{"ctContract": map[string]any{key: true}})
	m := a.waitFor(mark, 5*time.Second, "settings_updated", func(m map[string]any) bool {
		return m["type"] == "settings_updated" && dig(m, "data", "ctContract", key) == true
	})
	assertShape(t, "settings_updated", m, obj{"type": "string", "data": "object", "timestamp": "string"})

	// theme_preview from one client reaches the others, not the sender.
	ma, mb := a.mark(), b.mark()
	a.send(map[string]any{"type": "theme_preview", "data": map[string]any{"themeId": key}})
	got := b.waitFor(mb, 5*time.Second, "theme_preview relay", isType("theme_preview"))
	if dig(got, "data", "themeId") != key {
		t.Fatalf("theme_preview relayed as %v", got)
	}
	if _, echoed := a.tryWaitFor(ma, 500*time.Millisecond, isType("theme_preview")); echoed {
		t.Fatalf("theme_preview echoed back to the sender")
	}
}
