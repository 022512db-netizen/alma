package server

// G22: thread loops (electron/server.ts restoreLoops / listLoopsApi /
// tickLoops). Node's loop timer fires a loop's turns, and only a Node that
// ran restoreLoops at boot has one; so a launch with an active loop needs
// Node at once (lazyBootNeed), and while Node is idle there is none: GET
// /api/loops is {loops: []}. Kill switch ALMA_NODE_GEN_LAZY_LOOPS=1.

import (
	"context"
	"database/sql"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// activeLoops is restoreLoops' scan: the threads outside prompt apps whose
// metadata.loop is active (isLoopActive: !!loop && !loop.stoppedAt).
// sure=false: a row Go cannot read as drizzle's JSON column would.
func activeLoops(ctx context.Context, db *sql.DB) (n int, sure bool) {
	rows, err := db.QueryContext(ctx, `SELECT metadata FROM chat_threads WHERE prompt_app_id IS NULL AND metadata IS NOT NULL AND instr(metadata, 'loop') > 0`)
	if err != nil {
		return 0, false
	}
	defer rows.Close()
	for rows.Next() {
		var raw sql.NullString
		if rows.Scan(&raw) != nil {
			return 0, false
		}
		v, err := jsonx.Parse([]byte(raw.String))
		if err != nil {
			return 0, false
		}
		meta, ok := jsonx.AsObject(v)
		if !ok {
			if strings.HasPrefix(strings.TrimSpace(raw.String), "{") {
				return 0, false
			}
			continue // an array, string or number: (x).loop is undefined
		}
		loop := meta.Val("loop")
		if !jsonx.Truthy(loop) {
			continue
		}
		lo, ok := jsonx.AsObject(loop)
		if !ok || !jsonx.Truthy(lo.Val("stoppedAt")) {
			n++
		}
	}
	return n, rows.Err() == nil
}

// loopsBootNeed: an active loop has turns to fire on Node's loop timer.
func loopsBootNeed(ctx context.Context, db *sql.DB) string {
	if !lazyIdleOn("LOOPS") {
		return ""
	}
	n, sure := activeLoops(ctx, db)
	if !sure {
		return "thread loops unreadable"
	}
	if n > 0 {
		return "thread loops"
	}
	return ""
}

// GET /api/loops while Node is idle: Go's loops (G50), else no loop is
// running.
func (s *Server) loopsIdle(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db := s.DB()
	if s.loopsOwned() && db != nil { // G208: Go's whether Node runs or not
		if done, err := s.loopsListIdle(w, r, db); done {
			return err
		}
	}
	if !s.idleFor("LOOPS") || db == nil {
		return httpx.ErrDefer
	}
	if done, err := s.loopsListIdle(w, r, db); done { // G50: Go's loop timer
		return err
	}
	if n, sure := activeLoops(r.Context(), db); !sure || n > 0 {
		return httpx.ErrDefer // set while idle by a route Node answered: Node's
	}
	o := jsonx.NewRecord(1)
	o.Set("loops", []any{})
	httpx.JSON(w, r, http.StatusOK, o)
	return nil
}

// ttsIdlePaths are the B89 paths op's resources and appPath for the idle
// child (nodePaths: what its entry and electron-shim would report).
func (s *Server) ttsIdlePaths() (resources, appPath string, ok bool) {
	p, _, ok := s.nodePathsOS() // G295: Windows too
	if !ok {
		return "", "", false
	}
	return p.ResourcesPath, p.AppPath, true
}

// ttsIdleSherpa is sherpaWorker.available() (tts/sherpa/worker-client.ts)
// for the idle child, where app.isPackaged is false: resolveBunPath, the
// worker script (resources, then the app path and its parent) and
// sherpa-onnx-node's entry under the app path. Kill switch
// ALMA_NODE_GEN_LAZY_TTSSTATUS=1.
func (s *Server) ttsIdleSherpa() (available, ok bool) {
	if !s.idleFor("TTSSTATUS") {
		return false, false
	}
	p, getenv, ok := s.nodePathsOS() // G295: Windows too
	if !ok {
		return false, false
	}
	if resolveBunPath(p.ResourcesPath, p.AppPath, getenv("ALMA_TEST_BUN_PATH"), darwinMajor()) == "" {
		return false, true
	}
	worker := []string{
		filepath.Join(p.AppPath, "electron", "tts", "sherpa", "tts-worker.cjs"),
		filepath.Join(p.AppPath, "..", "electron", "tts", "sherpa", "tts-worker.cjs"),
	}
	if p.ResourcesPath != "" {
		worker = append([]string{filepath.Join(p.ResourcesPath, "tts", "sherpa", "tts-worker.cjs")}, worker...)
	}
	found := false
	for _, c := range worker {
		if existsSync(c) {
			found = true
			break
		}
	}
	if !found {
		return false, true
	}
	return existsSync(filepath.Join(p.AppPath, "node_modules", "sherpa-onnx-node", "sherpa-onnx.js")), true
}
