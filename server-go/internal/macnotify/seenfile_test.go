package macnotify

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSeenFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "notification-apps.json")
	if got := LoadSeen(path); len(got) != 0 {
		t.Fatalf("missing file = %+v", got)
	}
	in := []SeenApp{
		{BundleID: "com.tencent.xinwechat", App: "WeChat", Count: 3, LastAt: "2026-12-21T01:00:00.000Z", Chats: []SeenChat{{Name: "Family", Count: 2}, {Name: "Bob", Count: 1}}},
		{BundleID: "slack", App: "Slack", Count: 0, LastAt: ""},
	}
	if err := SaveSeen(path, in); err != nil {
		t.Fatal(err)
	}
	got := LoadSeen(path)
	if fmt.Sprint(got) != fmt.Sprint(in) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, in)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("tmp left behind: %v", err)
	}

	// The most recent seenFileCap apps are kept.
	var many []SeenApp
	for i := range seenFileCap + 5 {
		many = append(many, SeenApp{BundleID: fmt.Sprintf("app%02d", i), App: "A", LastAt: fmt.Sprintf("2026-12-21T00:%02d:00.000Z", i)})
	}
	if err := SaveSeen(path, many); err != nil {
		t.Fatal(err)
	}
	got = LoadSeen(path)
	if len(got) != seenFileCap || got[0].BundleID != "app64" {
		t.Fatalf("cap: %d first %s", len(got), got[0].BundleID)
	}

	// A broken file reads as nothing.
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadSeen(path); len(got) != 0 {
		t.Fatalf("broken file = %+v", got)
	}
}

func TestWatcherSeenFileLoadsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seen.json")
	if err := SaveSeen(path, []SeenApp{{BundleID: "slack", App: "Slack", Count: 2, Chats: []SeenChat{{Name: "Amy", Count: 2}}}}); err != nil {
		t.Fatal(err)
	}
	w := &Watcher{SeenFile: path}
	if !w.seedSeen([]AppCount{{BundleID: "slack"}, {BundleID: "com.tinyspeck.other"}}) {
		t.Fatal("seed added nothing")
	}
	apps := w.SeenApps(0)
	if len(apps) != 2 || apps[0].BundleID != "slack" || apps[0].Count != 2 || len(apps[0].Chats) != 1 {
		t.Fatalf("apps = %+v", apps)
	}
}
