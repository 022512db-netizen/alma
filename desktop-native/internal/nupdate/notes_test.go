package nupdate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMergeNotesSpansEveryVersionSinceTheInstalledOne(t *testing.T) {
	rels := []release{
		{TagName: "v0.4.880", Body: "## 0.4.880\r\n\r\n- c"},
		{TagName: "v0.4.879", Body: "- b"}, // no heading of its own
		{TagName: "v0.4.878", Body: "## 0.4.878\n\n- a"},
		{TagName: "v0.4.877", Body: "## 0.4.877\n\n- installed"},
		{TagName: "v0.4.881", Body: "## 0.4.881\n\n- newer than offered"},
		{TagName: "v0.4.879-beta.1", Body: "- beta", Prerelease: true},
		{TagName: "v0.4.879", Body: "- duplicate"},
	}
	got := mergeNotes(rels, "0.4.877", "0.4.880")
	want := "## 0.4.880\n\n- c\n\n## 0.4.879\n\n- b\n\n## 0.4.878\n\n- a"
	if got != want {
		t.Fatalf("mergeNotes =\n%s\nwant\n%s", got, want)
	}
}

func TestCheckShowsNotesSinceInstalledVersion(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/latest-mac.yml", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("version: 0.4.880\nproduct: alma-native\nfiles:\n  - url: alma-0.4.880-mac-arm64.zip\n    sha512: x\n    size: 1\nreleaseNotes: |\n  ## 0.4.880\n\n  - feed\n"))
	})
	releases := `[{"tag_name":"v0.4.879","body":"## 0.4.879\n\n- b"},{"tag_name":"v0.4.878","body":"- a"}]`
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(releases)) })

	cfg := &Config{URL: srv.URL + "/", Channel: "latest", Product: "alma-native", Version: "0.4.877", GOOS: "darwin", GOARCH: "arm64"}
	u := &Updater{Config: cfg, NotesURL: srv.URL + "/releases"}
	up, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The releases list has not caught up with the feed yet: the feed's own
	// notes stay on top.
	if !strings.HasPrefix(up.Notes, "## 0.4.880") || !strings.Contains(up.Notes, "## 0.4.879\n\n- b") || !strings.Contains(up.Notes, "## 0.4.878\n\n- a") {
		t.Fatalf("notes = %q", up.Notes)
	}

	// The list unreachable: the feed's notes alone.
	u.NotesURL = srv.URL + "/missing"
	up, err = u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(up.Notes) != "## 0.4.880\n\n- feed" {
		t.Fatalf("fallback notes = %q", up.Notes)
	}
}

const testAtom = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>tag:github.com,2008:Repository/1109049119/v0.4.880</id>
    <content type="html">&lt;h2&gt;Bug Fixes&lt;/h2&gt;
&lt;ul&gt;
&lt;li&gt;Fixed &lt;strong&gt;Settings → Projects&lt;/strong&gt; showing a raw &lt;code&gt;&amp;lt;name&amp;gt;&lt;/code&gt; tag.&lt;/li&gt;
&lt;li&gt;a2&lt;/li&gt;
&lt;/ul&gt;</content>
  </entry>
  <entry>
    <id>tag:github.com,2008:Repository/1109049119/v0.4.879</id>
    <content type="html">&lt;h2&gt;0.4.879&lt;/h2&gt;
&lt;h3&gt;Features&lt;/h3&gt;
&lt;ul&gt;
&lt;li&gt;b&lt;/li&gt;
&lt;/ul&gt;</content>
  </entry>
</feed>`

// The API refusing (its 60 an hour per address, shared behind a proxy) left
// a check several versions behind with the feed's own notes only: the Atom
// feed stands in, and the list read last stands in for both.
func TestNotesFallBackToAtomThenCache(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/latest-mac.yml", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("version: 0.4.880\nproduct: alma-native\nfiles:\n  - url: alma-0.4.880-mac-arm64.zip\n    sha512: x\n    size: 1\nreleaseNotes: |\n  - feed\n"))
	})
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limit exceeded", http.StatusForbidden)
	})
	atomUp := true
	mux.HandleFunc("/releases.atom", func(w http.ResponseWriter, r *http.Request) {
		if !atomUp {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		w.Write([]byte(testAtom))
	})

	cfg := &Config{URL: srv.URL + "/", Channel: "latest", Product: "alma-native", Version: "0.4.878", GOOS: "darwin", GOARCH: "arm64"}
	u := &Updater{Config: cfg, NotesURL: srv.URL + "/releases", NotesFeedURL: srv.URL + "/releases.atom", CacheDir: t.TempDir()}
	up, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := "## 0.4.880\n\n## Bug Fixes\n\n- Fixed **Settings → Projects** showing a raw `<name>` tag.\n- a2\n\n## 0.4.879\n\n### Features\n\n- b"
	if up.Notes != want {
		t.Fatalf("notes from the Atom feed =\n%s\nwant\n%s", up.Notes, want)
	}

	atomUp = false
	up, err = u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if up.Notes != want {
		t.Fatalf("notes from the cache =\n%s\nwant\n%s", up.Notes, want)
	}
}
