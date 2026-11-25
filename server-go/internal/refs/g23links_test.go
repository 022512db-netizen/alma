package refs

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestG23Link(t *testing.T) {
	s, g, db := testService(t)
	idle := false
	s.LinksIdle = func() bool { return idle }
	s.Now = func() time.Time { return time.Date(2026, 11, 25, 1, 2, 3, 4e6, time.UTC) }
	var effects []string
	s.Effect = func(inv *string, typ string, data any) error {
		i := "nil"
		if inv != nil {
			i = `"` + *inv + `"`
		}
		effects = append(effects, i+" "+typ+" "+string(jsonx.Marshal(data)))
		return nil
	}
	const ok = `{"fromUri":"alma://snippet/s2","toUri":"ALMA://project/q","label":"Q"}`
	for _, c := range []struct{ body, want string }{
		{`{"fromUri":"alma://snippet/s2"}`, `{"error":"fromUri and toUri are required"}`},
		{`{"fromUri":"x","toUri":"alma://project/q"}`, `{"error":"Both endpoints must be reference URIs"}`},
	} {
		if _, got, err := call(t, g, "POST", "/api/refs/link", c.body); err != nil || got != c.want {
			t.Errorf("%s: %s (%v), want %s", c.body, got, err, c.want)
		}
	}
	// Node not idle (or the kill switch): Node's.
	if _, _, err := call(t, g, "POST", "/api/refs/link", ok); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("busy Node: %v", err)
	}
	idle = true
	for _, b := range []string{`{"fromUri":1,"toUri":"alma://project/q"}`, `{"fromUri":"alma://snippet/s2","toUri":"alma://project/q","label":3}`} {
		if _, _, err := call(t, g, "POST", "/api/refs/link", b); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: %v, want defer", b, err)
		}
	}
	if _, got, err := call(t, g, "POST", "/api/refs/link", ok); err != nil || got != `{"ok":true}` {
		t.Fatalf("link: %s %v", got, err)
	}
	// from == to writes nothing but still answers and broadcasts.
	if _, got, _ := call(t, g, "POST", "/api/refs/link", `{"fromUri":"alma://project/q","toUri":"alma://project/q"}`); got != `{"ok":true}` {
		t.Fatalf("self link: %s", got)
	}
	var row string
	db.QueryRow(`SELECT group_concat(from_uri||'|'||to_uri||'|'||to_kind||'|'||label||'|'||role||'|'||source||'|'||created_at, ';') FROM reference_links WHERE to_uri='alma://project/q'`).Scan(&row)
	if row != "alma://snippet/s2|alma://project/q|project|Q|manual|manual|2026-11-25T01:02:03.004Z" {
		t.Fatalf("row = %q", row)
	}
	want := []string{
		`"" reference_link_changed {"fromUri":"alma://snippet/s2","toUri":"ALMA://project/q","op":"link"}`,
		`"" reference_link_changed {"fromUri":"alma://project/q","toUri":"alma://project/q","op":"link"}`,
	}
	if strings.Join(effects, "\n") != strings.Join(want, "\n") {
		t.Fatalf("effects:\n%s", strings.Join(effects, "\n"))
	}
	// backlinks needs the message tables; without them Node answers.
	if _, _, err := call(t, g, "GET", "/api/refs/backlinks?uri=alma%3A%2F%2Fproject%2Fq", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("backlinks without tables: %v", err)
	}
	if _, got, _ := call(t, g, "GET", "/api/refs/backlinks", ""); got != `{"error":"uri is required"}` {
		t.Fatalf("backlinks no uri: %s", got)
	}
	if _, got, _ := call(t, g, "GET", "/api/refs/context", ""); got != `{"error":"threadId is required"}` {
		t.Fatalf("context no thread: %s", got)
	}
}

func TestG23ExcerptAround(t *testing.T) {
	long := strings.Repeat("a ", 60)
	for _, c := range []struct{ text, uri, want string }{
		{"see @[P](alma://project/p) now", "alma://project/p", "see @P now"},
		{"no  token\n here", "alma://project/p", "no token here"},
		{long + "@[P](alma://project/p)" + long, "alma://project/p", "…" + strings.TrimSpace(long[len(long)-90:]+"@P"+long[:90]) + "…"},
		{"@[X](alma://thread/x) and @[P](alma://project/p)", "alma://project/p", "@X and @P"},
	} {
		got, ok := excerptAround(c.text, c.uri, 90)
		if !ok || got != c.want {
			t.Errorf("excerptAround(%q) = %q %v, want %q", c.text, got, ok, c.want)
		}
	}
	// A cut through a surrogate pair is Node's (its lone half has no Go string).
	if _, ok := excerptAround(strings.Repeat("😀", 50)+"@[P](alma://project/p)", "alma://project/p", 9); ok {
		t.Fatal("a cut through a pair was answered")
	}
}
