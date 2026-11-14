package settings

import (
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
)

func TestRemoteLaunch(t *testing.T) {
	r := newRig(t, false)
	stored := func() string {
		t.Helper()
		var s string
		if err := r.db.QueryRow(`SELECT settings_data FROM app_settings WHERE id='default'`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	post := func(body string) string {
		t.Helper()
		w, err := r.do(t, r.svc.RemoteLaunch, "POST", body)
		if err != nil || w.Code != 200 {
			t.Fatalf("%s: %v %d %s", body, err, w.Code, w.Body)
		}
		return w.Body.String()
	}

	// No row: success, nothing written.
	if got := post(`{"lastWindow":"remote"}`); got != `{"success":true}` {
		t.Fatalf("no row: %s", got)
	}
	var n int
	r.db.QueryRow(`SELECT count(*) FROM app_settings`).Scan(&n)
	if n != 0 {
		t.Fatalf("no row: wrote %d rows", n)
	}

	r.db.Exec(`INSERT INTO app_settings VALUES ('default', '{"theme":"dark","remoteLaunch":{"openOnLaunch":"ask","2":"x","lastHostId":"h0"},"z":1}', 'c', 'u0')`)
	post(`{"clientOnly":true,"openOnLaunch":"local","lastHostId":"h1","lastWindow":"local","extra":1}`)
	if got := stored(); got != `{"theme":"dark","remoteLaunch":{"2":"x","openOnLaunch":"local","lastHostId":"h1","lastWindow":"local","clientOnly":true},"z":1}` {
		t.Fatalf("patched: %s", got)
	}
	var updated string
	r.db.QueryRow(`SELECT updated_at FROM app_settings`).Scan(&updated)
	if updated == "u0" || len(updated) != 24 {
		t.Fatalf("updated_at %q", updated)
	}

	// Invalid values are dropped; lastHostId present but empty is null.
	post(`{"lastWindow":"other","openOnLaunch":"never","clientOnly":"yes","lastHostId":""}`)
	if got := stored(); got != `{"theme":"dark","remoteLaunch":{"2":"x","openOnLaunch":"local","lastHostId":null,"lastWindow":"local","clientOnly":true},"z":1}` {
		t.Fatalf("invalid values: %s", got)
	}

	// remoteLaunch that is not an object is replaced.
	r.db.Exec(`UPDATE app_settings SET settings_data = '{"remoteLaunch":[1]}'`)
	post(`{"lastHostId":5}`)
	if got := stored(); got != `{"remoteLaunch":{"lastHostId":null}}` {
		t.Fatalf("array remoteLaunch: %s", got)
	}

	// A row that is not an object, and bodies Node parses differently, are Node's.
	r.db.Exec(`UPDATE app_settings SET settings_data = 'null'`)
	for _, body := range []string{`{"lastWindow":"local"}`} {
		if _, err := r.do(t, r.svc.RemoteLaunch, "POST", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("non-object row: want defer, got %v", err)
		}
	}
	r.db.Exec(`UPDATE app_settings SET settings_data = '{}'`)
	for _, body := range []string{``, `[1]`} {
		if _, err := r.do(t, r.svc.RemoteLaunch, "POST", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("body %q: want defer, got %v", body, err)
		}
	}
	if got := stored(); got != `{}` {
		t.Fatalf("deferred requests wrote: %s", got)
	}
	if calls := r.node.take(); len(calls) != 0 {
		t.Fatalf("bridge calls %v; Node's patch has none", calls)
	}
}
