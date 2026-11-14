package mobilerelay

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type phoneFake struct {
	phone     bool
	revokeErr error
	removed   bool
	revocable bool
	nodeErr   error
	ids       []string
	notified  int
}

func phonesSetup(t *testing.T, stored string) (*router.Registry, *fake, *phoneFake) {
	t.Helper()
	p := &phoneFake{removed: true}
	reg, f := setupWith(t, stored, func(s *Service) {
		s.Phones = &Phones{
			IsPhone: func(*http.Request) bool { return p.phone },
			Revoke: func(_ context.Context, id string) (bool, bool, error) {
				p.ids = append(p.ids, id)
				return p.removed, p.revocable, p.revokeErr
			},
			Removed: func(context.Context) error { p.notified++; return p.nodeErr },
		}
	})
	return reg, f, p
}

func del(t *testing.T, reg *router.Registry, id string, hdr http.Header) (*httptest.ResponseRecorder, error) {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, "/api/mobile-relay/phones/"+id, strings.NewReader(""))
	for k, v := range hdr {
		req.Header[k] = v
	}
	rt := reg.Lookup(req)
	if rt == nil {
		t.Fatal("no route")
	}
	w := httptest.NewRecorder()
	return w, rt.Handler(w, req, nil, false)
}

func TestRemovePhone(t *testing.T) {
	reg, f, p := phonesSetup(t, `{"mobileRelay":{"enabled":false}}`)
	check := func(id string, hdr http.Header, code int, body string) {
		t.Helper()
		w, err := del(t, reg, id, hdr)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if w.Code != code || w.Body.String() != body {
			t.Fatalf("%s: %d %s\nwant %d %s", id, w.Code, w.Body, code, body)
		}
	}
	const forbidden = `{"error":"Only this computer can remove a paired phone"}`
	p.phone = true
	check("a", nil, 403, forbidden)
	p.phone = false
	check("a", http.Header{"X-Alma-Device": {"dev"}}, 403, forbidden)
	check("a", http.Header{"X-Alma-Device": {"", "x"}}, 403, forbidden) // joined ", x"
	if len(p.ids) != 0 || p.notified != 0 {
		t.Fatal("a phone's request reached Revoke")
	}
	status := jsonx.MarshalString(routetest.Obj(t, reg, "GET", "/api/mobile-relay/status", "", 200))
	reads := f.reads
	p.revocable = true
	check("a%20b", http.Header{"X-Alma-Device": {""}}, 200, `{"ok":true,"revocable":true,"status":`+status+`}`)
	if p.ids[0] != "a b" || p.notified != 1 || f.reads != reads+1 || f.syncs != 0 {
		t.Fatalf("%+v reads %d syncs %d", p, f.reads-reads, f.syncs)
	}
	p.removed = false
	check("gone", nil, 404, `{"error":"No such phone"}`)
	if p.notified != 1 {
		t.Fatal("a 404 told Node")
	}
	// Committed, then Node or the status fails: a 500, not a defer.
	p.removed, p.nodeErr = true, errors.New("node down")
	check("a", nil, 500, `{"error":"node down"}`)
	p.nodeErr, f.fail = nil, true
	check("a", nil, 500, `{"error":"down"}`)
}

func TestRemovePhoneDefers(t *testing.T) {
	reg, f, p := phonesSetup(t, `{"mobileRelay":{"enabled":false}}`)
	p.revokeErr = httpx.ErrDefer
	if _, err := del(t, reg, "a", nil); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("revoke: %v", err)
	}
	p.revokeErr = nil
	// A stored row Go cannot read is Node's, before anything is written.
	if _, err := f.db.Exec(`UPDATE app_settings SET settings_data = '{"mobileRelay":5}'`); err != nil {
		t.Fatal(err)
	}
	n := len(p.ids)
	if _, err := del(t, reg, "a", nil); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("bad row: %v", err)
	}
	if len(p.ids) != n {
		t.Fatal("revoked before the checks")
	}
	// Without Phones the route is Node's.
	reg, _ = setup(t, "")
	if reg.Lookup(httptest.NewRequest(http.MethodDelete, "/api/mobile-relay/phones/a", nil)) != nil {
		t.Fatal("registered without Phones")
	}
}
