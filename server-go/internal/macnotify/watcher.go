package macnotify

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// Watch statuses (NotificationWatchStatus).
const (
	StatusOff         = "off"
	StatusOK          = "ok"
	StatusNeedsAccess = "needs_access"
	StatusUnsupported = "unsupported"
	StatusError       = "error"
)

// Row is one record row of the database.
type Row struct {
	RecID    int64
	BundleID string
	Data     []byte
}

// AppCount is an app the database already holds notifications from.
type AppCount struct {
	BundleID string
	Count    int
}

// ReadResult is a RecordReader's answer.
type ReadResult struct {
	MaxRecID int64
	Rows     []Row
	// Apps, on the first read: the apps already there, busiest first.
	Apps []AppCount
}

// RecordReader reads the rows newer than after (nil: the first read) from a
// database file.
type RecordReader func(dbFile string, after *int64) (ReadResult, error)

// SeenApp is an app that sent notifications since Alma started.
type SeenApp struct {
	BundleID string
	App      string
	Count    int
	LastAt   string
	Chats    []SeenChat
}

// Watcher is MacNotificationWatcher.
type Watcher struct {
	Enabled  func() bool
	Muted    func() []string
	OnBatch  func(Batch)
	OnStatus func(status string)
	// OnSeen: new apps or counts in SeenApps.
	OnSeen   func()
	WorkDir  string
	Reader   RecordReader
	Interval time.Duration // 0: 30 s
	DBPaths  []string      // nil: DBCandidates()
	GOOS     string        // "": runtime.GOOS
	// SeenFile keeps SeenApps across restarts ("": memory only).
	SeenFile string

	pollMu    sync.Mutex // one pass at a time
	mu        sync.Mutex
	cursor    *int64
	lastStamp string
	status    string
	err       string
	seen      map[string]*SeenApp
	order     []string // seen's insertion order (Map order in Node)
	started   bool
	// seenLoaded: SeenFile has been read into seen.
	seenLoaded bool
}

// Status is the watcher's status ("off" before the first pass).
func (w *Watcher) Status() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status == "" {
		return StatusOff
	}
	return w.status
}

// Err is the last pass's error message ("" unless Status is error).
func (w *Watcher) Err() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

// SeenApps is seenApps: busiest first, then most recent (limit 0: all).
func (w *Watcher) SeenApps(limit int) []SeenApp {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.loadSeenLocked()
	out := make([]SeenApp, 0, len(w.order))
	for _, id := range w.order {
		e := *w.seen[id]
		e.Chats = append([]SeenChat(nil), e.Chats...)
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].LastAt > out[j].LastAt
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Info is the {status, platform, error?, apps} the agent shows (setNotificationInfo).
func (w *Watcher) Info() *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("status", w.Status())
	o.Set("platform", "darwin")
	if msg := w.Err(); msg != "" {
		o.Set("error", msg)
	}
	apps := []any{}
	for _, a := range w.SeenApps(30) {
		apps = append(apps, SeenAppJSON(a))
	}
	o.Set("apps", apps)
	return o
}

