package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/store"
	"github.com/yetone/alma/server-go/internal/teamhost"
)

func TestNodeServiceReason(t *testing.T) {
	parse := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	for _, c := range []struct {
		st     string
		native bool
		want   string
	}{
		{`{}`, false, ""},
		{`{"telegram":{"enabled":true}}`, false, ""},
		{`{"telegram":{"enabled":true,"botToken":"t"}}`, false, "telegram"},
		{`{"discord":{"enabled":1,"botToken":"t"}}`, false, "discord"},
		{`{"feishu":{"enabled":true}}`, false, "feishu"},
		{`{"lark":{"enabled":true}}`, false, "lark"},
		{`{"weixin":{"enabled":true}}`, false, "weixin"},
		{`{"mobileRelay":{"enabled":true,"serverUrl":"https://r","connectCode":"c"}}`, false, "mobileRelay"},
		{`{"mobileRelay":{"enabled":1,"serverUrl":"https://r","connectCode":"c"}}`, false, ""},
		{`{"mobileRelay":{"enabled":true,"serverUrl":"","connectCode":"c"}}`, false, ""},
		{`{"raft":{"enabled":true}}`, false, ""},
		{`{"raft":{"enabled":true,"credential":"c"}}`, false, "raft"},
		{`{"raft":{"enabled":false,"credential":"c"}}`, false, ""},
		{`{"team":{"host":{"enabled":true}}}`, false, "team host"},
		{`{"team":{"host":{"enabled":"yes"}}}`, false, ""},
		{`{}`, true, ""}, // opt-in: no choice stored is off (X: @AnderLu29)
		{`{"activityRecorder":{"enabled":false}}`, true, ""},
		{`{"activityRecorder":{"enabled":true}}`, true, "activityRecorder"},
	} {
		if got := nodeServiceReason(parse(c.st), c.native, false, false, false, false, false, false, false); got != c.want {
			t.Errorf("nodeServiceReason(%s, native=%v) = %q, want %q", c.st, c.native, got, c.want)
		}
	}
	// G21a: with the Feishu / Lark bots in Go, only WeChat still needs Node.
	if got := nodeServiceReason(parse(`{"feishu":{"enabled":true},"lark":{"enabled":true}}`), false, true, false, false, false, false, false, false); got != "" {
		t.Errorf("feishu in Go: %q", got)
	}
	if got := nodeServiceReason(parse(`{"lark":{"enabled":true},"weixin":{"enabled":true}}`), false, true, false, false, false, false, false, false); got != "weixin" {
		t.Errorf("weixin with feishu in Go: %q", got)
	}
	if got := nodeServiceReason(parse(`{"discord":{"enabled":true,"botToken":"t"},"telegram":{"enabled":false}}`), false, false, true, false, false, false, false, false); got != "" {
		t.Errorf("discord with the bot in Go = %q, want none", got)
	}
	// G37c: with the relay and its pushes in Go, a paired relay needs no Node.
	if got := nodeServiceReason(parse(`{"mobileRelay":{"enabled":true,"serverUrl":"https://r","connectCode":"c"}}`), false, false, false, true, false, false, false, false); got != "" {
		t.Errorf("relay in Go = %q, want none", got)
	}
	if got := nodeServiceReason(parse(`{"telegram":{"enabled":true,"botToken":"t"}}`), false, false, false, false, true, false, false, false); got != "" {
		t.Errorf("a Go-owned Telegram bot needs no Node: %q", got)
	}
	if got := nodeServiceReason(parse(`{"weixin":{"enabled":true}}`), false, false, false, false, false, true, false, false); got != "" {
		t.Errorf("weixin owned by Go: %q", got)
	}
	if got := nodeServiceReason(nil, false, false, false, false, false, false, false, false); got != "" {
		t.Errorf("nil settings: %q", got)
	}
	// G283: a team Go hosts while Node is idle needs no Node.
	if got := nodeServiceReason(parse(`{"team":{"host":{"enabled":true}}}`), false, false, false, false, false, false, true, false); got != "" {
		t.Errorf("team host in Go: %q", got)
	}
	// G284: an enabled raft.build agent wakes Node only while Node owns it.
	raft := parse(`{"raft":{"enabled":true,"credential":"sk_agent_t"}}`)
	if got := nodeServiceReason(raft, false, false, false, false, false, false, false, false); got != "raft" {
		t.Fatalf("raft in Node: %q", got)
	}
	if got := nodeServiceReason(raft, false, false, false, false, false, false, false, true); got != "" {
		t.Fatalf("raft in Go: %q", got)
	}
}

func TestCronJobsNeed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ALMA_USER_DATA_DIR", dir)
	db, err := store.Open(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := cronJobsNeed(db); got != "" {
		t.Fatalf("no jobs file, no table: %q", got)
	}
	if _, err := db.Exec("CREATE TABLE cron_jobs (id TEXT)"); err != nil {
		t.Fatal(err)
	}
	if got := cronJobsNeed(db); got != "" {
		t.Fatalf("empty legacy table: %q", got)
	}
	_, _ = db.Exec("INSERT INTO cron_jobs VALUES ('a')")
	if got := cronJobsNeed(db); got == "" {
		t.Fatal("a legacy row: Node migrates and schedules it")
	}
	cron := filepath.Join(dir, "cron")
	_ = os.MkdirAll(cron, 0o755)
	_ = os.WriteFile(filepath.Join(cron, "jobs.json"), []byte("[]"), 0o600)
	if got := cronJobsNeed(db); got != "" {
		t.Fatalf("an empty jobs.json wins over the legacy table: %q", got)
	}
	_ = os.WriteFile(filepath.Join(cron, "jobs.json"), []byte(`[{"id":"j"}]`), 0o600)
	if got := cronJobsNeed(db); got != "cron jobs" {
		t.Fatalf("one job: %q", got)
	}
	_ = os.WriteFile(filepath.Join(cron, "jobs.json"), []byte(`{broken`), 0o600)
	if got := cronJobsNeed(db); got != "cron jobs" {
		t.Fatalf("a broken file: Node decides: %q", got)
	}
}

func TestTeamEnsureTablesTwice(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := 0; i < 2; i++ {
		if err := teamhost.EnsureTables(context.Background(), db); err != nil {
			t.Fatalf("pass %d: %v", i, err)
		}
	}
	for _, q := range []string{
		"SELECT kind, archived_at FROM team_channels",
		"SELECT email, avatar FROM team_membership",
		"SELECT avatar FROM team_members",
		"SELECT ts FROM team_audit",
		"SELECT data FROM team_policy",
		"SELECT code_hash FROM team_invites",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
}
