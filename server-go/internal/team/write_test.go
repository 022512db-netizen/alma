package team

import (
	"context"
	"errors"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

type writeFake struct {
	ops    []string // the op bodies Node was sent
	answer string   // JSON answer of every op
	fail   bool
}

func setupWrite(t *testing.T) (*router.Registry, *writeFake) {
	f := &writeFake{answer: `{"value":null}`}
	r := router.New("")
	Register(r, nil, func(_ context.Context, body *jsonx.Object) (*jsonx.Object, error) {
		f.ops = append(f.ops, jsonx.MarshalString(body))
		if f.fail {
			return nil, errors.New("down")
		}
		v, err := jsonx.Parse([]byte(f.answer))
		if err != nil {
			t.Fatalf("answer: %v", err)
		}
		o, _ := jsonx.AsObject(v)
		return o, nil
	}, nil)
	return r, f
}

func doWrite(t *testing.T, reg *router.Registry, method, target, body string, status int, want string) {
	t.Helper()
	w, err := routetest.Do(t, reg, method, target, body)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	if w.Code != status || w.Body.String() != want {
		t.Fatalf("%s %s %s: %d %s, want %d %s", method, target, body, w.Code, w.Body, status, want)
	}
}

func lastOp(t *testing.T, f *writeFake, want string) {
	t.Helper()
	if len(f.ops) == 0 || f.ops[len(f.ops)-1] != want {
		t.Fatalf("ops %q, want last %s", f.ops, want)
	}
}

func TestParseInviteLink(t *testing.T) {
	for _, c := range []struct{ in, host, code, lan string }{
		{"https://relay.alma.now/h/abc#CODE_1", "https://relay.alma.now/h/abc", "CODE_1", `[]`},
		{"join: http://10.0.0.2:4000#xyz, 192.168.1.5:4000 ,host.local:80 tail", "http://10.0.0.2:4000", "xyz", `["http://192.168.1.5:4000","http://host.local:80"]`},
		// Full-width punctuation from an IME is read as ASCII.
		{"https：／／r．alma．now／h＃k1，10．0．0．1：9", "https://r.alma.now/h", "k1", `["http://10.0.0.1:9"]`},
		// JS \s includes NBSP and U+3000.
		{"http://a#b ,　c:1", "http://a", "b", `["http://c:1"]`},
	} {
		p := parseInviteLink(c.in)
		if p == nil || p.hostURL != c.host || p.code != c.code || jsonx.MarshalString(p.lan) != c.lan {
			t.Fatalf("%q: %+v", c.in, p)
		}
	}
	for _, in := range []string{"", "no link", "ftp://x#y", "http://x#"} {
		if p := parseInviteLink(in); p != nil {
			t.Fatalf("%q: %+v", in, p)
		}
	}
}

func TestBuildInviteLink(t *testing.T) {
	if v := buildInviteLink(nil, "c"); v != nil {
		t.Fatal(v)
	}
	if v := buildInviteLink([]string{""}, "c"); v != nil {
		t.Fatal(v)
	}
	got := buildInviteLink([]string{"https://r/h/x", "http://1.1.1.1:5/", "http://2.2.2.2:5//", "https://3.3.3.3:5", "http://4.4.4.4:5"}, "c")
	if got != "https://r/h/x#c,1.1.1.1:5,2.2.2.2:5,3.3.3.3:5" {
		t.Fatal(got)
	}
	if got := buildInviteLink([]string{"http://1.1.1.1:5"}, "c"); got != "http://1.1.1.1:5#c" {
		t.Fatal(got)
	}
}

func TestJSSlice(t *testing.T) {
	if v, ok := jsSlice("abc", 2); !ok || v != "ab" {
		t.Fatal(v)
	}
	if v, ok := jsSlice("a😀b", 3); !ok || v != "a😀" {
		t.Fatal(v)
	}
	if _, ok := jsSlice("a😀b", 2); ok {
		t.Fatal("split pair")
	}
	if v, ok := trimSlice("  x  ", 64); !ok || v != "x" {
		t.Fatal(v)
	}
}

func TestPutMe(t *testing.T) {
	reg, f := setupWrite(t)
	f.answer = `{"value":{"id":"organizer","name":"N","email":"e","avatar":null}}`
	doWrite(t, reg, "PUT", "/api/team/me", `{"name":"  N  ","email":" e ","x":1}`, 200, `{"id":"organizer","name":"N","email":"e","avatar":null}`)
	lastOp(t, f, `{"op":"me","patch":{"name":"N","email":"e"}}`)
	doWrite(t, reg, "PUT", "/api/team/me", `{"name":"   ","email":5}`, 200, `{"id":"organizer","name":"N","email":"e","avatar":null}`)
	lastOp(t, f, `{"op":"me","patch":{}}`)
	// A cut that splits a surrogate pair is Node's.
	long := ""
	for len(long) < 63 {
		long += "a"
	}
	if _, err := routetest.Do(t, reg, "PUT", "/api/team/me", `{"name":"`+long+`😀"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	f.answer = `{"error":{"status":502,"message":"host down"}}`
	doWrite(t, reg, "PUT", "/api/team/me", `{}`, 502, `{"error":"host down"}`)
}

func TestWriteDefers(t *testing.T) {
	reg, f := setupWrite(t)
	for _, body := range []string{`[1]`, `{bad`, `"s"`} {
		if _, err := routetest.Do(t, reg, "POST", "/api/team/host/channels", body); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v", body, err)
		}
	}
	f.fail = true
	if _, err := routetest.Do(t, reg, "POST", "/api/team/leave", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	f.fail = false
	// join with a name Node would .trim() a TypeError out of.
	if _, err := routetest.Do(t, reg, "POST", "/api/team/join", `{"name":5}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
	// A thrown status res.status() refuses: not reproduced.
	f.answer = `{"error":{"status":1.5,"message":"x"}}`
	if _, err := routetest.Do(t, reg, "POST", "/api/team/leave", ""); err == nil || errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func TestDraftsAndPolicy(t *testing.T) {
	reg, f := setupWrite(t)
	doWrite(t, reg, "POST", "/api/team/drafts", `{"threadId":""}`, 400, `{"error":"threadId required"}`)
	doWrite(t, reg, "POST", "/api/team/drafts", `{}`, 400, `{"error":"threadId required"}`)
	if len(f.ops) != 0 {
		t.Fatal(f.ops)
	}
	f.answer = `{"value":{"threadId":"t","text":"hi"}}`
	doWrite(t, reg, "POST", "/api/team/drafts", `{"threadId":"t","text":"hi","replyToSlotId":null,"x":1}`, 200, `{"draft":{"threadId":"t","text":"hi"}}`)
	lastOp(t, f, `{"op":"draft","threadId":"t","text":"hi","replyToSlotId":null}`)
	doWrite(t, reg, "DELETE", "/api/team/drafts", ``, 200, `{"draft":null}`)
	lastOp(t, f, `{"op":"draft-clear"}`)

	for _, c := range []struct{ body, op string }{
		{`{"mode":"bogus"}`, `{"op":"policy","invalid":{"status":400,"message":"mode must be one of silent, on_mention, topics"}}`},
		{`{"mode":null}`, `{"op":"policy","invalid":{"status":400,"message":"mode must be one of silent, on_mention, topics"}}`},
		{`{"topics":"a"}`, `{"op":"policy","invalid":{"status":400,"message":"topics must be an array of strings"}}`},
		{`{"rate":null}`, `{"op":"policy","invalid":{"status":400,"message":"rate must be an object"}}`},
		{`{"rate":0}`, `{"op":"policy","invalid":{"status":400,"message":"rate must be an object"}}`},
		{`{"mode":"topics","topics":["a",1,"b"],"rate":[]}`, `{"op":"policy","patch":{"mode":"topics","topics":["a","b"],"rate":[]}}`},
		{`{}`, `{"op":"policy","patch":{}}`},
	} {
		f.answer = `{"value":{"mode":"silent"}}`
		doWrite(t, reg, "PUT", "/api/team/policy", c.body, 200, `{"policy":{"mode":"silent"}}`)
		lastOp(t, f, c.op)
	}
}

func TestJoin(t *testing.T) {
	reg, f := setupWrite(t)
	f.answer = `{"value":{"state":"connected"}}`
	for _, c := range []struct{ body, op string }{
		{`{"invite":"see http://h:1#abc,10.0.0.1:2","name":"n","email":"e"}`, `{"op":"join","hostUrl":"http://h:1","code":"abc","name":"n","email":"e","lan":["http://10.0.0.1:2"]}`},
		{`{"hostUrl":"http://h#c"}`, `{"op":"join","hostUrl":"http://h","code":"c","lan":[]}`},
		{`{"hostUrl":"http://h","code":" c ","name":null,"email":3}`, `{"op":"join","hostUrl":"http://h","code":"c","name":null,"lan":[]}`},
		{`{"invite":"nope"}`, `{"op":"join","invalid":{"status":400,"message":"Invite link not recognized"}}`},
		{`{"hostUrl":"http://h","code":"  "}`, `{"op":"join","invalid":{"status":400,"message":"hostUrl and code required"}}`},
		{`{}`, `{"op":"join","invalid":{"status":400,"message":"hostUrl and code required"}}`},
	} {
		doWrite(t, reg, "POST", "/api/team/join", c.body, 200, `{"state":"connected"}`)
		lastOp(t, f, c.op)
	}
}

func TestHostRoutes(t *testing.T) {
	reg, f := setupWrite(t)
	f.answer = `{"value":{"hostSettings":{"enabled":true,"port":7,"name":"T"},"hostStatus":{"running":true,"port":8},"lanAddresses":["10.0.0.1"],"relay":{"enabled":false}}}`
	want := `{"enabled":true,"port":8,"name":"T","running":true,"lanAddresses":["10.0.0.1"],"relay":{"enabled":false}}`
	doWrite(t, reg, "POST", "/api/team/host/enable", `{"port":4000.7,"name":" T ","email":"","relay":true}`, 200, want)
	lastOp(t, f, `{"op":"enable","patch":{"enabled":true,"port":4000,"name":"T","email":"","relay":true}}`)
	doWrite(t, reg, "POST", "/api/team/host/enable", `{"port":70000,"name":"","relay":"yes"}`, 200, want)
	lastOp(t, f, `{"op":"enable","patch":{"enabled":true}}`)
	doWrite(t, reg, "PUT", "/api/team/host/relay", `{"enabled":"true"}`, 400, `{"error":"enabled must be a boolean"}`)
	doWrite(t, reg, "PUT", "/api/team/host/relay", `{"enabled":false}`, 200, want)
	lastOp(t, f, `{"op":"relay","enabled":false}`)
	doWrite(t, reg, "POST", "/api/team/host/disable", ``, 200, `{"enabled":true,"port":8,"name":"T","running":true}`)
	doWrite(t, reg, "POST", "/api/team/host/enable", `{"name":"T","teamName":"  Crew  "}`, 200, want)
	lastOp(t, f, `{"op":"enable","patch":{"enabled":true,"name":"T","teamName":"Crew"}}`)
	doWrite(t, reg, "PUT", "/api/team/host/team-name", `{"teamName":7}`, 400, `{"error":"teamName must be a string"}`)
	doWrite(t, reg, "PUT", "/api/team/host/team-name", `{"teamName":" Night Shift "}`, 200, `{"enabled":true,"port":8,"name":"T","running":true}`)
	lastOp(t, f, `{"op":"team-name","teamName":"Night Shift"}`)
	doWrite(t, reg, "PUT", "/api/team/host/team-name", `{"teamName":""}`, 200, `{"enabled":true,"port":8,"name":"T","running":true}`)
	lastOp(t, f, `{"op":"team-name","teamName":""}`)

	f.answer = `{"error":{"status":409,"message":"Enable hosting first"}}`
	doWrite(t, reg, "POST", "/api/team/host/invites", `{}`, 409, `{"error":"Enable hosting first"}`)
	f.answer = `{"value":{"invite":{"code":"K","name":"x"},"port":4000,"relay":{"enabled":true,"signedIn":true,"state":"error","lastError":"boom"},"lanAddresses":["10.0.0.1","10.0.0.2"]}}`
	doWrite(t, reg, "POST", "/api/team/host/invites", `{"name":" x "}`, 200,
		`{"code":"K","name":"x","hostUrls":["http://10.0.0.1:4000","http://10.0.0.2:4000"],"link":"http://10.0.0.1:4000#K,10.0.0.2:4000","viaRelay":false,"reason":"error","relayError":"boom"}`)
	lastOp(t, f, `{"op":"invite","name":"x"}`)
	f.answer = `{"value":{"invite":{"code":"K"},"port":4000,"relay":{"enabled":true,"signedIn":true,"url":"https://r/h"},"lanAddresses":[]}}`
	doWrite(t, reg, "POST", "/api/team/host/invites", ``, 200, `{"code":"K","hostUrls":["https://r/h"],"link":"https://r/h#K","viaRelay":true,"reason":null}`)
	f.answer = `{"value":{"invite":{"code":"K"},"port":4000,"relay":{"enabled":false},"lanAddresses":[]}}`
	doWrite(t, reg, "POST", "/api/team/host/invites", ``, 200, `{"code":"K","hostUrls":[],"link":null,"viaRelay":false,"reason":"relay_off"}`)

	f.answer = `{"error":{"status":404,"message":"No such member"}}`
	doWrite(t, reg, "POST", "/api/team/host/members/m%201/revoke", ``, 404, `{"error":"No such member"}`)
	lastOp(t, f, `{"op":"revoke","id":"m 1"}`)

	f.answer = `{"error":{"status":404,"message":"No such open invite"}}`
	doWrite(t, reg, "DELETE", "/api/team/host/invites/ab%20c", ``, 404, `{"error":"No such open invite"}`)
	lastOp(t, f, `{"op":"invite-revoke","id":"ab c"}`)
	f.answer = `{"value":true}`
	doWrite(t, reg, "DELETE", "/api/team/host/invites/ab", `{}`, 200, `{"ok":true}`)
	lastOp(t, f, `{"op":"invite-revoke","id":"ab"}`)

	f.answer = `{"value":{"threadId":"t"}}`
	doWrite(t, reg, "POST", "/api/team/host/channels", `{"name":" "}`, 400, `{"error":"name required"}`)
	doWrite(t, reg, "POST", "/api/team/host/channels", `{"name":" c ","workspaceId":1}`, 200, `{"channel":{"threadId":"t"}}`)
	lastOp(t, f, `{"op":"channel","name":" c "}`)
	doWrite(t, reg, "POST", "/api/team/host/channels/share", `{"threadId":5}`, 400, `{"error":"threadId required"}`)
	doWrite(t, reg, "POST", "/api/team/host/channels/share", `{"threadId":" t "}`, 200, `{"channel":{"threadId":"t"}}`)
	lastOp(t, f, `{"op":"share","threadId":"t"}`)
	doWrite(t, reg, "PUT", "/api/team/host/channels/t/archived", `{"archived":1}`, 200, `{"channel":{"threadId":"t"}}`)
	lastOp(t, f, `{"op":"archive","id":"t","invalid":{"status":400,"message":"archived required"}}`)
	doWrite(t, reg, "DELETE", "/api/team/host/channels/t", ``, 200, `{"ok":true}`)
	lastOp(t, f, `{"op":"unshare","id":"t"}`)

	f.answer = `{"value":{"url":"https://example.invalid/auth"}}`
	doWrite(t, reg, "POST", "/api/team/host/relay/sign-in", ``, 200, `{"url":"https://example.invalid/auth"}`)
	f.answer = `{"error":{"status":500,"message":"x"}}`
	if _, err := routetest.Do(t, reg, "POST", "/api/team/host/relay/sign-in", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal(err)
	}
}

func TestSignInGoFlow(t *testing.T) {
	r := router.New("")
	n := 0
	Register(r, nil, func(context.Context, *jsonx.Object) (*jsonx.Object, error) {
		t.Fatal("the Node op ran")
		return nil, nil
	}, func() *jsonx.Object {
		n++
		o := jsonx.NewObject()
		o.Set("url", "u")
		o.Set("state", "s")
		return o
	})
	doWrite(t, r, "POST", "/api/team/host/relay/sign-in", ``, 200, `{"url":"u","state":"s"}`)
	if n != 1 {
		t.Fatalf("began %d times", n)
	}
}