// Run is start(): a pass now and every Interval until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	w.mu.Lock()
	if w.started {
		w.mu.Unlock()
		return
	}
	w.started = true
	w.mu.Unlock()
	every := w.Interval
	if every <= 0 {
		every = 30 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		w.Poll()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Poll is poll(): one pass (a settings change takes effect at once).
func (w *Watcher) Poll() {
	w.pollMu.Lock()
	defer w.pollMu.Unlock()
	goos := w.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos != "darwin" {
		w.setStatus(StatusUnsupported, "")
		return
	}
	if !w.Enabled() {
		// Turning it back on starts from "now", not from what piled up meanwhile.
		w.mu.Lock()
		w.cursor, w.lastStamp = nil, ""
		w.mu.Unlock()
		w.setStatus(StatusOff, "")
		return
	}
	paths := w.DBPaths
	if paths == nil {
		paths = DBCandidates()
	}
	src := ""
	for _, p := range paths {
		if _, err := os.Stat(filepath.Dir(p)); err != nil {
			if isPermission(err) {
				src = p
				break
			}
			continue
		}
		if _, err := os.Stat(p); err == nil {
			src = p
			break
		}
	}
	if src == "" {
		w.setStatus(StatusUnsupported, "")
		return
	}
	if err := w.pass(src); err != nil {
		if isPermission(err) {
			w.setStatus(StatusNeedsAccess, "")
			return
		}
		w.setStatus(StatusError, err.Error())
	}
}

func (w *Watcher) pass(src string) error {
	stamp, err := statStamp(src)
	if err != nil {
		return err
	}
	w.mu.Lock()
	same := stamp == w.lastStamp && w.cursor != nil
	w.mu.Unlock()
	if same {
		w.setStatus(StatusOK, "")
		return nil
	}
	cp, err := w.copyDB(src)
	if err != nil {
		return err
	}
	w.mu.Lock()
	cursor := w.cursor
	w.mu.Unlock()
	res, err := w.Reader(cp, cursor)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.lastStamp = stamp
	first := w.cursor == nil
	// A flood past the read limit is dropped, and a rebuilt database starts over.
	max := res.MaxRecID
	w.cursor = &max
	w.mu.Unlock()
	w.setStatus(StatusOK, "")
	if first {
		// History is not news, but its apps belong in the mute list.
		if w.seedSeen(res.Apps) {
			w.saveSeen()
			if w.OnSeen != nil {
				w.OnSeen()
			}
		}
		return nil
	}
	var decoded []Notification
	for _, r := range res.Rows {
		if IsSystemApp(r.BundleID) {
			continue
		}
		if n, ok := DecodeRecord(r.RecID, r.BundleID, r.Data); ok && !IsSystemApp(n.BundleID) {
			decoded = append(decoded, n)
		}
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	w.mu.Lock()
	for _, n := range decoded {
		e := w.seenLocked(n.BundleID, n.App)
		e.Count++
		e.LastAt = now
		e.AddChat(ChatName(n))
	}
	w.mu.Unlock()
	if len(decoded) > 0 {
		w.saveSeen()
		if w.OnSeen != nil {
			w.OnSeen()
		}
	}
	var muted []string
	if w.Muted != nil {
		muted = w.Muted()
	}
	var keep []Notification
	for _, n := range decoded {
		if !IsSkippedApp(n.BundleID, muted) {
			keep = append(keep, n)
		}
	}
	for _, b := range BatchByApp(keep, 10) {
		w.OnBatch(b)
	}
	return nil
}

func (w *Watcher) seenLocked(id, app string) *SeenApp {
	w.loadSeenLocked()
	e := w.seen[id]
	if e == nil {
		e = &SeenApp{BundleID: id, App: app}
		w.seen[id] = e
		w.order = append(w.order, id)
	}
	return e
}

func (w *Watcher) seedSeen(apps []AppCount) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.loadSeenLocked()
	added := false
	for _, a := range apps {
		id := strings.ToLower(jsonx.TrimJS(a.BundleID))
		if id == "" || IsSystemApp(id) || w.seen[id] != nil {
			continue
		}
		// count 0: the list's numbers stay "since Alma started".
		w.seenLocked(id, AppName(id))
		added = true
	}
	return added
}

func (w *Watcher) copyDB(src string) (string, error) {
	if err := os.MkdirAll(w.WorkDir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(w.WorkDir, "notifications.db")
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := os.Remove(dst + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if err := copyFile(src, dst); err != nil {
		return "", err
	}
	if _, err := os.Stat(src + "-wal"); err == nil {
		if err := copyFile(src+"-wal", dst+"-wal"); err != nil {
			return "", err
		}
	}
	return dst, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (w *Watcher) setStatus(s, msg string) {
	w.mu.Lock()
	if s == StatusError {
		w.err = msg
	} else {
		w.err = ""
	}
	cur := w.status
	if cur == "" {
		cur = StatusOff
	}
	if s == cur {
		w.mu.Unlock()
		return
	}
	w.status = s
	w.mu.Unlock()
	if w.OnStatus != nil {
		w.OnStatus(s)
	}
}

func statStamp(file string) (string, error) {
	parts := make([]string, 2)
	for i, f := range []string{file, file + "-wal"} {
		st, err := os.Stat(f)
		if err != nil {
			if isPermission(err) {
				return "", err
			}
			parts[i] = "-"
			continue
		}
		parts[i] = fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
	}
	return strings.Join(parts, "|"), nil
}

func isPermission(err error) bool { return errors.Is(err, fs.ErrPermission) }

// SQLiteReader is sqliteRecordReader: the reader the app uses, on the
// private copy.
func SQLiteReader(open func(file string) (*sql.DB, error)) RecordReader {
	return func(file string, after *int64) (ReadResult, error) {
		if _, err := os.Stat(file); err != nil { // fileMustExist
			return ReadResult{}, err
		}
		db, err := open(file)
		if err != nil {
			return ReadResult{}, err
		}
		defer db.Close()
		var res ReadResult
		var max sql.NullInt64
		if err := db.QueryRow(`SELECT MAX(rec_id) AS m FROM record`).Scan(&max); err != nil {
			return res, err
		}
		res.MaxRecID = max.Int64
		if after == nil {
			rows, err := db.Query(`SELECT a.identifier AS bundleId, COUNT(*) AS count FROM record r JOIN app a ON a.app_id = r.app_id GROUP BY a.app_id ORDER BY count DESC LIMIT 60`)
			if err != nil {
				return res, err
			}
			defer rows.Close()
			for rows.Next() {
				var id any
				var n int
				if err := rows.Scan(&id, &n); err != nil {
					return res, err
				}
				if s, ok := id.(string); ok {
					res.Apps = append(res.Apps, AppCount{BundleID: s, Count: n})
				}
			}
			return res, rows.Err()
		}
		rows, err := db.Query(`SELECT r.rec_id AS recId, a.identifier AS bundleId, r.data AS data FROM record r JOIN app a ON a.app_id = r.app_id WHERE r.rec_id > ? ORDER BY r.rec_id LIMIT 300`, *after)
		if err != nil {
			return res, err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var bundle, data any
			if err := rows.Scan(&id, &bundle, &data); err != nil {
				return res, err
			}
			b, ok := data.([]byte)
			if !ok {
				continue
			}
			s, _ := bundle.(string)
			res.Rows = append(res.Rows, Row{RecID: id, BundleID: s, Data: append([]byte(nil), b...)})
		}
		return res, rows.Err()
	}
}

// loadSeenLocked reads SeenFile into seen once (w.mu held).
func (w *Watcher) loadSeenLocked() {
	if w.seen == nil {
		w.seen = map[string]*SeenApp{}
	}
	if w.seenLoaded {
		return
	}
	w.seenLoaded = true
	for _, a := range LoadSeen(w.SeenFile) {
		if w.seen[a.BundleID] == nil {
			e := a
			w.seen[a.BundleID] = &e
			w.order = append(w.order, a.BundleID)
		}
	}
}

// saveSeen writes seen to SeenFile.
func (w *Watcher) saveSeen() {
	if w.SeenFile == "" {
		return
	}
	_ = SaveSeen(w.SeenFile, w.SeenApps(0))
}
