package turnrefs

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G471: a give-back names a fixed phrase, never the reference itself.
func TestG471FallbackWhy(t *testing.T) {
	db := setup(t)
	s := &Service{DB: func() *sql.DB { return db }}
	post := func(text string) string {
		m := jsonx.NewRecord(2)
		m.Set("role", "user")
		p := jsonx.NewRecord(2)
		p.Set("type", "text")
		p.Set("text", text)
		m.Set("parts", []any{p})
		b := jsonx.NewRecord(2)
		b.Set("threadId", "t9")
		b.Set("messages", []any{m})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, Path, strings.NewReader(jsonx.MarshalString(b))))
		v, _ := jsonx.Parse(w.Body.Bytes())
		o, _ := jsonx.AsObject(v)
		r, _ := o.Val("fallback").(string)
		return r
	}
	got := post("see @[Box](alma://host/secret-host-id)")
	if got != "turnrefs: node: ref kind host" || FallbackWhy(got) != "ref kind host" {
		t.Fatalf("host: %q", got)
	}
	if strings.Contains(got, "secret") {
		t.Fatal("id leaked")
	}
	for in, want := range map[string]string{
		"turnrefs: node":                        "",
		"turnrefs: node: thread card":           "thread card",
		"turnrefs: node: ref kind nope":         "",
		"turnrefs: node: something from a user": "",
		"other: ref kind host":                  "",
	} {
		if got := FallbackWhy(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if w := WhyOf(cardWhy("thread", errNode)); w != "thread card" {
		t.Fatalf("card: %q", w)
	}
	if w := WhyOf(cardWhy("thread", leave("database"))); w != "database" {
		t.Fatalf("kept: %q", w)
	}
}
