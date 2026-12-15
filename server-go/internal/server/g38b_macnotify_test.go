package server

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/linuxnotify"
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
	t.Setenv("ALMA_NO_LINUX_NOTIFICATIONS", "")
	if !macNotifyGoOn(router.New("")) || macNotifyGoOn(router.New("-"+personal.Group)) || macNotifyGoOn(nil) {
		t.Fatal("darwin: Go's when the personal group is")
	}
	t.Setenv("ALMA_NODE_MAC_NOTIFICATIONS", "1")
	if macNotifyGoOn(router.New("")) {
		t.Fatal("kill switch ignored")
	}
	t.Setenv("ALMA_NODE_MAC_NOTIFICATIONS", "")
	personalGOOS = "linux"
	if !macNotifyGoOn(router.New("")) || macNotifyGoOn(router.New("-"+personal.Group)) || macNotifyGoOn(nil) {
		t.Fatal("linux: Go's when the personal group is")
	}
	t.Setenv("ALMA_NO_LINUX_NOTIFICATIONS", "1")
	if macNotifyGoOn(router.New("")) {
		t.Fatal("linux kill switch ignored")
	}
	t.Setenv("ALMA_NO_LINUX_NOTIFICATIONS", "")
	personalGOOS = "windows"
	if macNotifyGoOn(router.New("")) {
		t.Fatal("windows: no watcher")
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
	var pendingWG sync.WaitGroup
	s.Personal.Node.OnStateChanged = func(*jsonx.Object) {
		if s.Personal.Pending() {
			pendingWG.Add(1)
		}
	}
	origPending := s.Personal.Node.OnPendingState
	s.Personal.Node.OnPendingState = func(snap *jsonx.Object) {
		defer pendingWG.Done()
		origPending(snap)
	}
	defer pendingWG.Wait()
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

type fakeLinuxMonitorConn struct {
	ch   chan linuxnotify.RawNotification
	once sync.Once
}

func (f *fakeLinuxMonitorConn) Messages() <-chan linuxnotify.RawNotification { return f.ch }
func (f *fakeLinuxMonitorConn) Err() error                                   { return nil }
func (f *fakeLinuxMonitorConn) Close() error {
	f.once.Do(func() { close(f.ch) })
	return nil
}

// TestG38bLinuxNotifyWatcher verifies Linux session D-Bus notification routing
// on a lazy-booted server: Node stays idle, status/platform/apps reach the
// personal agent overview, incoming D-Bus messages batch and mute cleanly, and
// disabling or missing D-Bus surfaces immediately.
func TestG38bLinuxNotifyWatcher(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	t.Setenv("ALMA_NO_LINUX_NOTIFICATIONS", "")
	db := routetest.DB(t, `CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT, metadata TEXT);
INSERT INTO chat_threads (id, title) VALUES ('main', 'Alma');`)
	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), db: db, Registry: router.New("")}
	var calls []string
	g38Personal(s, &calls)
	old := personalGOOS
	defer func() { personalGOOS = old }()
	personalGOOS = "linux"
	var pendingWG sync.WaitGroup
	s.Personal.Node.OnStateChanged = func(snap *jsonx.Object) {
		if s.Personal.Pending() {
			pendingWG.Add(1)
		}
		s.macNotifyStateChanged(snap)
	}
	origPending := s.Personal.Node.OnPendingState
	s.Personal.Node.OnPendingState = func(snap *jsonx.Object) {
		defer pendingWG.Done()
		origPending(snap)
	}
	defer pendingWG.Wait()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	writePersonalState(t, `{"settings":{"threadId":"main","proactive":false,"routing":{"notifications":true,"mutedApps":["com.discordapp.discord"]}}}`)
	if r := s.personalBootNeed(ctx, db); r != "" {
		t.Fatalf("linux boot need %q, want empty (Node stays idle)", r)
	}
	s.personalAttachIdle(ctx)
	a := s.Personal.Current()
	if a == nil {
		t.Fatal("not attached")
	}

	var (
		mu       sync.Mutex
		busDown  = true
		curConn  *fakeLinuxMonitorConn
		batches  []macnotify.Batch
		batchCh  = make(chan macnotify.Batch, 8)
	)
	w := s.newLinuxNotify(ctx)
	w.BatchWindow = 30 * time.Millisecond
	w.PollInterval = 5 * time.Second
	w.ReconnectMin = 30 * time.Millisecond
	w.ReconnectMax = 60 * time.Millisecond
	w.Connect = func(context.Context) (linuxnotify.MonitorConn, error) {
		mu.Lock()
		defer mu.Unlock()
		if busDown {
			return nil, linuxnotify.ErrBusUnavailable
		}
		curConn = &fakeLinuxMonitorConn{ch: make(chan linuxnotify.RawNotification, 16)}
		return curConn, nil
	}
	w.OnBatch = func(b macnotify.Batch) {
		mu.Lock()
		batches = append(batches, b)
		mu.Unlock()
		batchCh <- b
	}
	s.macNotify.w = w
	s.Personal.Node.GoPoll = s.macNotifyPoll

	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	// Wait for initial dbus_unavailable status without waking Node.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ := jsonx.AsObject(a.Overview(ctx).Val("notifications")); got != nil && got.Val("status") == linuxnotify.StatusDBusUnavailable {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, _ := jsonx.AsObject(a.Overview(ctx).Val("notifications"))
	if got == nil || got.Val("status") != linuxnotify.StatusDBusUnavailable || got.Val("platform") != "linux" {
		t.Fatalf("dbus_unavailable overview: %v", got)
	}
	if len(calls) != 0 || !s.nodeIdle() {
		t.Fatalf("Node woken on dbus_unavailable: calls=%v reason=%q", calls, s.Child.WakeReason())
	}

	// Bring D-Bus up and call POST /api/personal/notifications/check.
	mu.Lock()
	busDown = false
	mu.Unlock()
	info := s.Personal.Node.PollNotifications(ctx)
	if info == nil || info.Val("status") != linuxnotify.StatusOK || info.Val("platform") != "linux" {
		t.Fatalf("poll after bus up: %v", info)
	}

	// Feed Slack (routed), Discord (muted), and Alma (self-filtered).
	mu.Lock()
	mc := curConn
	mu.Unlock()
	mc.ch <- linuxnotify.RawNotification{AppName: "Slack", DesktopEntry: "slack", Summary: "Amy", Body: "<b>Deploy ready?</b>"}
	mc.ch <- linuxnotify.RawNotification{AppName: "Discord", DesktopEntry: "com.discordapp.Discord", Summary: "General", Body: "muted"}
	mc.ch <- linuxnotify.RawNotification{AppName: "Alma", Summary: "Alma", Body: "self"}

	select {
	case b := <-batchCh:
		if b.BundleID != "slack" || b.App != "Slack" || len(b.Items) != 1 || b.Items[0].Body != "Deploy ready?" {
			t.Fatalf("unexpected batch: %+v", b)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Linux notification batch")
	}
	// Verify overview lists both Slack and Discord (muted), never Alma, and Node stays idle.
	got, _ = jsonx.AsObject(a.Overview(ctx).Val("notifications"))
	apps, _ := got.Val("apps").([]any)
	if len(apps) != 2 {
		t.Fatalf("expected 2 seen apps (slack + muted discord), got %v", apps)
	}
	if len(calls) != 0 || !s.nodeIdle() {
		t.Fatalf("Node woken: calls=%v reason=%q", calls, s.Child.WakeReason())
	}

	// Turning notifications off pokes the watcher via OnStateChanged -> status becomes "off".
	v, _ := jsonx.Parse([]byte(`{"routing":{"notifications":false}}`))
	patch, _ := jsonx.AsObject(v)
	a.UpdateSettings(patch)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if g, _ := jsonx.AsObject(a.Overview(ctx).Val("notifications")); g != nil && g.Val("status") == linuxnotify.StatusOff {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, _ = jsonx.AsObject(a.Overview(ctx).Val("notifications"))
	if got == nil || got.Val("status") != linuxnotify.StatusOff {
		t.Fatalf("off overview: %v", got)
	}
}

func TestG38bLinuxPersonalIdlePlatform(t *testing.T) {
	t.Setenv("ALMA_USER_DATA_DIR", t.TempDir())
	old := personalGOOS
	defer func() { personalGOOS = old }()
	personalGOOS = "linux"

	s := &Server{Child: nodechild.New(nodechild.Config{Lazy: true}), Registry: router.New("")}
	var calls []string
	g38Personal(s, &calls)
	s.macNotify.w = s.newLinuxNotify(context.Background())

	a := s.personalIdle()
	if a == nil {
		t.Fatal("expected idle agent when no state.json exists")
	}
	got, _ := jsonx.AsObject(a.Overview(context.Background()).Val("notifications"))
	if got == nil || got.Val("status") != linuxnotify.StatusOff || got.Val("platform") != "linux" {
		t.Fatalf("idle overview notifications = %v, want status=off platform=linux", got)
	}
}
