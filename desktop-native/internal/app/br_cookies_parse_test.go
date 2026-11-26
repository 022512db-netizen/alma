package app

import (
	"strings"
	"testing"
	"time"
)

// Discord (tangcuyu): Import with a copied Cookie header on the clipboard
// showed "SyntaxError: invalid character 'c' looking for beginning of
// value" and imported nothing.
func TestBrCkImportCookieHeader(t *testing.T) {
	a := New()
	ch := make(chan func(), 16)
	a.post = func(fn func()) { ch <- fn }
	signIn, tool := &fxCkStore{}, &fxCkStore{}
	ck := a.brCk()
	ck.signIn, ck.tool = signIn, tool
	st := &webSearchState{}

	a.brCkImport(st, "cookie: a1=19a2b; webId=abc; web_session=0400=x==; xsecappid=xhs-pc-web\n")
	select {
	case fn := <-ch:
		fn()
	case <-time.After(5 * time.Second):
		t.Fatal("import never finished")
	}
	if st.status != webSearchSuccess || !strings.Contains(st.message, "4") || strings.Contains(st.message, "SyntaxError") {
		t.Fatalf("status %v %q", st.status, st.message)
	}
	want := "a1,webId,web_session,xsecappid"
	if strings.Join(signIn.set, ",") != want || strings.Join(tool.set, ",") != want {
		t.Fatalf("sign-in %v tool %v", signIn.set, tool.set)
	}
}

func TestBrCkParseImport(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	year := float64(now.AddDate(1, 0, 0).Unix())

	type want struct{ domain, path, name, value string }
	check := func(label, text string, ws ...want) {
		t.Helper()
		got, err := brCkParseImport(text, now)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if len(got) != len(ws) {
			t.Fatalf("%s: %d cookies %+v, want %d", label, len(got), got, len(ws))
		}
		for i, w := range ws {
			g := got[i]
			if g.Domain != w.domain || g.Path != w.path || g.Name != w.name || g.Value != w.value {
				t.Errorf("%s[%d] = %+v, want %+v", label, i, g, w)
			}
		}
	}

	// Cookie-Editor JSON keeps main.ts's rules: entries without a domain are skipped.
	check("json", `[{"name":"a1","value":"x","domain":".xiaohongshu.com","path":"/"},{"name":"bad","value":"z"}]`,
		want{".xiaohongshu.com", "/", "a1", "x"})
	check("json object", `{"cookies":[{"name":"n","value":1,"domain":"www.xiaohongshu.com","path":"/"}]}`,
		want{"www.xiaohongshu.com", "/", "n", "1"})

	// Cookie-Editor's Header String, bare or as a "Cookie:" header.
	for _, h := range []string{"a1=x; web_session=y=z", "Cookie: a1=x;web_session=y=z;", "\ufeffcookie:a1=x; web_session=y=z"} {
		check("header "+h, h, want{".xiaohongshu.com", "/", "a1", "x"}, want{".xiaohongshu.com", "/", "web_session", "y=z"})
	}
	if got, _ := brCkParseImport("a1=x", now); got[0].ExpirationDate != year || got[0].Session {
		t.Errorf("header cookie expiry: %+v", got[0])
	}

	// DevTools "Copy as cURL", both flavours.
	check("curl -H", `curl 'https://edith.xiaohongshu.com/api/x' \
  -H 'accept: application/json' \
  -H 'cookie: a1=x; web_session=y' \
  --compressed`, want{".xiaohongshu.com", "/", "a1", "x"}, want{".xiaohongshu.com", "/", "web_session", "y"})
	check("curl -b", `curl "https://www.xiaohongshu.com/" -b "a1=x; webId=\"w\""`,
		want{".xiaohongshu.com", "/", "a1", "x"}, want{".xiaohongshu.com", "/", "webId", `"w"`})

	// Netscape cookies.txt.
	nets := "# Netscape HTTP Cookie File\n\n" +
		".xiaohongshu.com\tTRUE\t/\tTRUE\t1999999999\ta1\tx\n" +
		"#HttpOnly_www.xiaohongshu.com\tFALSE\t/\tFALSE\t0\tweb_session\ty\r\n" +
		"xiaohongshu.com\tTRUE\t/api\tFALSE\t1999999999\tempty\n"
	got, err := brCkParseImport(nets, now)
	if err != nil || len(got) != 3 {
		t.Fatalf("netscape: %v %+v", err, got)
	}
	if c := got[0]; c.Domain != ".xiaohongshu.com" || !c.Secure || c.ExpirationDate != 1999999999 || c.HostOnly || c.HTTPOnly {
		t.Errorf("netscape a1: %+v", c)
	}
	if c := got[1]; c.Domain != "www.xiaohongshu.com" || !c.HTTPOnly || !c.Session || !c.HostOnly || c.Value != "y" {
		t.Errorf("netscape web_session: %+v", c)
	}
	if c := got[2]; c.Domain != ".xiaohongshu.com" || c.Path != "/api" || c.Name != "empty" || c.Value != "" {
		t.Errorf("netscape empty: %+v", c)
	}
	if mc := brCkFromEditor(got[0]); mc.Expires.Unix() != 1999999999 || mc.SameSite != "" || !mc.Secure {
		t.Errorf("netscape mapping: %+v", mc)
	}

	// Errors: broken JSON keeps JSON.parse's SyntaxError; text with no cookie in it says what is taken.
	if _, err := brCkParseImport(`[{"name":`, now); err == nil || !strings.HasPrefix(err.Error(), "SyntaxError: ") {
		t.Errorf("broken json: %v", err)
	}
	if _, err := brCkParseImport(`{"name":"x"}`, now); err == nil || err.Error() != "Invalid cookie format: expected an array" {
		t.Errorf("json object: %v", err)
	}
	for _, s := range []string{"copied some text", "curl https://x.com/", "hello"} {
		if _, err := brCkParseImport(s, now); err != errBrCkFormat {
			t.Errorf("%q: %v", s, err)
		}
	}
}
