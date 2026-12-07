package server

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/macnotify"
	"github.com/yetone/alma/server-go/internal/nodechild"
	"github.com/yetone/alma/server-go/internal/personal"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
	"github.com/yetone/alma/server-go/internal/store"
)

func TestG38bMacNotifyEnv(t *testing.T) {
	old := personalGOOS
	defer func() { personalGOOS = old }()
	personalGOOS = "darwin"
	t.Setenv("ALMA_NODE_MAC_NOTIFICATIONS", "")
	if !macNotifyGoOn(router.New("")) || macNotifyGoOn(router.New("-"+personal.Group)) || macNotifyGoOn(nil) {
		t.Fatal("darwin: Go's when the personal group is")
	}
	t.Setenv("ALMA_NODE_MAC_NOTIFICATIONS", "1")
	if macNotifyGoOn(router.New("")) {
		t.Fatal("kill switch ignored")
	}
	t.Setenv("ALMA_NODE_MAC_NOTIFICATIONS", "")
	personalGOOS = "linux"
	if macNotifyGoOn(router.New("")) {
		t.Fatal("linux: no watcher")
	}
	env := []string{"A=1", macNotifyEnv + "=1", "B=2"}
	if got := macNotifyChildEnv(env, false); !reflect.DeepEqual(got, []string{"A=1", "B=2"}) {
		t.Fatal(got)
	}
	if got := macNotifyChildEnv([]string{"A=1"}, true); !reflect.DeepEqual(got, []string{"A=1", macNotifyEnv + "=1"}) {
		t.Fatal(got)
	}
	if !reflect.DeepEqual(env, []string{"A=1", macNotifyEnv + "=1", "B=2"}) {
		t.Fatal("env changed in place", env)
	}
}

// tinyPlist is a bplist00 record {app, req: {titl, body}}.
func tinyPlist(app, title, body string) []byte {
	objs := [][]byte{}
	str := func(s string) []byte {
		if len(s) < 15 {
			return append([]byte{0x50 | byte(len(s))}, s...)
		}
		return append([]byte{0x5f, 0x10, byte(len(s))}, s...) // length as an int object
	}
	// 0 root dict, 1 "app", 2 "req", 3 app, 4 req dict, 5 "titl", 6 "body", 7 title, 8 body
	objs = append(objs, []byte{0xd2, 1, 2, 3, 4}, str("app"), str("req"), str(app),
		[]byte{0xd2, 5, 6, 7, 8}, str("titl"), str("body"), str(title), str(body))
	buf := []byte("bplist00")
	var offs []int
	for _, o := range objs {
		offs = append(offs, len(buf))
		buf = append(buf, o...)
	}
	table := len(buf)
	for _, o := range offs {
		buf = binary.BigEndian.AppendUint16(buf, uint16(o))
	}
	tr := make([]byte, 32)
	tr[6], tr[7] = 2, 1
	binary.BigEndian.PutUint64(tr[8:], uint64(len(objs)))
	binary.BigEndian.PutUint64(tr[24:], uint64(table))
	return append(buf, tr...)
}

// The watcher on the agent Go attached at a lazy boot: its state reaches
// the agent, check polls it in Go, and new notifications become batches,
// all with Node down.
func TestG38bMacNotifyWatcher(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_NODE_MAC_NOTIFICATIONS", "")
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, metadata TEXT);
INSERT INTO chat_threads (id, title) VALUES ('main', 'Alma');`)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db, Registry: router.New("")}
	var calls []string
	g38Personal(s, &calls)
	old := personalGOOS
	defer func() { personalGOOS = old }()
	personalGOOS = "darwin"
	ctx := context.Background()
	writePersonalState(t, `{"settings":{"threadId":"main","proactive":false,"routing":{"notifications":true,"mutedApps":["com.example.muted"]}}}`)
	if r := s.personalBootNeed(ctx, db); r != "" {
		t.Fatalf("boot need %q", r)
	}
	s.personalAttachIdle(ctx)
	a := s.Personal.Current()
	if a == nil {
		t.Fatal("not attached")
	}

	// Notification Center's database, laid out as macOS keeps it.
	src := filepath.Join(t.TempDir(), "db2", "db")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	nc, err := store.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	for _, q := range []string{
		`CREATE TABLE app (app_id INTEGER PRIMARY KEY, identifier VARCHAR)`,
		`CREATE TABLE record (rec_id INTEGER PRIMARY KEY, app_id INTEGER, data BLOB)`,
		`INSERT INTO app VALUES (1, 'com.tinyspeck.slackmacgap'), (2, 'com.example.muted')`,
	} {
		if _, err := nc.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	ins := func(id, app int, title, body string) {
		bundle := map[int]string{1: "com.tinyspeck.slackmacgap", 2: "com.example.muted"}[app]
		if _, err := nc.Exec(`INSERT INTO record VALUES (?, ?, ?)`, id, app, tinyPlist(bundle, title, body)); err != nil {
			t.Fatal(err)
		}
	}
	ins(1, 1, "Amy", "old")

	w := s.newMacNotify(ctx)
	w.DBPaths, w.GOOS, w.WorkDir = []string{src}, "darwin", filepath.Join(t.TempDir(), "work")
	var batches []macnotify.Batch
	w.OnBatch = func(b macnotify.Batch) { batches = append(batches, b) }
	s.macNotify.w = w
	s.Personal.Node.GoPoll = s.macNotifyPoll

	info := s.Personal.Node.PollNotifications(ctx) // POST /api/personal/notifications/check
	if info == nil || info.Val("status") != macnotify.StatusOK {
		t.Fatalf("poll: %v", info)
	}
	if len(calls) != 0 {
		t.Fatalf("Node asked: %v", calls)
	}
	got, _ := jsonx.AsObject(a.Overview(ctx).Val("notifications"))
	if got == nil || got.Val("status") != macnotify.StatusOK {
		t.Fatalf("agent not told: %v", got)
	}
	apps, _ := got.Val("apps").([]any)
	if len(apps) != 1 { // only Slack has a notification yet
		t.Fatalf("apps %v", apps)
	}

	ins(2, 1, "Amy", "lunch?")
	ins(3, 2, "Muted", "x")
	w.Poll()
	if len(batches) != 1 || batches[0].BundleID != "com.tinyspeck.slackmacgap" || len(batches[0].Items) != 1 || batches[0].Items[0].Body != "lunch?" {
		t.Fatalf("batches %+v", batches)
	}
	if !s.nodeIdle() {
		t.Fatalf("Node woken: %q", s.Child.WakeReason())
	}

	// Off: the agent hears it.
	v, _ := jsonx.Parse([]byte(`{"routing":{"notifications":false}}`))
	patch, _ := jsonx.AsObject(v)
	a.UpdateSettings(patch)
	w.Poll()
	got, _ = jsonx.AsObject(a.Overview(ctx).Val("notifications"))
	if got.Val("status") != macnotify.StatusOff {
		t.Fatalf("off: %v", got)
	}
}
