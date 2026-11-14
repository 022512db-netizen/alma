package team

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type fake struct {
	answers map[string]string // what → JSON answer
	calls   []string
	fail    bool
}

func setup(t *testing.T) (*router.Registry, *fake) {
	f := &fake{answers: map[string]string{}}
	r := router.New("")
	Register(r, func(_ context.Context, what string, args map[string]string) (*jsonx.Object, error) {
		f.calls = append(f.calls, what+" "+jsonx.MarshalString(sortedArgs(args)))
		if f.fail {
			return nil, errors.New("down")
		}
		v, err := jsonx.Parse([]byte(f.answers[what]))
		if err != nil {
			t.Fatalf("answer for %s: %v", what, err)
		}
		o, _ := jsonx.AsObject(v)
		return o, nil
	}, nil, nil)
	return r, f
}

func sortedArgs(args map[string]string) *jsonx.Object {
	o := jsonx.NewObject()
	for _, k := range []string{"id", "name", "q"} {
		if v, ok := args[k]; ok {
			o.Set(k, v)
		}
	}
	return o
}

func wantJSON(t *testing.T, reg *router.Registry, target string, status int, want string) {
	t.Helper()
	w, err := routetest.Do(t, reg, "GET", target, "")
	if err != nil {
		t.Fatalf("%s: %v", target, err)
	}
	if w.Code != status || w.Body.String() != want {
		t.Fatalf("%s: %d %s, want %d %s", target, w.Code, w.Body, status, want)
	}
}

func wantDefer(t *testing.T, reg *router.Registry, target string) {
	t.Helper()
	if _, err := routetest.Do(t, reg, "GET", target, ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("%s: %v, want defer", target, err)
	}
}

const statusBase = `"hostSettings":{"enabled":false,"port":47800,"name":"Org","email":"o@x","avatar":null,"relay":true,"relayCode":"rc"},` +
	`"hostStatus":{"running":%s,"port":%s,"connectedMembers":[],"channels":0,"members":0},` +
	`"lanAddresses":["192.168.1.2"],"relay":{"state":"off"},"client":{"joined":%s},"hostName":"Org Name",`

func TestStatus(t *testing.T) {
	reg, f := setup(t)
	f.answers["status"] = `{"hosting":false,"member":false,` + fmt.Sprintf(statusBase, "false", "null", "false") + `"membership":null}`
	wantJSON(t, reg, "/api/team/status", 200, `{"mode":"none","host":{"enabled":false,"port":47800,"name":"Org","email":"o@x","avatar":null,"relay":{"state":"off"},"relayCode":"rc","running":false,"connectedMembers":[],"channels":0,"members":0,"lanAddresses":["192.168.1.2"]},"client":{"joined":false},"me":null}`)

	f.answers["status"] = `{"hosting":true,"member":false,` + fmt.Sprintf(statusBase, "true", "51000", "false") + `"membership":null}`
	wantJSON(t, reg, "/api/team/status", 200, `{"mode":"host","host":{"enabled":false,"port":51000,"name":"Org","email":"o@x","avatar":null,"relay":{"state":"off"},"relayCode":"rc","running":true,"connectedMembers":[],"channels":0,"members":0,"lanAddresses":["192.168.1.2"]},"client":{"joined":false},"me":{"id":"organizer","name":"Org Name","email":"o@x","avatar":null}}`)

	// A membership without an email: the key is undefined, so absent.
	f.answers["status"] = `{"hosting":false,"member":true,` + fmt.Sprintf(statusBase, "false", "null", "true") + `"membership":{"memberId":"m1","name":"Mem","avatar":null}}`
	wantJSON(t, reg, "/api/team/status", 200, `{"mode":"member","host":{"enabled":false,"port":47800,"name":"Org","email":"o@x","avatar":null,"relay":{"state":"off"},"relayCode":"rc","running":false,"connectedMembers":[],"channels":0,"members":0,"lanAddresses":["192.168.1.2"]},"client":{"joined":true},"me":{"id":"m1","name":"Mem","avatar":null}}`)

	f.answers["status"] = `{"hosting":false,"member":false,"error":{"status":500,"message":"x"}}`
	wantDefer(t, reg, "/api/team/status")
	f.fail = true
	wantDefer(t, reg, "/api/team/status")
}

func TestStatusPort(t *testing.T) {
	for _, c := range []struct{ settings, status, want string }{
		{`{"port":1}`, `{"port":2}`, `{"port":2,"lanAddresses":[],"relay":null}`},
		{`{"port":1}`, `{"port":null}`, `{"port":1,"lanAddresses":[],"relay":null}`},
		{`{"port":null}`, `{"port":null}`, `{"port":null,"lanAddresses":[],"relay":null}`},
		{`{"a":1}`, `{"port":null}`, `{"a":1,"lanAddresses":[],"relay":null}`},
		{`{"a":1}`, `{"b":2}`, `{"a":1,"b":2,"lanAddresses":[],"relay":null}`},
	} {
		v, _ := jsonx.Parse([]byte(`{"hosting":false,"member":false,"hostSettings":` + c.settings + `,"hostStatus":` + c.status + `,"lanAddresses":[],"relay":null,"client":{}}`))
		out, ok := composeStatus(v.(*jsonx.Object))
		if !ok {
			t.Fatalf("%v: not composed", c)
		}
		if got := jsonx.MarshalString(out.Val("host")); got != c.want {
			t.Fatalf("%v: %s", c, got)
		}
	}
}

