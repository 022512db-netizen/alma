package teamhost

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func newSubmitFake(t *testing.T) (*fakeNode, *Runtime) {
	t.Helper()
	f, rt, db := newViewsFake(t)
	teamThread(t, db, "c1", "general", "channel", "2026-01-01", `{"role":"user","parts":[{"type":"text","text":"hi"}]}`, `{}`, `{"role":"assistant","parts":[]}`)
	teamThread(t, db, "c2", "old", "channel", "2026-01-02", `{"role":"user","parts":[{"type":"text","text":"hi"}]}`, `{}`, `{"role":"assistant","parts":[]}`)
	vexec(t, db, `UPDATE team_channels SET archived_at = '2026-03-01T00:00:00.000Z' WHERE thread_id = 'c2'`)
	inner := rt.cfg.RT
	rt.cfg.RT = func(ctx context.Context, b *jsonx.Object) (*jsonx.Object, error) {
		if b.Val("op") != "submit" {
			return inner(ctx, b)
		}
		f.mu.Lock()
		f.calls = append(f.calls, "submit "+jsonx.MarshalString(b))
		f.mu.Unlock()
		v, _ := jsonx.Parse([]byte(`{"value":{"asked":false,"steered":false,"reason":"not_addressed"}}`))
		o, _ := jsonx.AsObject(v)
		return o, nil
	}
	return f, rt
}

func TestGoSubmit(t *testing.T) {
	f, rt := newSubmitFake(t)
	png := "data:image/png;base64,iVBORw0KGgo="
	big := "data:image/png;base64," + strings.Repeat("A", 8*1024*1024*4/3+4)
	for _, c := range []struct{ path, body, want string }{
		{"/api/team/channels/c1/submit", `{"text":"x","files":[{"url":"http://x/y.png","mediaType":"image/png"}]}`, `400 {"error":"Images must be sent inline"}`},
		{"/api/team/channels/nope/submit", `{"text":"x"}`, `404 {"error":"Not a team channel"}`},
		{"/api/team/channels/c2/submit", `{"text":"x"}`, `409 {"error":"This channel is archived"}`},
		{"/api/team/channels/c1/submit", `{"text":"x","files":{}}`, `400 {"error":"files must be an array"}`},
		{"/api/team/channels/c1/submit", `{"files":[1,2,3,4,5,6,7]}`, `400 {"error":"At most 6 images per post"}`},
		{"/api/team/channels/c1/submit", `{"files":[null]}`, `400 {"error":"Bad file part"}`},
		{"/api/team/channels/c1/submit", `{"files":[{"url":"` + png + `"}]}`, `400 {"error":"Bad file part"}`},
		{"/api/team/channels/c1/submit", `{"files":[{"url":"` + png + `","mediaType":"text/plain"}]}`, `400 {"error":"Only images can be posted to a channel"}`},
		{"/api/team/channels/c1/submit", `{"files":[{"url":"data:image/png,abc","mediaType":"IMAGE/PNG"}]}`, `400 {"error":"Image must be a data: URL"}`},
		{"/api/team/channels/c1/submit", `{"files":[{"url":"` + big + `","mediaType":"image/png"}]}`, `413 {"error":"Image too large"}`},
		{"/api/team/channels/c1/submit", `{"text":"    "}`, `400 {"error":"Empty submission"}`},
		{"/api/team/channels/c1/submit", ``, `400 {"error":"Empty submission"}`},
		{"/api/team/channels/c1/submit", `{"text":"` + strings.Repeat("😀", 10_001) + `"}`, `413 {"error":"Submission too long"}`},
		{"/api/team/channels/c1/submit", `{"text":"x","quote":"q","replyToSlotId":0}`, `400 {"error":"A quote needs a reply target"}`},
		{"/api/team/channels/c1/submit", `{"text":"x","quote":"` + strings.Repeat("q", 2001) + `","replyToSlotId":"s"}`, `413 {"error":"Quote too long"}`},
	} {
		f.calls = nil
		res, body := postSubmit(t, rt, c.path, "Bearer alma_tm_good", c.body)
		if got := strconv.Itoa(res) + " " + body; got != c.want {
			t.Fatalf("%s %.80s: %s, want %s", c.path, c.body, got, c.want)
		}
		for _, call := range f.calls {
			if strings.HasPrefix(call, "submit") {
				t.Fatalf("%.80s: reached Node: %v", c.body, f.calls)
			}
		}
	}
	if res, body := postSubmit(t, rt, "/api/team/channels/c1/submit", "Bearer alma_tm_nope", `{"text":"x"}`); res != 401 || body != `{"error":"Unauthorized"}` {
		t.Fatalf("unauth: %d %s", res, body)
	}

	f.calls = nil
	res, body := postSubmit(t, rt, "/api/team/channels/c%31/submit", "Bearer alma_tm_good", `{"text":" hi @alma ","quote":"","askTeamAlma":true,"files":[{"url":"`+png+`","mediaType":"image/png","filename":"a"}]}`)
	if res != 200 || body != `{"asked":false,"steered":false,"reason":"not_addressed"}` {
		t.Fatalf("submit: %d %s", res, body)
	}
	want := `submit {"op":"submit","threadId":"c1","author":{"memberId":"m1","name":"Ann","avatar":null},"body":{"text":" hi @alma ","quote":"","askTeamAlma":true,"files":[{"url":"` + png + `","mediaType":"image/png","filename":"a"}]}}`
	if len(f.calls) == 0 || f.calls[len(f.calls)-1] != want {
		t.Fatalf("op: %v\nwant %s", f.calls, want)
	}
}

func TestGoSubmitDefer(t *testing.T) {
	f, rt := newSubmitFake(t)
	for _, body := range []string{
		`{"text":5}`,        // a TypeError in Node
		`{"text":"\ud800"}`, // a lone surrogate
		`[1]`,               // not an object
		`{"text":"x"`,       // invalid JSON
		`{"files":[{"url":"data:image/png;base64,AA","mediaType":"İmage/png"}]}`, // JS lowercases İ to i̇
	} {
		f.calls = nil
		if res, out := postSubmit(t, rt, "/api/team/channels/c1/submit", "Bearer alma_tm_good", body); res != 418 {
			t.Fatalf("%s: not deferred: %d %s %v", body, res, out, f.calls)
		}
	}
	if res, _ := postSubmit(t, rt, "/api/team/channels/%E0/submit", "Bearer alma_tm_good", `{"text":"x"}`); res != 418 {
		t.Fatalf("bad escape: %d", res)
	}
	t.Setenv(SubmitEnv, "1")
	if res, _ := postSubmit(t, rt, "/api/team/channels/c1/submit", "Bearer alma_tm_good", `{"text":"x"}`); res != 418 {
		t.Fatalf("kill switch: %d", res)
	}
}

func postSubmit(t *testing.T, rt *Runtime, path, auth, body string) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest("POST", "http://"+rt.Addr()+path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", auth)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}
