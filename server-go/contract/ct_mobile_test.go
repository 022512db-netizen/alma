//go:build contract

package contract

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"
)

// Phone push registration. Nothing is pushed here: pushes need a live relay
// tunnel, which the contract server never has (pushCapable false).

func ctAPNsToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func TestCtMobilePushDevices(t *testing.T) {
	c := newClient(t)

	// route: GET /api/mobile/push-devices
	l := c.get("/api/mobile/push-devices").Want(200).Obj()
	assertShape(t, "list", l, obj{"devices": "array", "pushCapable": false})

	// route: POST /api/mobile/push-devices
	wantErr(t, c.post("/api/mobile/push-devices", map[string]any{"token": ctAPNsToken(), "platform": "windows"}), 400, "Unsupported platform")
	wantErr(t, c.post("/api/mobile/push-devices", map[string]any{}), 400, "Invalid device token")
	wantErr(t, c.post("/api/mobile/push-devices", map[string]any{"token": "abc"}), 400, "Invalid device token")
	wantErr(t, c.post("/api/mobile/push-devices", map[string]any{"token": strings.Repeat("z", 64)}), 400, "Invalid device token")
	// An APNs hex token is not an FCM token and the other way round.
	wantErr(t, c.post("/api/mobile/push-devices", map[string]any{"token": "short_fcm", "platform": "android"}), 400, "Invalid device token")

	tok := ctAPNsToken()
	t.Cleanup(func() { c.del("/api/mobile/push-devices/" + tok) })
	// APNs tokens are lowercase hex; uppercase is not normalised.
	wantErr(t, c.post("/api/mobile/push-devices", map[string]any{"token": strings.ToUpper(tok)}), 400, "Invalid device token")
	r := c.post("/api/mobile/push-devices", map[string]any{"token": tok, "environment": "development", "deviceName": "CT Phone", "appVersion": "1.0"}).Want(200).Obj()
	assertShape(t, "register", r, obj{"ok": true, "environment": "development", "pushCapable": false})
	// Unknown environments are production; registering again is idempotent.
	r = c.post("/api/mobile/push-devices", map[string]any{"token": tok, "environment": "staging"}).Want(200).Obj()
	if r["environment"] != "production" {
		t.Fatalf("environment staging: %v", r)
	}
	devs := c.get("/api/mobile/push-devices").Want(200).Obj()["devices"].([]any)
	n := 0
	for _, d := range devs {
		assertShape(t, "devices[]", d, obj{"token": "string", "platform": "string", "environment": "string", "deviceId": "string|null",
			"deviceName": "string|null", "appVersion": "string|null", "createdAt": "string", "updatedAt": "string"})
		if dig(d, "token") == tok[:8] {
			n++
			// The name and version survive a re-registration without them.
			if dig(d, "platform") != "ios" || dig(d, "environment") != "production" || dig(d, "deviceName") != "CT Phone" || dig(d, "appVersion") != "1.0" {
				t.Fatalf("registered device: %v", d)
			}
		}
	}
	if n != 1 {
		t.Fatalf("token %s listed %d times (token is cut to 8 chars): %v", tok[:8], n, devs)
	}

	// Android FCM token.
	fcm := "ct_" + strings.Repeat("A1-:", 30) + tok[:10]
	t.Cleanup(func() { c.del("/api/mobile/push-devices/" + fcm) })
	c.post("/api/mobile/push-devices", map[string]any{"token": fcm, "platform": "android"}).Want(200)
	listed := false
	for _, d := range c.get("/api/mobile/push-devices").Want(200).Obj()["devices"].([]any) {
		if dig(d, "token") == fcm[:8] {
			listed = true
			if dig(d, "platform") != "android" {
				t.Fatalf("android device listed as %v", dig(d, "platform"))
			}
		}
	}
	if !listed {
		t.Fatalf("android device not listed")
	}

	// route: DELETE /api/mobile/push-devices/:token
	assertShape(t, "unregister", c.del("/api/mobile/push-devices/"+tok).Want(200).Obj(), obj{"ok": true, "removed": true})
	assertShape(t, "unregister again", c.del("/api/mobile/push-devices/"+tok).Want(200).Obj(), obj{"ok": true, "removed": false})
	assertShape(t, "unregister fcm", c.del("/api/mobile/push-devices/"+fcm).Want(200).Obj(), obj{"ok": true, "removed": true})
	assertShape(t, "unregister junk", c.del("/api/mobile/push-devices/junk").Want(200).Obj(), obj{"ok": true, "removed": false})
	for _, d := range c.get("/api/mobile/push-devices").Want(200).Obj()["devices"].([]any) {
		if dig(d, "token") == tok[:8] {
			t.Fatalf("unregistered device still listed")
		}
	}
}

// A phone that starts sending its device id replaces the legacy row it left
// under the same name (keeping the oldest createdAt); the id may come from
// the X-Alma-Device header. Exact bytes of the list entry, and the clamp of
// names and versions.
func TestCtMobilePushSupersede(t *testing.T) {
	c := newClient(t)
	legacy, tok := ctAPNsToken(), ctAPNsToken()
	t.Cleanup(func() { c.del("/api/mobile/push-devices/" + legacy); c.del("/api/mobile/push-devices/" + tok) })
	name := uniq("CT Legacy")
	c.post("/api/mobile/push-devices", map[string]any{"token": legacy, "deviceName": "  " + name + " \t ", "appVersion": strings.Repeat("v ", 30)}).Want(200)
	find := func(prefix string) map[string]any {
		for _, d := range c.get("/api/mobile/push-devices").Want(200).Obj()["devices"].([]any) {
			if dig(d, "token") == prefix {
				return d.(map[string]any)
			}
		}
		return nil
	}
	old := find(legacy[:8])
	if old == nil || old["deviceName"] != name || old["appVersion"] != strings.Repeat("v ", 19)+"v…" || old["deviceId"] != nil {
		t.Fatalf("legacy row: %v", old)
	}

	devID := "ct-" + tok[:20]
	h := newClient(t)
	h.hdr.Set("X-Alma-Device", devID)
	r := h.post("/api/mobile/push-devices", map[string]any{"token": tok, "deviceName": name, "platform": "ios"}).Want(200)
	if string(r.Body) != `{"ok":true,"environment":"production","pushCapable":false}` {
		t.Fatalf("register: %s", r.Body)
	}
	if find(legacy[:8]) != nil {
		t.Fatalf("legacy row not superseded")
	}
	// Exact bytes of the new row: key order, the legacy createdAt, the id
	// from the header.
	body := string(c.get("/api/mobile/push-devices").Want(200).Body)
	n := find(tok[:8])
	want := `{"token":"` + tok[:8] + `","platform":"ios","environment":"production","deviceId":"` + devID + `","deviceName":"` + name + `","appVersion":null,"createdAt":"` + str(old["createdAt"]) + `","updatedAt":"` + str(n["updatedAt"]) + `"}`
	if !strings.Contains(body, want) {
		t.Fatalf("list %s\nwant entry %s", body, want)
	}
	if !strings.HasSuffix(body, `],"pushCapable":false}`) || !strings.HasPrefix(body, `{"devices":[`) {
		t.Fatalf("list %s", body)
	}
}
