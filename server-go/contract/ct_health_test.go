//go:build contract

package contract

import (
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	c := newClient(t)
	// route: GET /api/health
	r := c.get("/api/health").Want(200)
	v := r.Obj()
	assertShape(t, "health", v, obj{"status": "string", "timestamp": "string", "name": "string"})
	if v["status"] != "ok" {
		t.Fatalf("health status = %v, want ok", v["status"])
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("health Content-Type = %q", ct)
	}
}

func TestSystemFonts(t *testing.T) {
	c := newClient(t)
	// route: GET /api/system/fonts
	v := c.get("/api/system/fonts").Want(200).Obj()
	assertShape(t, "fonts", v, obj{"fonts": arr{"string"}})
}

func TestUnknownAPIRoute404(t *testing.T) {
	c := newClient(t)
	// route: USE /api/*
	for _, m := range []string{"GET", "POST", "DELETE"} {
		v := c.do(m, "/api/ct-no-such-route/x", nil).Want(404).Obj()
		assertShape(t, m+" unknown route", v, obj{"error": "Route not found", "path": "/api/ct-no-such-route/x"})
	}
}
