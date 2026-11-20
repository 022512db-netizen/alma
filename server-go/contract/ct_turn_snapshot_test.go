//go:build contract

package contract

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Turn begin S2: a turn in a workspace snapshots it before the model runs
// (server.ts prepareTurn → snapshotService.createSnapshot; Go's
// internal/snapshots when ALMA_GO_SNAPSHOT_URL is handed to Node) and puts
// the snapshot's id on the user message. The golden keeps, per turn, the
// .alma-snapshots files (config.json and history.json as text, the
// snapshot's keys, stats, parent and index with each object's content),
// the .gitignore, and after a files-only rollback (Node's, reading the
// snapshot) the workspace's files. The fourth turn follows the rollback:
// its stats are against the index the rollback wrote.

// snapshotInGo: turn begin S2 is on (go mode, routes on, no kill switch).
func snapshotInGo() bool {
	return ctServer() == "go" && os.Getenv("ALMA_GO_ROUTES") != "off" && os.Getenv("ALMA_NODE_GEN_SNAPSHOT") != "1" &&
		os.Getenv("ALMA_NODE_GEN_OWNER") != "1" && os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

var (
	snapTS  = regexp.MustCompile(`"timestamp": "[0-9T:.\-]+Z"`)
	snapID  = regexp.MustCompile(`\b[0-9a-f]{16}\b`)
	snapRow = regexp.MustCompile(`user message: [^"]+"`)
)

func TestCtTurnSnapshot(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	dir := filepath.Join(ctTempDir(t), "snapws")
	for rel, body := range map[string]string{
		"a.txt": "hello", "src/main.go": "package x", "layout.tsx": "kept out by /out/",
		"node_modules/x/y.js": "kept out", "app.log": "kept out by config", "data/raw.csv": "1,2",
		"1": "an array-index key", ".gitignore": "foo",
	} {
		ctWriteFile(t, dir, rel, body)
	}
	wsp := ctWorkspace(t, c, dir)
	tid := str(ctThread(t, c, map[string]any{"model": model, "title": uniq("ct snap"), "workspaceId": str(wsp["id"])})["id"])
	ws := wsDial(t, "/ws/threads")
	var lines []string
	ids := map[string]string{}
	norm := func(s string) string {
		s = snapTS.ReplaceAllString(s, `"timestamp": "<ts>"`)
		s = snapRow.ReplaceAllString(s, `user message: <row>"`)
		return snapID.ReplaceAllStringFunc(s, func(id string) string {
			if n, ok := ids[id]; ok {
				return n
			}
			return id
		})
	}
	snapDir := filepath.Join(dir, ".alma-snapshots")
	var userRows []string

	turn := func(name string) {
		t.Helper()
		from := b25LogLen(t)
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, "snapshot "+name)
		var snapshotID, rowID string
		for _, m := range ws.since(mark) {
			if m["type"] == "message_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "user" {
				if v := str(dig(m, "data", "metadata", "snapshotId")); v != "" {
					snapshotID, rowID = v, str(dig(m, "data", "id"))
				}
			}
		}
		if snapshotID == "" {
			t.Fatalf("%s: no message_updated with a snapshotId", name)
		}
		userRows = append(userRows, rowID)
		ids[snapshotID] = "<s" + itoa(len(ids)+1) + ">"
		if b24HasLog(t) {
			want := 0
			if snapshotInGo() {
				want = 1
			}
			if k := b27Count(t, from, "[Snapshot] created in Go"); k != want {
				t.Errorf("%s: %d snapshot(s) created in Go, want %d", name, k, want)
			}
		}
		lines = append(lines, "== "+name, "message snapshotId: "+ids[snapshotID])
		read := func(rel string) string {
			b, err := os.ReadFile(filepath.Join(snapDir, rel))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return string(b)
		}
		lines = append(lines, "config.json: "+strings.ReplaceAll(read("config.json"), "\n", "⏎"))
		lines = append(lines, "history.json: "+strings.ReplaceAll(norm(read("history.json")), "\n", "⏎"))
		var snap map[string]any
		raw := read("snapshots/" + snapshotID + ".json")
		if err := json.Unmarshal([]byte(raw), &snap); err != nil {
			t.Fatalf("%s: snapshot json: %v", name, err)
		}
		var keys []string
		for _, m := range regexp.MustCompile(`^\{"(id|timestamp|message|parentId|stats|index)"|,"(id|timestamp|message|parentId|stats|index)":`).FindAllStringSubmatch(raw, -1) {
			keys = append(keys, m[1]+m[2])
		}
		lines = append(lines, "snapshot keys: "+strings.Join(keys, ","))
		if m := str(snap["message"]); m != "before response to user message: "+rowID {
			t.Errorf("%s: snapshot message %q (user row %s)", name, m, rowID)
		}
		lines = append(lines, "parentId: "+norm(string(mustJSON(snap["parentId"]))))
		lines = append(lines, "stats: "+string(mustJSON(snap["stats"])))
		idx, _ := snap["index"].(map[string]any)
		var cur map[string]any
		if err := json.Unmarshal([]byte(read("index.json")), &cur); err != nil {
			t.Fatalf("%s: index.json: %v", name, err)
		}
		if string(mustJSON(cur)) != string(mustJSON(idx)) {
			t.Errorf("%s: index.json %s != snapshot index %s", name, mustJSON(cur), mustJSON(idx))
		}
		paths := make([]string, 0, len(idx))
		for p := range idx {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			h := str(idx[p])
			gz, err := os.ReadFile(filepath.Join(snapDir, "objects", h[:2], h[2:]))
			body := "<missing>"
			if err == nil {
				if zr, err := gzip.NewReader(bytes.NewReader(gz)); err == nil {
					b, _ := io.ReadAll(zr)
					body = string(b)
				}
			}
			lines = append(lines, "  "+filepath.ToSlash(p)+" "+h+" "+body)
		}
		gi, _ := ctReadFile(t, dir, ".gitignore")
		lines = append(lines, ".gitignore: "+strings.ReplaceAll(gi, "\n", "⏎"))
	}

	turn("first")
	ctWriteFile(t, dir, "a.txt", "changed")
	ctWriteFile(t, dir, "b.txt", "new")
	if err := os.Remove(filepath.Join(dir, "src", "main.go")); err != nil {
		t.Fatal(err)
	}
	turn("second")
	ctWriteFile(t, dir, ".alma-snapshots/config.json", `{"version":1,"ignorePatterns":["data/**","[!a]"]}`)
	turn("config-globs")

	rb := c.post("/api/messages/"+esc(userRows[0])+"/rollback", map[string]any{"mode": "files-only"})
	lines = append(lines, "== rollback to first", "status: "+itoa(rb.Status))
	var files []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			if rel == ".alma-snapshots" {
				return filepath.SkipDir
			}
			return nil
		}
		b, _ := os.ReadFile(p)
		files = append(files, "  "+filepath.ToSlash(rel)+" "+strings.ReplaceAll(string(b), "\n", "⏎"))
		return nil
	})
	sort.Strings(files)
	lines = append(lines, files...)
	turn("after-rollback")
	goldenCompare(t, "turn-snapshot.golden.txt", lines)
}
