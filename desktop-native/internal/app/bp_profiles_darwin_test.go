//go:build darwin

package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBpListProfilesFindsChromeAndArcLocally(t *testing.T) {
	home := t.TempDir()
	put := func(rel, body string) {
		p := filepath.Join(home, "Library", "Application Support", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("Google/Chrome/Local State", `{"profile":{"info_cache":{"Default":{"name":"yetone","user_name":"a@b.c"},"Profile 10":{"name":"Work"},"Profile 2":{"name":"Side"}}}}`)
	put("Google/Chrome/Default/Network/Cookies", "x")
	put("Google/Chrome/Profile 2/Cookies", "x") // legacy location
	put("Google/Chrome/Profile 10/Network/Cookies", "x")
	put("Google/Chrome/Profile 3/Preferences", "{}") // no cookies: skipped
	put("Arc/User Data/Local State", `not json`)     // corrupt: directories still listed
	put("Arc/User Data/Default/Network/Cookies", "x")
	put("Microsoft Edge/Default/Network/Cookies", "x") // no Local State: not a browser install

	got := bpListProfiles(home)
	want := []string{"chrome:Default", "chrome:Profile 2", "chrome:Profile 10", "arc:Default"}
	if len(got) != len(want) {
		t.Fatalf("got %d profiles %+v, want %v", len(got), got, want)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("profile %d = %s, want %s", i, got[i].ID, id)
		}
	}
	if got[0].AppName != "Google Chrome" || got[0].ProfileName != "yetone" || got[0].UserName != "a@b.c" {
		t.Fatalf("chrome default = %+v", got[0])
	}
	if got[3].ProfileName != "Default" {
		t.Fatalf("arc default without info_cache name = %+v", got[3])
	}
}
