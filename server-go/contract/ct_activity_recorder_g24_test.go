//go:build contract

package contract

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestCtActivityRecorderG24 is the native app's activity recorder end to
// end, with the screen, the input devices and the OCR faked
// (scripts/contract.sh CT_G24_RECORDER=1: contract/fakecu shoots the frame
// the test writes, contract/g24seed's stand-ins print the OCR text and the
// input events the test sets), recorded in node mode, where Node's own
// recorder runs:
//
//	CT_G24_RECORDER=1 CT_UPDATE_GOLDEN=1 CT_RUN='^TestCtActivityRecorderG24$' sh scripts/contract.sh node
//	CT_G24_RECORDER=1 ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtActivityRecorderG24$' sh scripts/contract.sh go
//
// It pins the boot's settings upgrade and auto-start, the snapshots the
// input events take (app focus, click, a typing pause; a click on an
// unchanged screen deduplicated; a sensitive app suppressed), their OCR
// frames, a lock closing the session and an unlock opening the next, and a
// semantic search over the frames. On a fresh lazy server (G24: the
// recorder is Go's) all of it but the search runs without Node: the frames
// wait for their embeddings, and the search wakes Node, which embeds them
// before it answers, so the results are the eager Node's. The Node it woke
// runs no second recorder: the events after the wake are recorded once and
// the computer-use daemon Go started is the only one.
func TestCtActivityRecorderG24(t *testing.T) {
	ctl := os.Getenv("ALMA_CT_G24")
	if ctl == "" || runtime.GOOS != "darwin" {
		t.Skip("CT_G24_RECORDER=1 runs only, on macOS")
	}
	c := newClient(t)
	db := ctDB(t)
	logf := os.Getenv("ALMA_CT_SERVER_LOG")
	lazy := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_SERVER") == "go"
	fresh := lazy && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && logf != ""
	readLog := func() string { b, _ := os.ReadFile(logf); return string(b) }
	if fresh && strings.Contains(readLog(), "[GoLazy] wake") {
		t.Fatalf("fresh: Node was woken at boot: %.300s", readLog()[strings.Index(readLog(), "[GoLazy] wake"):])
	}
	sandbox := filepath.Dir(ctl)
	frames := filepath.Join(ctl, "frames")
	norm := func(s string) string { return strings.ReplaceAll(s, sandbox, "<sandbox>") }
	var lines []string
	add := func(format string, a ...any) { lines = append(lines, norm(fmt.Sprintf(format, a...))) }

	count := func(table string) int {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
			if strings.Contains(err.Error(), "no such table") {
				return 0
			}
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}
	waitFor := func(what string, d time.Duration, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(d)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s (snapshots %d, ocr %d, events %d)\n%s", what,
					count("activity_snapshots"), count("activity_ocr_frames"), count("activity_events"), g24Tail(readLog(), 3000))
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	// The boot: the stored section upgraded (Bitwarden's id) and the
	// recorder started from it.
	waitFor("the recorder to run", 30*time.Second, func() bool {
		st := c.get("/api/activity-recorder/status").Want(200).Obj()
		return st["running"] == true
	})
	waitFor("the settings upgrade", 10*time.Second, func() bool {
		return strings.Contains(string(c.get("/api/settings").Want(200).Body), "com.bitwarden.desktop")
	})
	st := c.get("/api/activity-recorder/status").Want(200).Obj()
	add("status: running=%v keys=%s", st["running"], strings.Join(sortedKeys(st), ","))
	add("settings section: %s", recorderSection(t, c.get("/api/settings").Want(200).Body))
	// The helpers come from the seeded cache (no swiftc) before the first
	// event; the monitor is reading.
	time.Sleep(1500 * time.Millisecond)

	now := func() int64 { return time.Now().UnixMilli() }
	frame := func(seed int, text string) {
		t.Helper()
		writeG24Frame(t, filepath.Join(frames, "current.jpg"), seed)
		if err := os.WriteFile(filepath.Join(ctl, "ocr.txt"), []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	input := func(events ...map[string]any) {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(ctl, "input"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for _, e := range events {
			b, _ := json.Marshal(e)
			if _, err := f.Write(append(b, '\n')); err != nil {
				t.Fatal(err)
			}
		}
	}
	snaps, ocrs := 0, 0
	expect := func(step string, snapDelta, ocrDelta int) {
		t.Helper()
		want, wantOcr := snaps+snapDelta, ocrs+ocrDelta
		if snapDelta > 0 {
			waitFor(step+": snapshot", 15*time.Second, func() bool { return count("activity_snapshots") >= want })
		}
		if ocrDelta > 0 {
			waitFor(step+": ocr", 15*time.Second, func() bool { return count("activity_ocr_frames") >= wantOcr })
		}
		time.Sleep(700 * time.Millisecond) // a second snapshot would show here
		snaps, ocrs = count("activity_snapshots"), count("activity_ocr_frames")
		add("%s: snapshots %d, ocr %d, events %d, sessions %d", step, snaps, ocrs, count("activity_events"), count("activity_sessions"))
	}

	frame(1, "alpha invoice quarterly report numbers")
	input(map[string]any{"type": "app_focus", "bundleId": "com.ct.editor", "appName": "CT Editor", "timestamp": now()})
	expect("app_focus", 1, 1)

	frame(2, "beta kubernetes deploy pipeline green")
	input(map[string]any{"type": "click", "x": 120, "y": 80, "button": "left", "timestamp": now()})
	expect("click", 1, 1)

	input(map[string]any{"type": "click", "x": 121, "y": 81, "button": "left", "timestamp": now()})
	expect("click, same screen", 0, 0)

	frame(3, "gamma typing notes about the kubernetes cluster")
	for i := range 3 {
		input(map[string]any{"type": "keypress", "keyCode": 4 + i, "modifiers": 0, "timestamp": now()})
	}
	expect("typing pause", 1, 1)

	frame(4, "vault secret should never be read")
	input(map[string]any{"type": "app_focus", "bundleId": "com.ct.vault", "appName": "CT Vault", "timestamp": now()},
		map[string]any{"type": "click", "x": 5, "y": 6, "button": "left", "timestamp": now()})
	expect("sensitive app", 0, 0)

	frame(5, "delta pasta recipe dinner tonight")
	input(map[string]any{"type": "app_focus", "bundleId": "com.ct.browser", "appName": "CT Browser", "timestamp": now()})
	expect("app_focus browser", 1, 1)

	// The embeddings: an eager Node's embedder catches up on its schedule;
	// a fresh lazy server's frames wait (Node is not up) until a search.
	pending := func() int {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM activity_ocr_frames WHERE embedding IS NULL").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if lazy && !strings.Contains(readLog(), "[GoLazy] wake") {
		// Node is not up: no pass runs (Go keeps the schedule only).
		time.Sleep(2 * time.Second) // five of the schedule's ticks
		if n := pending(); n != 4 {
			t.Errorf("lazy: %d frames waiting for an embedding with Node idle, want 4", n)
		}
		if fresh {
			g21NoNode(t, logf, "the recorder's work")
			t.Logf("fresh: 0 Node wakes before the search, 4 frames waiting")
		}
	} else {
		waitFor("the embedder", 45*time.Second, func() bool { return pending() == 0 }) // BUSY_RETRY_MS, below
	}
	// route: GET /api/activity-recorder/search/semantic
	sem := c.get("/api/activity-recorder/search/semantic?q=kubernetes%20deploy&limit=3").Want(200)
	add("semantic: %s", semanticResults(t, db, sem.Body))
	add("pending after the search: %d", pending())
	if fresh {
		l := readLog()
		i := strings.Index(l, "[GoLazy] wake")
		if i < 0 || !strings.Contains(firstLine(l[i:]), "/api/activity-recorder/search/semantic") {
			t.Errorf("fresh: the first wake is not the search's: %q", firstLine(l[max(i, 0):]))
		}
		t.Logf("fresh: %d Node wake(s), the first the semantic search", strings.Count(l, "[GoLazy] wake"))
	}

	// After the wake: one recorder still (Node runs none of its own).
	time.Sleep(1500 * time.Millisecond)
	frame(6, "epsilon after the wake one recorder")
	input(map[string]any{"type": "click", "x": 300, "y": 200, "button": "right", "timestamp": now()})
	expect("click after the search", 1, 1)

	input(map[string]any{"type": "lock", "timestamp": now()})
	waitFor("the session to close", 10*time.Second, func() bool {
		var n int
		_ = db.QueryRow("SELECT COUNT(*) FROM activity_sessions WHERE ended_at IS NOT NULL").Scan(&n)
		return n == 1
	})
	input(map[string]any{"type": "unlock", "timestamp": now()})
	waitFor("the unlock", 10*time.Second, func() bool { return count("activity_sessions") == 2 })
	expect("lock, unlock", 0, 0)

	// Every frame embedded before the dump: an eager Node's embedder on its
	// schedule; Go's schedule runs its passes while the Node the search
	// woke is up (a second search would drain them if it were not).
	if lazy {
		c.get("/api/activity-recorder/search/semantic?q=epsilon&limit=1").Want(200)
		// The search drains the frames waiting for an embedding before it
		// answers; the schedule defers its own pass after the click above.
		if n := pending(); n != 0 {
			t.Errorf("lazy: %d frames waiting for an embedding after a search, want 0 (the search drains them)", n)
		}
	}
	// Node's embedder defers a pass by 30s (BUSY_RETRY_MS) when it ticks
	// within 6s of an input event, so the clicks and the lock above can push
	// the last pass that far out.
	waitFor("the last embedding", 45*time.Second, func() bool { return pending() == 0 })
	dumpG24(t, db, add)
	if b, err := os.ReadFile(filepath.Join(frames, "log")); err == nil {
		if n := strings.Count(string(b), "start "); n != 1 {
			t.Errorf("computer-use daemons started: %d, want 1\n%s", n, b)
		}
	} else {
		t.Errorf("fakecu log: %v", err)
	}
	if fresh || lazy {
		ctG22WakeNode(c)
		time.Sleep(time.Second)
		if n := count("activity_sessions"); n != 2 {
			t.Errorf("sessions after Node is up: %d, want 2", n)
		}
	}
	if lazy && strings.Count(readLog(), "[ActivityRecorder] Starting on") > 1 {
		t.Errorf("two recorders started:\n%s", regexp.MustCompile(`(?m)^.*\[ActivityRecorder\] Starting on.*$`).FindAllString(readLog(), -1))
	}

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "activity-recorder-g24.golden.txt")
	if os.Getenv("CT_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("golden:\n%s", got)
		return
	}
	want, _ := os.ReadFile(golden)
	if got != string(want) {
		t.Errorf("differs from %s; got:\n%s\nwant:\n%s", golden, got, want)
	}
}

func g24Tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// writeG24Frame writes a 640x360 screen of flat blocks (4-pixel aligned, so
// the compare frame's 4x reduction is exact in either server's scaler);
// each seed's blocks and shades differ enough for the histogram test.
func writeG24Frame(t *testing.T, path string, seed int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	bg := uint8(40 * seed % 256)
	for y := range 360 {
		for x := range 640 {
			v := bg
			if (x/80+y/60+seed)%3 == 0 {
				v = 255 - bg
			} else if (x/40)%(seed+1) == 0 {
				v = uint8((int(bg) + 96) % 256)
			}
			img.Set(x, y, color.RGBA{v, v, uint8((int(v) + 30*seed) % 256), 255})
		}
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// recorderSection is settings.activityRecorder, its keys sorted.
func recorderSection(t *testing.T, raw []byte) string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return "bad settings: " + err.Error()
	}
	var sec map[string]any
	if err := json.Unmarshal(m["activityRecorder"], &sec); err != nil {
		return "bad section: " + string(m["activityRecorder"])
	}
	b, _ := json.Marshal(sec) // map keys sort
	return string(b)
}

// semanticResults is the search's answer: each result's text and score,
// and whether its ids name the frame's rows.
func semanticResults(t *testing.T, db *sql.DB, raw []byte) string {
	t.Helper()
	var r struct {
		Results []struct {
			ID, SessionID, SnapshotID, Text string
			Score                           float64
			CreatedAt                       any
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return "bad: " + string(raw)
	}
	var out []string
	for _, x := range r.Results {
		var n int
		_ = db.QueryRow("SELECT COUNT(*) FROM activity_ocr_frames WHERE id = ? AND session_id = ? AND snapshot_id = ?", x.ID, x.SessionID, x.SnapshotID).Scan(&n)
		_, num := x.CreatedAt.(float64)
		out = append(out, fmt.Sprintf("%q %.4f rows=%d createdAt=%v", x.Text, x.Score, n, num))
	}
	return "[" + strings.Join(out, "; ") + "]"
}

// dumpG24 adds the recorder's rows, in order, with their ids, times and
// paths replaced by what they stand for.
func dumpG24(t *testing.T, db *sql.DB, add func(string, ...any)) {
	t.Helper()
	q := func(query string, scan func(*sql.Rows) error) {
		rows, err := db.Query(query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				t.Fatal(err)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	sessIdx := map[string]int{}
	snapIdx := map[string]int{}
	q(`SELECT id, started_at, ended_at, duration_ms, trigger_kind, app_names, event_count, snapshot_count, total_bytes, analysis_status, storage_tier FROM activity_sessions ORDER BY started_at, rowid`, func(r *sql.Rows) error {
		var id, trig, apps, status, tier string
		var started int64
		var ended, dur sql.NullInt64
		var events, snaps, bytes int
		if err := r.Scan(&id, &started, &ended, &dur, &trig, &apps, &events, &snaps, &bytes, &status, &tier); err != nil {
			return err
		}
		sessIdx[id] = len(sessIdx)
		add("session %d: trigger=%s apps=%s events=%d snapshots=%d bytes>0=%v analysis=%s tier=%s ended=%v duration=%v",
			sessIdx[id], trig, apps, events, snaps, bytes > 0, status, tier, ended.Valid, dur.Valid)
		return nil
	})
	q(`SELECT session_id, kind, app_name, data FROM activity_events ORDER BY timestamp, rowid`, func(r *sql.Rows) error {
		var sid, kind, data string
		var app sql.NullString
		if err := r.Scan(&sid, &kind, &app, &data); err != nil {
			return err
		}
		var d map[string]any
		if json.Unmarshal([]byte(data), &d) == nil {
			if _, ok := d["firstTimestamp"].(float64); ok {
				d["firstTimestamp"] = "<ts>"
			}
			b, _ := json.Marshal(d)
			data = string(b)
		}
		add("event s%d: %s app=%s data=%s", sessIdx[sid], kind, nullStr(app), data)
		return nil
	})
	var outDir string
	q(`SELECT id, session_id, file_path, width, height, size_bytes, trigger, app_name, window_title, hash_hex, histogram, diff_pct, storage_tier FROM activity_snapshots ORDER BY timestamp, rowid`, func(r *sql.Rows) error {
		var id, sid, path, trig, tier string
		var w, h int
		var size int64
		var app, title, hash, hist sql.NullString
		var diff sql.NullFloat64
		if err := r.Scan(&id, &sid, &path, &w, &h, &size, &trig, &app, &title, &hash, &hist, &diff, &tier); err != nil {
			return err
		}
		snapIdx[id] = len(snapIdx)
		fi, err := os.Stat(path)
		onDisk := err == nil && fi.Size() == size
		if outDir == "" {
			outDir = filepath.Dir(filepath.Dir(path))
		}
		var bins []float64
		_ = json.Unmarshal([]byte(hist.String), &bins)
		d := "null"
		if diff.Valid {
			d = fmt.Sprintf("%.2f", math.Round(diff.Float64*100)/100)
		}
		add("snapshot %d s%d: %s app=%s title=%s %dx%d jpg=%v on disk=%v hash=%v bins=%d diff=%s tier=%s",
			snapIdx[id], sessIdx[sid], trig, nullStr(app), nullStr(title), w, h, strings.HasSuffix(path, ".jpg"), onDisk,
			len(hash.String) == 8, len(bins), d, tier)
		return nil
	})
	add("snapshots folder: %s", outDir)
	q(`SELECT snapshot_id, session_id, text, char_count, token_count, embedding IS NOT NULL, embedding_model, embedding_dim FROM activity_ocr_frames ORDER BY created_at, rowid`, func(r *sql.Rows) error {
		var snap, sid, text string
		var chars, tokens int
		var has bool
		var model sql.NullString
		var dim sql.NullInt64
		if err := r.Scan(&snap, &sid, &text, &chars, &tokens, &has, &model, &dim); err != nil {
			return err
		}
		add("ocr snapshot %d s%d: %q chars=%d tokens=%d embedding=%v model=%s dim=%d", snapIdx[snap], sessIdx[sid], text, chars, tokens, has, nullStr(model), dim.Int64)
		return nil
	})
}