func TestRelayed(t *testing.T) {
	reg, f := setup(t)
	f.answers["channels"] = `{"hosting":false,"member":false}`
	wantJSON(t, reg, "/api/team/channels", 409, `{"error":"Not a member of any team"}`)
	f.answers["channels"] = `{"hosting":false,"member":true}`
	wantDefer(t, reg, "/api/team/channels")
	f.answers["channels"] = `{"hosting":true,"member":false,"value":[{"id":"c"}]}`
	wantJSON(t, reg, "/api/team/channels", 200, `{"channels":[{"id":"c"}]}`)

	f.answers["messages"] = `{"hosting":true,"member":false,"error":{"status":404,"message":"No such channel"}}`
	wantJSON(t, reg, "/api/team/channels/a%20b/messages", 404, `{"error":"No such channel"}`)

	f.answers["members"] = `{"hosting":true,"member":false,"value":{"members":[]}}`
	wantJSON(t, reg, "/api/team/members", 200, `{"members":[]}`)

	f.answers["search"] = `{"hosting":true,"member":false,"value":[]}`
	wantJSON(t, reg, "/api/team/search?q=hi+there", 200, `{"results":[]}`)
	wantJSON(t, reg, "/api/team/search", 200, `{"results":[]}`)
	n := len(f.calls)
	wantDefer(t, reg, "/api/team/search?q=a&q=b")
	if len(f.calls) != n {
		t.Fatal("repeated q reached the bridge")
	}

	f.answers["policy"] = `{"hosting":true,"member":false,"value":{"mode":"off"}}`
	wantJSON(t, reg, "/api/team/policy", 200, `{"policy":{"mode":"off"}}`)

	want := []string{
		`channels {}`, `channels {}`, `channels {}`, `messages {"id":"a b"}`, `members {}`,
		`search {"q":"hi there"}`, `search {"q":""}`, `policy {}`,
	}
	if jsonx.MarshalString(toAny(f.calls)) != jsonx.MarshalString(toAny(want)) {
		t.Fatalf("calls %v", f.calls)
	}
	f.fail = true
	wantDefer(t, reg, "/api/team/policy")
}

func toAny(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func TestLoopbackReads(t *testing.T) {
	reg, f := setup(t)
	f.answers["drafts"] = `{"hosting":false,"member":false,"value":null}`
	wantJSON(t, reg, "/api/team/drafts", 200, `{"draft":null}`)
	f.answers["drafts"] = `{"hosting":false,"member":false}`
	wantJSON(t, reg, "/api/team/drafts", 200, `{}`)
	f.answers["host-invites"] = `{"hosting":false,"member":false,"value":[{"code":"x"}]}`
	wantJSON(t, reg, "/api/team/host/invites", 200, `{"invites":[{"code":"x"}]}`)
	f.answers["host-members"] = `{"hosting":true,"member":false,"value":[{"id":"a","name":"A"},{"id":"b","online":"old"}],"connected":["b"]}`
	wantJSON(t, reg, "/api/team/host/members", 200, `{"members":[{"id":"a","name":"A","online":false},{"id":"b","online":true}]}`)
}

func TestFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("files defer on Windows")
	}
	reg, f := setup(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "pic.png")
	if err := os.WriteFile(file, []byte("png!"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.answers["file"] = `{"hosting":true,"member":false,"value":` + jsonx.MarshalString(file) + `}`
	w, err := routetest.Do(t, reg, "GET", "/api/team/files/pic.png", "")
	if err != nil || w.Code != 200 || w.Body.String() != "png!" {
		t.Fatalf("file: %v %d %s", err, w.Code, w.Body)
	}
	h := w.Header()
	if h.Get("Content-Type") != "image/png" || h.Get("Cache-Control") != "private, max-age=86400" || h.Get("Content-Length") != "4" || h.Get("ETag") == "" {
		t.Fatalf("headers %v", h)
	}

	f.answers["file"] = `{"hosting":true,"member":false,"value":` + jsonx.MarshalString(filepath.Join(dir, "gone.png")) + `}`
	wantJSON(t, reg, "/api/team/files/gone.png", 404, `{"error":"Not found"}`)
	f.answers["file"] = `{"hosting":true,"member":false,"value":null}`
	wantJSON(t, reg, "/api/team/files/.hidden", 404, `{"error":"Not found"}`)
	f.answers["file"] = `{"hosting":true,"member":false,"value":` + jsonx.MarshalString(filepath.Join(dir, "x.svg")) + `}`
	wantDefer(t, reg, "/api/team/files/x.svg")
	f.answers["file"] = `{"hosting":false,"member":false}`
	wantJSON(t, reg, "/api/team/files/x.png", 409, `{"error":"Not a member of any team"}`)
	f.answers["file"] = `{"hosting":false,"member":true}`
	wantDefer(t, reg, "/api/team/files/x.png")
	if _, err := routetest.Do(t, reg, "GET", "/api/team/files/x.png", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}
