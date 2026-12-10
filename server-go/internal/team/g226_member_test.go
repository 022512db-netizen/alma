package team

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// G226: a member's relayed GETs answered from Go's relay.
func TestG226MemberRelay(t *testing.T) {
	var paths []string
	member := func(_ context.Context, path string) (any, int, string, error) {
		paths = append(paths, path)
		switch path {
		case "/api/team/policy":
			return nil, 404, "Not found", nil
		case "/api/team/members":
			return nil, 0, "", errors.New("left to Node")
		}
		v, _ := jsonx.Parse([]byte(`{"from":"host"}`))
		return v, 200, "", nil
	}
	reg := router.New("")
	RegisterMember(reg, func(context.Context, string, map[string]string) (*jsonx.Object, error) {
		o := jsonx.NewObject()
		o.Set("hosting", false)
		o.Set("member", true)
		return o, nil
	}, nil, nil, member)
	wantJSON(t, reg, "/api/team/channels", 200, `{"from":"host"}`)
	wantJSON(t, reg, "/api/team/channels/a%20b%2F%C3%A9!/messages", 200, `{"from":"host"}`)
	wantJSON(t, reg, "/api/team/search?q=%40Ben+(x)", 200, `{"from":"host"}`)
	wantJSON(t, reg, "/api/team/search", 200, `{"from":"host"}`)
	wantJSON(t, reg, "/api/team/policy", 404, `{"error":"Not found"}`)
	wantDefer(t, reg, "/api/team/members")
	wantDefer(t, reg, "/api/team/files/a.png")
	want := []string{
		"/api/team/channels",
		"/api/team/channels/a%20b%2F%C3%A9!/messages",
		"/api/team/search?q=%40Ben%20(x)",
		"/api/team/search?q=",
		"/api/team/policy",
		"/api/team/members",
	}
	if len(paths) != len(want) {
		t.Fatalf("paths %q", paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("path %d %q, want %q", i, paths[i], want[i])
		}
	}

	// Without a relay in Go the member's routes stay Node's.
	reg2, f := setup(t)
	f.answers["channels"] = `{"hosting":false,"member":true}`
	wantDefer(t, reg2, "/api/team/channels")
}

func TestG226EncodeURIComponent(t *testing.T) {
	for in, want := range map[string]string{
		"a-z_.!~*'()": "a-z_.!~*'()",
		"@Ben 周":      "%40Ben%20%E5%91%A8",
		"a/b?c=d&e#f": "a%2Fb%3Fc%3Dd%26e%23f",
		"+%":          "%2B%25",
	} {
		if got := EncodeURIComponent(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
