package refs

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
)

func TestKinds(t *testing.T) {
	_, g, _ := testService(t)
	code, got, err := call(t, g, "GET", "/api/refs/kinds", "")
	if err != nil || code != 200 {
		t.Fatalf("%d %v", code, err)
	}
	if !strings.HasPrefix(got, `{"kinds":[{"kind":"date","label":"Date","prefixes":["date","日期","时间"],"order":5,"scope":"global","available":true},{"kind":"scratch",`) ||
		strings.Count(got, `"kind":`) != len(Kinds) {
		t.Fatalf("%s", got)
	}
	seen := map[string]bool{}
	last := 0
	for _, k := range kindMetas {
		if seen[k.kind] || k.order <= last {
			t.Errorf("%s out of order or repeated", k.kind)
		}
		seen[k.kind], last = true, k.order
	}
	for _, k := range Kinds {
		if !seen[k] {
			t.Errorf("no metadata for %s", k)
		}
	}
}

func TestDateCalendar(t *testing.T) {
	_, g, _ := testService(t)
	for _, c := range []struct{ q, want string }{
		{"", `{"error":"Valid absolute date range required"}`},
		{"?rangeId=2031-07-02..2031-07-01~UTC", `{"error":"Valid absolute date range required"}`},
		{"?rangeId=2031-01-01..2032-01-03~UTC", `{"error":"Read valid calendar ranges of at most one year at a time"}`},
	} {
		_, got, err := call(t, g, "GET", "/api/refs/date-calendar"+c.q, "")
		if err != nil || got != c.want {
			t.Errorf("%q: %s %v, want %s", c.q, got, err, c.want)
		}
	}
	code, got, err := call(t, g, "GET", "/api/refs/date-calendar?rangeId=2031-07-01..2031-07-08~Asia%2FShanghai", "")
	if runtime.GOOS == "darwin" {
		if !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("darwin: %d %s %v, want a defer", code, got, err)
		}
		return
	}
	if want := `{"status":"unsupported","events":[],"error":"Connect a calendar plugin on this host; native Calendar is macOS-only."}`; err != nil || got != want {
		t.Fatalf("%d %s %v", code, got, err)
	}
}

func TestExtractInline(t *testing.T) {
	long := strings.Repeat("x", 200)
	for text, want := range map[string]string{
		"": "",
		"see @[P](alma://project/p) and @[T](alma://THREAD/t)":   "alma://project/p project P|alma://thread/t thread T",
		"@[a\nb](alma://project/p)":                              "",
		"@[](alma://project/p)":                                  "",
		"@[" + long + "](alma://project/p)":                      "alma://project/p project " + long,
		"@[" + long + "y](alma://project/p)":                     "",
		"@[😀](alma://project/p)":                                 "alma://project/p project 😀",
		"@[" + strings.Repeat("x", 199) + "😀](alma://project/p)": "",
		"@[P](alma://project/p q)":                               "",
		"@[P](alma://project/p )":                                "",
		"@[P](alma://nosuch/p)":                                  "",
		"@[P](alma://)":                                          "",
		"@@[P](alma://project/p)x":                               "alma://project/p project P",
		"@[P](alma://thread/t/message/m)":                        "alma://thread/t/message/m message P",
		"@[P](alma://project/" + strings.Repeat("a", 4400) + ")": "",
	} {
		var parts []string
		for _, r := range extractInline(text) {
			parts = append(parts, r.uri+" "+r.kind+" "+r.label)
		}
		if got := strings.Join(parts, "|"); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

func TestReindexThread(t *testing.T) {
	_, g, db := testService(t)
	for _, q := range []string{
		`CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT NOT NULL, parent_id TEXT, slot_id TEXT, depth INTEGER NOT NULL DEFAULT 0, message TEXT NOT NULL, timestamp TEXT NOT NULL, metadata TEXT DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`INSERT INTO chat_messages (id, thread_id, slot_id, message, timestamp, created_at, updated_at) VALUES
			('m1','t','s1','{"role":"user","parts":[{"type":"text","text":"a @[P](alma://project/p) b @[P2](alma://project/p) @[me](alma://thread/t/message/s1)"},{"type":"reasoning","text":"@[R](alma://project/r)"},{"type":"text","text":"@[Q](alma://prompt/q)"}]}','2026-01-01','x','x'),
			('m2','t',NULL,'{"role":"assistant","parts":[{"type":"text","text":"none"}]}','2026-01-02','x','x'),
			('m3','other',NULL,'{"role":"user","parts":[{"type":"text","text":"@[P](alma://project/p)"}]}','2026-01-03','x','x')`,
		// m2's stale links (by message id and by its slot) go; manual links stay.
		`INSERT INTO reference_links (from_uri,to_uri,to_kind,message_id,source,created_at) VALUES ('alma://thread/t/message/m2','alma://project/old','project','m2','message','x'),('alma://elsewhere/x','alma://project/old2','project','m2','message','x'),('alma://thread/t/message/s1','alma://project/keep','project',NULL,'manual','x'),('alma://thread/t/message/s1','alma://project/stale','project','m1','message','x')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	code, got, err := call(t, g, "POST", "/api/refs/reindex", `{"threadId":["t"]}`)
	if err != nil || got != `{"threadId":"t","links":2}` {
		t.Fatalf("%d %s %v", code, got, err)
	}
	rows, err := db.Query(`SELECT from_uri, to_uri, to_kind, IFNULL(label,''), IFNULL(thread_id,''), IFNULL(message_id,''), IFNULL(slot_id,''), IFNULL(role,''), source FROM reference_links WHERE (from_uri LIKE 'alma://thread/t/%' AND from_uri != 'alma://thread/t/message/m') OR message_id = 'm2' ORDER BY from_uri, to_uri`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var f [9]string
		rows.Scan(&f[0], &f[1], &f[2], &f[3], &f[4], &f[5], &f[6], &f[7], &f[8])
		lines = append(lines, strings.Join(f[:], " "))
	}
	want := []string{
		"alma://thread/t/message/s1 alma://project/keep project      manual",
		"alma://thread/t/message/s1 alma://project/p project P t m1 s1 user message",
		"alma://thread/t/message/s1 alma://prompt/q prompt Q t m1 s1 user message",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("links:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}

	if _, got, err := call(t, g, "POST", "/api/refs/reindex", `{"threadId":"nothing"}`); err != nil || got != `{"threadId":"nothing","links":0}` {
		t.Fatalf("empty thread: %s %v", got, err)
	}
	if _, err := db.Exec(`INSERT INTO chat_messages (id, thread_id, message, timestamp, created_at, updated_at) VALUES ('b1','bad','{"parts":[{"type":"text","text":"@[P](alma://project/p)"}]}','1','x','x'),('b2','num','{"role":"user","parts":[{"type":"text","text":5}]}','1','x','x'),('b3','sur','{"role":"user","parts":[{"type":"text","text":"\ud800"}]}','1','x','x'),('b4','bad2','not json','1','x','x')`); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{}`, `{"threadId":""}`, `{"threadId":5}`, `[]`, `{"threadId":"bad"}`, `{"threadId":"num"}`, `{"threadId":"sur"}`, `{"threadId":"bad2"}`} {
		if _, got, err := call(t, g, "POST", "/api/refs/reindex", body); !errors.Is(err, httpx.ErrDefer) {
			t.Errorf("%s: %s %v, want a defer", body, got, err)
		}
	}
}
