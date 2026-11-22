package afterturn

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/store"
)

func TestSkillGate(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE app_settings (id TEXT PRIMARY KEY, settings_data TEXT);
		CREATE TABLE chat_threads (id TEXT PRIMARY KEY, is_incognito INTEGER);
		CREATE TABLE chat_messages (id TEXT PRIMARY KEY, thread_id TEXT, message TEXT, metadata TEXT)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	settings := func(s string) {
		exec(`DELETE FROM app_settings`)
		if s != "" {
			exec(`INSERT INTO app_settings VALUES ('default', ?)`, s)
		}
	}
	msg := func(id, thread, message string, meta any) {
		exec(`INSERT INTO chat_messages VALUES (?, ?, ?, ?)`, id, thread, message, meta)
	}
	tool := `{"type":"tool-invocation"}`
	five := `{"role":"assistant","parts":[` + tool + `,` + tool + `,` + tool + `,` + tool + `,` + tool + `,{"type":"text","text":"x"},3]}`

	exec(`INSERT INTO chat_threads VALUES ('t0', 0), ('t5', 0), ('inc', 1), ('dedup', 0), ('odd', 0)`)
	msg("a", "t0", `{"role":"user","parts":[{"type":"text","text":"hi"},{"type":"tool-bash"}]}`, nil)
	msg("b", "t5", five, `{"skillExtractionAnalyzed":false,"skillExtractionToolCallCount":9}`)
	msg("c", "inc", five, nil)
	msg("d", "dedup", five, `{"skillExtractionAnalyzed":true,"skillExtractionToolCallCount":3}`)
	msg("e", "dedup", five, nil)
	msg("f", "odd", `{"role":"user","parts":[null]}`, nil)

	cases := []struct {
		settings, thread string
		pass             bool
		why              string
	}{
		{"", "t0", false, ""},
		{"not json", "t5", true, "analysis"},
		{`{"skillExtraction":{"enabled":0}}`, "t5", false, ""},
		{`{"skillExtraction":{"enabled":null,"minToolCalls":5}}`, "t5", true, "analysis"},
		{`{"skillExtraction":{"minToolCalls":6}}`, "t5", false, ""},
		{`{"skillExtraction":{"minToolCalls":"5"}}`, "t5", true, "settings"},
		{"", "inc", false, ""},
		{"", "missing", false, ""},
		{`{"skillExtraction":{"minToolCalls":0}}`, "missing", true, "analysis"},
		// 10 calls, 3 at the last analysis: 7 new >= 5.
		{"", "dedup", true, "analysis"},
		// 7 new < 8.
		{`{"skillExtraction":{"minToolCalls":8}}`, "dedup", false, ""},
		{"", "odd", true, "messages"},
	}
	for _, c := range cases {
		settings(c.settings)
		pass, why := skillGate(ctx, db, c.thread)
		if pass != c.pass || why != c.why {
			t.Errorf("settings %q thread %s: pass=%v why=%q, want %v %q", c.settings, c.thread, pass, why, c.pass, c.why)
		}
	}
}

func TestJSNum(t *testing.T) {
	for f, want := range map[float64]string{0: "0", 5: "5", -3: "-3", 2.5: "2.5", 1e21: "1e+21"} {
		if got := jsNum(f); got != want {
			t.Errorf("jsNum(%v) = %q, want %q", f, got, want)
		}
	}
}
