//go:build contract

package contract

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// B82: removing a paired phone, now Go's. A phone without a device id stands
// for every id-less row with its token or its name (the older is hidden as
// a duplicate); both are deleted and their tokens refused from then on,
// while a phone with a device id is kept. The tokens are fake (no push is ever sent: the relay is
// not connected). Node, Go, go-proxy and TURNS share one golden.
func TestCtMobileRelayPhonesB82(t *testing.T) {
	c := newClient(t)
	name, name2 := uniq("CT B82 iPad"), uniq("CT B82 iPhone")
	tA, tB, tC := ctAPNsToken(), ctAPNsToken(), ctAPNsToken()
	devID := "ct-" + tC[:20]
	for _, tok := range []string{tA, tB, tC} {
		t.Cleanup(func() { c.del("/api/mobile/push-devices/" + tok) })
	}
	mask := strings.NewReplacer(tA, "<A>", tB, "<B>", tC, "<C>", name, "<name>", name2, "<name2>", devID, "<dev>")
	var lines []string
	step := func(label string, res *ctResp) {
		t.Helper()
		lines = append(lines, label+" -> "+itoa(res.Status)+" "+res.Header.Get("Content-Type")+" "+mask.Replace(string(res.Body)))
	}
	ours := func() []map[string]any {
		var out []map[string]any
		for _, p := range c.get("/api/mobile-relay/status").Want(200).Obj()["phones"].(map[string]any)["devices"].([]any) {
			if n := dig(p, "name"); n == name || n == name2 {
				out = append(out, p.(map[string]any))
			}
		}
		return out
	}
	listed := func(label string) {
		t.Helper()
		var s []string
		for _, p := range ours() {
			s = append(s, fmt.Sprintf("%s revocable=%v", mask.Replace(str(p["name"])), p["revocable"]))
		}
		var toks []string
		for _, d := range c.get("/api/mobile/push-devices").Want(200).Obj()["devices"].([]any) {
			if tok := mask.Replace(str(dig(d, "token"))); strings.HasPrefix(tok, "<") {
				toks = append(toks, tok)
			}
		}
		// Two phones seeded in the same millisecond list in either order.
		sort.Strings(s)
		sort.Strings(toks)
		lines = append(lines, label+": phones "+strings.Join(s, ",")+" tokens "+strings.Join(toks, ","))
	}
	c.post("/api/mobile/push-devices", map[string]any{"token": tA, "deviceName": name}).Want(200)
	c.post("/api/mobile/push-devices", map[string]any{"token": tB, "deviceName": name}).Want(200)
	c.post("/api/mobile/push-devices", map[string]any{"token": tC, "deviceName": name2, "deviceId": devID}).Want(200)
	listed("seeded")
	var idless string
	for _, p := range ours() {
		if p["revocable"] == false {
			idless = str(p["id"])
		}
	}
	if idless == "" {
		t.Fatal("the id-less phone is not listed")
	}
	pc := newClient(t)
	pc.hdr.Set("x-alma-device", devID)
	step("delete from a phone", pc.del("/api/mobile-relay/phones/"+esc(idless)))
	step("delete unknown", c.del("/api/mobile-relay/phones/ct-b82-none"))
	step("delete empty-ish", c.del("/api/mobile-relay/phones/%20"))
	res := c.del("/api/mobile-relay/phones/" + esc(idless))
	o := res.Want(200).Obj()
	lines = append(lines, fmt.Sprintf("delete id-less -> %d ok=%v revocable=%v status.phones=%v", res.Status, o["ok"], o["revocable"], dig(o, "status", "phones") != nil))
	listed("after")
	step("delete again", c.del("/api/mobile-relay/phones/"+esc(idless)))
	step("re-register A", c.post("/api/mobile/push-devices", map[string]any{"token": tA, "deviceName": name}))
	step("re-register B", c.post("/api/mobile/push-devices", map[string]any{"token": tB}))
	goldenCompare(t, "mobile_relay_phones_b82.golden", lines)
}
