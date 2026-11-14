package plan

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// This file is electron/plan-weave.ts, function for function, over jsonx
// documents so plan.json and state.json keep the bytes Node writes
// (unknown keys, key order, JS number text). Every document is checked
// (wellFormed*) before it is used: a shape Node would handle in a way
// this port does not reproduce (a TypeError, String() of an object, a
// lone surrogate) is errDefer, raised before anything is written.

const defaultMaxReviewCycles = 3.0

// weaveError is PlanWeaveError: the route answers status {error: msg}.
type weaveError struct {
	msg    string
	status int
}

func (e *weaveError) Error() string { return e.msg }

func werr(msg string, status int) error { return &weaveError{msg, status} }

// errDefer leaves the request to Node (nothing has been written).
var errDefer = errors.New("plan: defer to Node")

type engine struct {
	root string
	now  func() time.Time
}

func (e *engine) iso() string { return isoTime(e.now()) }

func isoTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func planDir(root string) string      { return filepath.Join(root, ".alma", "plan") }
func manifestPath(root string) string { return filepath.Join(planDir(root), "plan.json") }
func statePath(root string) string    { return filepath.Join(planDir(root), "state.json") }
func resultsDir(root string) string   { return filepath.Join(planDir(root), "results") }

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// findPlanRoot walks up from an absolute, clean dir.
func findPlanRoot(dir string) (string, bool) {
	cur := dir
	for i := 0; i < 32; i++ {
		if exists(manifestPath(cur)) {
			return cur, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", false
}

func writeJSON(p string, v any) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(indent2(v), '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// readJSON is readJson: nil for a missing file, invalid JSON or `null`.
// A document jsonx would not read back as JSON.parse does is errDefer.
func readJSON(p string) (any, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, errDefer
	}
	s := decodeUTF8(b)
	if strings.HasPrefix(s, "\uFEFF") {
		return nil, nil // JSON.parse rejects a BOM
	}
	if loneSurrogate.MatchString(s) {
		return nil, errDefer
	}
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		return nil, errDefer // JSON.parse may disagree on what is invalid
	}
	return v, nil
}

// ---- document shapes ---------------------------------------------------

func isStr(v any) bool { _, ok := v.(string); return ok }

func optStr(o *jsonx.Object, k string) bool {
	v, ok := o.Get(k)
	return !ok || v == nil || isStr(v)
}

// strList: absent/null, or an array of strings.
func strList(o *jsonx.Object, k string) bool {
	v, ok := o.Get(k)
	if !ok || v == nil {
		return true
	}
	a, ok := v.([]any)
	if !ok {
		return false
	}
	for _, e := range a {
		if !isStr(e) {
			return false
		}
	}
	return true
}

func list(o *jsonx.Object, k string) []string {
	a, _ := o.Val(k).([]any)
	out := make([]string, 0, len(a))
	for _, e := range a {
		out = append(out, e.(string))
	}
	return out
}

func objs(v any) []*jsonx.Object {
	a, _ := v.([]any)
	out := make([]*jsonx.Object, 0, len(a))
	for _, e := range a {
		out = append(out, e.(*jsonx.Object))
	}
	return out
}

func wellFormedManifest(m *jsonx.Object) bool {
	if !isStr(m.Val("title")) || !isStr(m.Val("goal")) || !optStr(m, "ownerThreadId") {
		return false
	}
	tasks, ok := m.Val("tasks").([]any)
	if !ok {
		return false
	}
	for _, tv := range tasks {
		t, ok := jsonx.AsObject(tv)
		if !ok || !isStr(t.Val("id")) || !isStr(t.Val("title")) || !optStr(t, "description") ||
			!strList(t, "acceptance") || !strList(t, "deps") {
			return false
		}
		blocks, ok := t.Val("blocks").([]any)
		if !ok {
			return false
		}
		for _, bv := range blocks {
			b, ok := jsonx.AsObject(bv)
			if !ok || !isStr(b.Val("id")) || !isStr(b.Val("title")) || !isStr(b.Val("instructions")) || !strList(b, "deps") {
				return false
			}
			if ty := b.Val("type"); ty != "implementation" && ty != "review" {
				return false
			}
			if mc, ok := b.Get("maxReviewCycles"); ok && mc != nil {
				if _, ok := mc.(float64); !ok {
					return false
				}
			}
		}
	}
	// taskStatus recurses through task deps: a hand-made cycle overflows
	// Node's stack (its 500); here it would take the process down.
	ts := tasksOf(m)
	var ids []string
	seen := map[string]bool{}
	for _, t := range ts {
		if id := sval(t, "id"); !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return detectCycle(ids, func(id string) []string {
		if t := findTask(m, id); t != nil {
			return list(t, "deps")
		}
		return nil
	}) == nil
}

func isCount(v any) bool {
	f, ok := v.(float64)
	return ok && f >= 0 && f == float64(int64(f)) && f < 1<<53
}

func wellFormedState(s *jsonx.Object) bool {
	blocks, ok := jsonx.AsObject(s.Val("blocks"))
	if !ok {
		return false
	}
	for _, k := range blocks.Keys() {
		rt, ok := jsonx.AsObject(blocks.Val(k))
		if !ok || !isCount(rt.Val("runs")) || !isCount(rt.Val("cycles")) || !optStr(rt, "outcome") || !optStr(rt, "blockedReason") {
			return false
		}
		switch rt.Val("status") {
		case "pending", "ready", "in_progress", "done", "blocked":
		default:
			return false
		}
	}
	cur, ok := s.Get("current")
	if !ok {
		return false
	}
	if cur != nil {
		c, ok := jsonx.AsObject(cur)
		if !ok || !isStr(c.Val("id")) || (c.Val("kind") != "block" && c.Val("kind") != "feedback") {
			return false
		}
	}
	fbs, ok := s.Val("feedback").([]any)
	if !ok {
		return false
	}
	for _, fv := range fbs {
		f, ok := jsonx.AsObject(fv)
		if !ok || !isStr(f.Val("id")) || !isStr(f.Val("sourceRef")) || !isStr(f.Val("content")) || !isStr(f.Val("status")) {
			return false
		}
	}
	return true
}

// loadManifest: nil when there is no plan.
func (e *engine) loadManifest() (*jsonx.Object, error) {
	v, err := readJSON(manifestPath(e.root))
	if err != nil || v == nil {
		return nil, err
	}
	m, ok := jsonx.AsObject(v)
	if !ok || !wellFormedManifest(m) {
		return nil, errDefer
	}
	return m, nil
}

func newState(updatedAt string) *jsonx.Object {
	s := jsonx.NewObject()
	s.Set("blocks", jsonx.NewObject())
	s.Set("current", nil)
	s.Set("feedback", []any{})
	s.Set("updatedAt", updatedAt)
	return s
}

func (e *engine) loadState() (*jsonx.Object, error) {
	v, err := readJSON(statePath(e.root))
	if err != nil {
		return nil, err
	}
	if v == nil {
		return newState(e.iso()), nil
	}
	s, ok := jsonx.AsObject(v)
	if !ok || !wellFormedState(s) {
		return nil, errDefer
	}
	return s, nil
}

func (e *engine) saveState(s *jsonx.Object) error {
	s.Set("updatedAt", e.iso())
	return writeJSON(statePath(e.root), s)
}

// check loads both documents the way the routes will, so a shape this
// port leaves to Node defers before the first write.
func (e *engine) check() error {
	m, err := e.loadManifest()
	if err != nil {
		return err
	}
	if m != nil {
		if _, ok := slug(sval(m, "title")); !ok { // archive's name
			return errDefer
		}
	}
	_, err = e.loadState()
	return err
}

// ---- refs ----------------------------------------------------------------

func makeRef(task, block string) string { return task + ":" + block }

func parseRef(ref string) (string, string, error) {
	idx := strings.Index(ref, ":")
	if idx <= 0 || idx == len(ref)-1 {
		return "", "", werr(`Invalid block ref "`+ref+`" — expected "<taskId>:<blockId>" (e.g. T1:B1)`, 400)
	}
	return ref[:idx], ref[idx+1:], nil
}

func tasksOf(m *jsonx.Object) []*jsonx.Object  { return objs(m.Val("tasks")) }
func blocksOf(t *jsonx.Object) []*jsonx.Object { return objs(t.Val("blocks")) }
func sval(o *jsonx.Object, k string) string    { s, _ := o.Val(k).(string); return s }

func findTask(m *jsonx.Object, id string) *jsonx.Object {
	for _, t := range tasksOf(m) {
		if sval(t, "id") == id {
			return t
		}
	}
	return nil
}

func findBlockIn(t *jsonx.Object, id string) *jsonx.Object {
	for _, b := range blocksOf(t) {
		if sval(b, "id") == id {
			return b
		}
	}
	return nil
}

func findBlock(m *jsonx.Object, ref string) (*jsonx.Object, *jsonx.Object, error) {
	taskID, blockID, err := parseRef(ref)
	if err != nil {
		return nil, nil, err
	}
	t := findTask(m, taskID)
	if t == nil {
		return nil, nil, werr(`Unknown task "`+taskID+`" in ref "`+ref+`"`, 404)
	}
	b := findBlockIn(t, blockID)
	if b == nil {
		return nil, nil, werr(`Unknown block "`+blockID+`" in task "`+taskID+`"`, 404)
	}
	return t, b, nil
}

// ---- status derivation ----------------------------------------------------

func blockRuntime(s *jsonx.Object, ref string) *jsonx.Object {
	blocks, _ := jsonx.AsObject(s.Val("blocks"))
	if rt, ok := jsonx.AsObject(blocks.Val(ref)); ok {
		return rt
	}
	rt := jsonx.NewObject()
	rt.Set("status", "pending")
	rt.Set("runs", 0.0)
	rt.Set("cycles", 0.0)
	blocks.Set(ref, rt)
	return rt
}

func num(o *jsonx.Object, k string) float64 { f, _ := o.Val(k).(float64); return f }

func taskStatus(m, s, task *jsonx.Object) string {
	tid := sval(task, "id")
	var rts []*jsonx.Object
	for _, b := range blocksOf(task) {
		rts = append(rts, blockRuntime(s, makeRef(tid, sval(b, "id"))))
	}
	all := true
	for _, rt := range rts {
		if rt.Val("status") != "done" {
			all = false
			break
		}
	}
	if all {
		return "done"
	}
	for _, rt := range rts {
		st := rt.Val("status")
		if st == "in_progress" || st == "done" || num(rt, "runs") > 0 || num(rt, "cycles") > 0 {
			return "in_progress"
		}
	}
	for _, depID := range list(task, "deps") {
		dep := findTask(m, depID)
		if dep == nil || taskStatus(m, s, dep) != "done" {
			return "pending"
		}
	}
	return "ready"
}

func deriveStatuses(m, s *jsonx.Object) {
	for _, task := range tasksOf(m) {
		tid := sval(task, "id")
		taskDepsDone := true
		for _, depID := range list(task, "deps") {
			dep := findTask(m, depID)
			ok := dep != nil
			if ok {
				for _, b := range blocksOf(dep) {
					if blockRuntime(s, makeRef(sval(dep, "id"), sval(b, "id"))).Val("status") != "done" {
						ok = false
						break
					}
				}
			}
			if !ok {
				taskDepsDone = false
				break
			}
		}
		for _, block := range blocksOf(task) {
			rt := blockRuntime(s, makeRef(tid, sval(block, "id")))
			switch rt.Val("status") {
			case "done", "in_progress", "blocked":
				continue
			}
			blockDepsDone := true
			for _, d := range list(block, "deps") {
				if blockRuntime(s, makeRef(tid, d)).Val("status") != "done" {
					blockDepsDone = false
					break
				}
			}
			if taskDepsDone && blockDepsDone {
				rt.Set("status", "ready")
			} else {
				rt.Set("status", "pending")
			}
		}
	}
}

func openFeedback(s *jsonx.Object) *jsonx.Object {
	for _, f := range objs(s.Val("feedback")) {
		if f.Val("status") == "open" {
			return f
		}
	}
	return nil
}

func current(s *jsonx.Object) *jsonx.Object {
	c, _ := jsonx.AsObject(s.Val("current"))
	return c
}

// ---- snapshot ---------------------------------------------------------------

func emptySnapshot(root string) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("exists", false)
	o.Set("workspacePath", root)
	o.Set("tasks", []any{})
	o.Set("current", nil)
	o.Set("openFeedback", nil)
	o.Set("progress", progress(0, 0))
	return o
}

func progress(done, total int) *jsonx.Object {
	p := jsonx.NewObject()
	p.Set("done", done)
	p.Set("total", total)
	return p
}

func copyIfPresent(dst, src *jsonx.Object, key, as string) {
	if v, ok := src.Get(key); ok {
		dst.Set(as, v)
	}
}

func maxCycles(block *jsonx.Object) float64 {
	if f, ok := block.Val("maxReviewCycles").(float64); ok {
		return f
	}
	return defaultMaxReviewCycles
}

func (e *engine) snapshot() (*jsonx.Object, error) {
	m, err := e.loadManifest()
	if err != nil {
		return nil, err
	}
	if m == nil {
		return emptySnapshot(e.root), nil
	}
	s, err := e.loadState()
	if err != nil {
		return nil, err
	}
	deriveStatuses(m, s)
	done, total := 0, 0
	var tasks []any
	for _, task := range tasksOf(m) {
		tid := sval(task, "id")
		var blocks []any
		for _, block := range blocksOf(task) {
			ref := makeRef(tid, sval(block, "id"))
			rt := blockRuntime(s, ref)
			total++
			if rt.Val("status") == "done" {
				done++
			}
			b := jsonx.NewObject()
			b.Set("ref", ref)
			b.Set("id", block.Val("id"))
			b.Set("type", block.Val("type"))
			b.Set("title", block.Val("title"))
			b.Set("status", rt.Val("status"))
			b.Set("runs", rt.Val("runs"))
			b.Set("cycles", rt.Val("cycles"))
			if block.Val("type") == "review" {
				b.Set("maxReviewCycles", maxCycles(block))
			}
			copyIfPresent(b, rt, "outcome", "outcome")
			copyIfPresent(b, rt, "blockedReason", "blockedReason")
			blocks = append(blocks, b)
		}
		t := jsonx.NewObject()
		t.Set("id", task.Val("id"))
		t.Set("title", task.Val("title"))
		t.Set("status", taskStatus(m, s, task))
		if d := task.Val("deps"); d != nil {
			t.Set("deps", d)
		} else {
			t.Set("deps", []any{})
		}
		if blocks == nil {
			blocks = []any{}
		}
		t.Set("blocks", blocks)
		tasks = append(tasks, t)
	}
	if tasks == nil {
		tasks = []any{}
	}
	o := jsonx.NewObject()
	o.Set("exists", true)
	o.Set("workspacePath", e.root)
	copyIfPresent(o, m, "ownerThreadId", "ownerThreadId")
	o.Set("title", m.Val("title"))
	o.Set("goal", m.Val("goal"))
	o.Set("tasks", tasks)
	o.Set("current", s.Val("current"))
	if fb := openFeedback(s); fb != nil {
		o.Set("openFeedback", fb)
	} else {
		o.Set("openFeedback", nil)
	}
	o.Set("progress", progress(done, total))
	copyIfPresent(o, m, "createdAt", "createdAt")
	copyIfPresent(o, s, "updatedAt", "updatedAt")
	return o, nil
}

func (e *engine) snapshotForThread(threadID string) (*jsonx.Object, error) {
	snap, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	if snap.Val("exists") != true || snap.Val("ownerThreadId") == threadID {
		return snap, nil
	}
	return emptySnapshot(e.root), nil
}

func snapTasks(snap *jsonx.Object) []*jsonx.Object { return objs(snap.Val("tasks")) }

func snapProgress(snap *jsonx.Object) (int, int) {
	p, _ := jsonx.AsObject(snap.Val("progress"))
	d, _ := p.Val("done").(int)
	t, _ := p.Val("total").(int)
	return d, t
}

// ---- lifecycle ----------------------------------------------------------

func (e *engine) setPlan(m *jsonx.Object, force bool, owner string) (*jsonx.Object, error) {
	existing, err := e.loadManifest()
	if err != nil {
		return nil, err
	}
	if existing != nil && !force {
		snap, err := e.snapshot()
		if err != nil {
			return nil, err
		}
		started := false
		for _, t := range snapTasks(snap) {
			if st := t.Val("status"); st == "in_progress" || st == "done" {
				started = true
				break
			}
		}
		d, tot := snapProgress(snap)
		if started && !(tot > 0 && d == tot) {
			return nil, werr(`A plan ("`+sval(existing, "title")+`") is already in progress in `+e.root+`. `+
				"Finish it, or pass --force to replace it (previous plan is archived automatically).", 409)
		}
	}
	if existing != nil {
		if _, err := e.archive(); err != nil {
			return nil, err
		}
	}
	if o := jsonx.TrimJS(owner); o != "" {
		m.Set("ownerThreadId", o)
	}
	created := e.iso()
	m.Set("createdAt", created)
	if err := writeJSON(manifestPath(e.root), m); err != nil {
		return nil, err
	}
	s := newState(created)
	deriveStatuses(m, s)
	if err := e.saveState(s); err != nil {
		return nil, err
	}
	return e.snapshot()
}

func (e *engine) claimOwnership(threadID string) error {
	owner := jsonx.TrimJS(threadID)
	if owner == "" {
		return nil
	}
	m, err := e.loadManifest()
	if err != nil || m == nil {
		return err
	}
	cur := m.Val("ownerThreadId")
	if jsonx.Truthy(cur) && cur != owner {
		return werr("This plan belongs to another thread.", 409)
	}
	if !jsonx.Truthy(cur) {
		m.Set("ownerThreadId", owner)
		return writeJSON(manifestPath(e.root), m)
	}
	return nil
}

func (e *engine) reset() (*jsonx.Object, error) {
	m, err := e.loadManifest()
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, werr("No plan found in "+e.root, 404)
	}
	if err := os.RemoveAll(resultsDir(e.root)); err != nil {
		return nil, err
	}
	s := newState(e.iso())
	deriveStatuses(m, s)
	if err := e.saveState(s); err != nil {
		return nil, err
	}
	return e.snapshot()
}

// slug is the archive name's: title.toLowerCase(), runs of [^a-z0-9] → -.
func slug(title string) (string, bool) {
	var b strings.Builder
	dash := false
	for _, r := range title {
		if r >= 0x80 && unicode.ToLower(r) < 0x80 {
			return "", false // İ, K (Kelvin): JS lowercases them to ASCII differently
		}
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = s[:40]
	}
	if s == "" {
		s = "plan"
	}
	return s, true
}

func (e *engine) archive() (*jsonx.Object, error) {
	m, err := e.loadManifest()
	if err != nil {
		return nil, err
	}
	o := jsonx.NewObject()
	if m == nil {
		o.Set("archivedTo", nil)
		return o, nil
	}
	sl, ok := slug(sval(m, "title"))
	if !ok {
		return nil, errDefer
	}
	stamp := strings.NewReplacer(":", "-", ".", "-").Replace(e.iso())
	dest := filepath.Join(e.root, ".alma", "plan-archive", stamp+"-"+sl)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, err
	}
	if err := os.Rename(planDir(e.root), dest); err != nil {
		return nil, err
	}
	o.Set("archivedTo", dest)
	return o, nil
}

func (e *engine) delete() error { return os.RemoveAll(planDir(e.root)) }

// ---- claiming -------------------------------------------------------------

func (e *engine) requireManifest() (*jsonx.Object, error) {
	m, err := e.loadManifest()
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, werr("No plan found in "+e.root+". Create one with: alma plan set --file <plan.json>", 404)
	}
	return m, nil
}

func claimEntry(kind, id, at string) *jsonx.Object {
	c := jsonx.NewObject()
	c.Set("kind", kind)
	c.Set("id", id)
	c.Set("claimedAt", at)
	return c
}

// agentOf is `block.agent ?? task.agent` (block nil: task.agent): ok=false
// when the result is undefined.
func agentOf(block, task *jsonx.Object) (any, bool) {
	if block != nil {
		if v, ok := block.Get("agent"); ok && v != nil {
			return v, true
		}
	}
	return task.Get("agent")
}

func (e *engine) claimNext() (*jsonx.Object, error) {
	m, err := e.requireManifest()
	if err != nil {
		return nil, err
	}
	s, err := e.loadState()
	if err != nil {
		return nil, err
	}
	deriveStatuses(m, s)
	cur := current(s)

	if fb := openFeedback(s); fb != nil {
		id := sval(fb, "id")
		already := cur != nil && cur.Val("kind") == "feedback" && cur.Val("id") == id
		if !already {
			s.Set("current", claimEntry("feedback", id, e.iso()))
			if err := e.saveState(s); err != nil {
				return nil, err
			}
		}
		task, _, err := findBlock(m, sval(fb, "sourceRef"))
		if err != nil {
			return nil, err
		}
		o := jsonx.NewObject()
		o.Set("kind", "feedback")
		o.Set("feedbackId", id)
		if a, ok := agentOf(nil, task); ok {
			o.Set("agent", a)
		}
		o.Set("packet", renderFeedbackPacket(m, fb))
		o.Set("alreadyClaimed", already)
		return o, nil
	}

	blockResult := func(ref string, task, block *jsonx.Object, already bool) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("kind", "block")
		o.Set("ref", ref)
		o.Set("blockType", block.Val("type"))
		if a, ok := agentOf(block, task); ok {
			o.Set("agent", a)
		}
		o.Set("packet", e.renderBlockPacket(m, s, task, block))
		o.Set("alreadyClaimed", already)
		return o
	}

	if cur != nil && cur.Val("kind") == "block" {
		ref := sval(cur, "id")
		task, block, err := findBlock(m, ref)
		if err != nil {
			return nil, err
		}
		return blockResult(ref, task, block, true), nil
	}

	for _, task := range tasksOf(m) {
		for _, block := range blocksOf(task) {
			ref := makeRef(sval(task, "id"), sval(block, "id"))
			rt := blockRuntime(s, ref)
			if rt.Val("status") != "ready" {
				continue
			}
			rt.Set("status", "in_progress")
			s.Set("current", claimEntry("block", ref, e.iso()))
			if err := e.saveState(s); err != nil {
				return nil, err
			}
			return blockResult(ref, task, block, false), nil
		}
	}

	snap, err := e.snapshot()
	if err != nil {
		return nil, err
	}
	none := func(reason string) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("kind", "none")
		o.Set("reason", reason)
		return o
	}
	if d, t := snapProgress(snap); d == t {
		return none("All blocks are done — the plan is complete. 🎉"), nil
	}
	var blocked []string
	for _, t := range snapTasks(snap) {
		for _, b := range objs(t.Val("blocks")) {
			if b.Val("status") == "blocked" {
				reason := "no reason"
				if r, ok := b.Get("blockedReason"); ok && r != nil {
					reason = r.(string)
				}
				blocked = append(blocked, sval(b, "ref")+" ("+reason+")")
			}
		}
	}
	if len(blocked) > 0 {
		return none("No claimable work. Blocked blocks: " + strings.Join(blocked, ", ") + ". " + "Unblock with: alma plan unblock <ref>"), nil
	}
	return none("No claimable work — remaining blocks are waiting on dependencies."), nil
}

// ---- submissions ------------------------------------------------------------

func ensureClaimable(s *jsonx.Object, ref string, rt *jsonx.Object) error {
	cur := current(s)
	if cur != nil && cur.Val("kind") == "block" && cur.Val("id") == ref {
		return nil
	}
	if cur != nil {
		return werr("Another work item is in progress ("+sval(cur, "kind")+" "+sval(cur, "id")+"). "+"Finish it first, or run: alma plan claim", 400)
	}
	if st := rt.Val("status"); st != "ready" && st != "in_progress" {
		return werr("Block "+ref+" is "+st.(string)+" — it cannot accept a submission yet.", 400)
	}
	return nil
}

func (e *engine) writeResult(taskID, name, content string) (string, error) {
	dir := filepath.Join(resultsDir(e.root), taskID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, name)
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return p, os.WriteFile(p, []byte(content), 0o644)
}

func fmtNum(f float64) string { return jsonx.FormatNumber(f) }

func (e *engine) submitResult(ref, report string) (*jsonx.Object, error) {
	if jsonx.TrimJS(report) == "" {
		return nil, werr("Report content is required.", 400)
	}
	m, err := e.requireManifest()
	if err != nil {
		return nil, err
	}
	s, err := e.loadState()
	if err != nil {
		return nil, err
	}
	deriveStatuses(m, s)
	task, block, err := findBlock(m, ref)
	if err != nil {
		return nil, err
	}
	if block.Val("type") != "implementation" {
		return nil, werr("Block "+ref+" is a review block — use: alma plan review "+ref+" --verdict <passed|needs_changes>", 400)
	}
	rt := blockRuntime(s, ref)
	if err := ensureClaimable(s, ref, rt); err != nil {
		return nil, err
	}
	runID := num(rt, "runs") + 1
	reportPath, err := e.writeResult(sval(task, "id"), sval(block, "id")+".run-"+fmtNum(runID)+".md", report)
	if err != nil {
		return nil, err
	}
	rt.Set("runs", runID)
	rt.Set("status", "done")
	rt.Set("updatedAt", e.iso())
	s.Set("current", nil)
	deriveStatuses(m, s)
	if err := e.saveState(s); err != nil {
		return nil, err
	}
	o := jsonx.NewObject()
	o.Set("ref", ref)
	o.Set("runId", runID)
	o.Set("status", rt.Val("status"))
	o.Set("reportPath", reportPath)
	o.Set("next", "alma plan claim")
	return o, nil
}

func (e *engine) submitReview(ref string, verdict any, notes string) (*jsonx.Object, error) {
	if verdict != "passed" && verdict != "needs_changes" {
		return nil, werr(`Verdict must be "passed" or "needs_changes".`, 400)
	}
	if verdict == "needs_changes" && jsonx.TrimJS(notes) == "" {
		return nil, werr("A needs_changes verdict requires notes describing the required changes.", 400)
	}
	m, err := e.requireManifest()
	if err != nil {
		return nil, err
	}
	s, err := e.loadState()
	if err != nil {
		return nil, err
	}
	deriveStatuses(m, s)
	task, block, err := findBlock(m, ref)
	if err != nil {
		return nil, err
	}
	if block.Val("type") != "review" {
		return nil, werr("Block "+ref+" is an implementation block — use: alma plan submit "+ref+" --report <file>", 400)
	}
	rt := blockRuntime(s, ref)
	if err := ensureClaimable(s, ref, rt); err != nil {
		return nil, err
	}
	taskID, blockID := sval(task, "id"), sval(block, "id")
	attempt := num(rt, "cycles") + 1
	n := notes
	if n == "" {
		n = "(no notes)"
	}
	resultPath, err := e.writeResult(taskID, blockID+".review-"+fmtNum(attempt)+".md",
		"# Review "+ref+" — attempt "+fmtNum(attempt)+"\n\nVerdict: "+verdict.(string)+"\n\n"+n)
	if err != nil {
		return nil, err
	}
	rt.Set("updatedAt", e.iso())
	s.Set("current", nil)

	out := func(next string, feedbackID string) *jsonx.Object {
		o := jsonx.NewObject()
		o.Set("ref", ref)
		o.Set("verdict", verdict)
		o.Set("cycles", rt.Val("cycles"))
		o.Set("status", rt.Val("status"))
		if v, ok := rt.Get("outcome"); ok && feedbackID == "" {
			o.Set("outcome", v)
		}
		if feedbackID != "" {
			o.Set("feedbackId", feedbackID)
		}
		o.Set("resultPath", resultPath)
		o.Set("next", next)
		return o
	}

	if verdict == "passed" {
		rt.Set("status", "done")
		rt.Set("outcome", "passed")
		deriveStatuses(m, s)
		if err := e.saveState(s); err != nil {
			return nil, err
		}
		return out("alma plan claim", ""), nil
	}

	rt.Set("cycles", attempt)
	if attempt >= maxCycles(block) {
		rt.Set("status", "done")
		rt.Set("outcome", "max_cycles")
		deriveStatuses(m, s)
		if err := e.saveState(s); err != nil {
			return nil, err
		}
		return out("alma plan claim  # review cycle limit reached; gate closed as max_cycles", ""), nil
	}

	fbs, _ := s.Val("feedback").([]any)
	feedbackID := "FB-" + fmtNum(float64(len(fbs)+1))
	fb := jsonx.NewObject()
	fb.Set("id", feedbackID)
	fb.Set("sourceRef", ref)
	fb.Set("content", notes)
	fb.Set("status", "open")
	fb.Set("createdAt", e.iso())
	s.Set("feedback", append(fbs, fb))
	if _, err := e.writeResult(taskID, feedbackID+".md", "# "+feedbackID+" — feedback from "+ref+"\n\n"+notes); err != nil {
		return nil, err
	}
	rt.Set("status", "ready")
	if err := e.saveState(s); err != nil {
		return nil, err
	}
	return out("alma plan claim  # next claim returns the feedback rework item", feedbackID), nil
}

func (e *engine) resolveFeedback(report string) (*jsonx.Object, error) {
	if jsonx.TrimJS(report) == "" {
		return nil, werr("A rework report is required.", 400)
	}
	m, err := e.requireManifest()
	if err != nil {
		return nil, err
	}
	s, err := e.loadState()
	if err != nil {
		return nil, err
	}
	fb := openFeedback(s)
	if fb == nil {
		return nil, werr("No open feedback to resolve.", 404)
	}
	task, _, err := findBlock(m, sval(fb, "sourceRef"))
	if err != nil {
		return nil, err
	}
	id := sval(fb, "id")
	reportPath, err := e.writeResult(sval(task, "id"), id+".resolution.md", report)
	if err != nil {
		return nil, err
	}
	fb.Set("status", "resolved")
	fb.Set("resolvedAt", e.iso())
	if cur := current(s); cur != nil && cur.Val("kind") == "feedback" && cur.Val("id") == id {
		s.Set("current", nil)
	}
	deriveStatuses(m, s)
	if err := e.saveState(s); err != nil {
		return nil, err
	}
	o := jsonx.NewObject()
	o.Set("feedbackId", id)
	o.Set("reviewRef", fb.Val("sourceRef"))
	o.Set("reportPath", reportPath)
	o.Set("next", "alma plan claim  # the review block is ready for re-review")
	return o, nil
}

func (e *engine) setBlocked(ref string, blocked bool, reason *string) (*jsonx.Object, error) {
	m, err := e.requireManifest()
	if err != nil {
		return nil, err
	}
	s, err := e.loadState()
	if err != nil {
		return nil, err
	}
	if _, _, err := findBlock(m, ref); err != nil {
		return nil, err
	}
	rt := blockRuntime(s, ref)
	if blocked {
		if rt.Val("status") == "done" {
			return nil, werr("Block "+ref+" is already done.", 400)
		}
		if reason == nil || jsonx.TrimJS(*reason) == "" {
			return nil, werr("A reason is required to block a block.", 400)
		}
		rt.Set("status", "blocked")
		rt.Set("blockedReason", *reason)
		if cur := current(s); cur != nil && cur.Val("kind") == "block" && cur.Val("id") == ref {
			s.Set("current", nil)
		}
	} else {
		if rt.Val("status") != "blocked" {
			return nil, werr("Block "+ref+" is not blocked.", 400)
		}
		rt.Set("status", "pending")
		rt.Delete("blockedReason") // = undefined: JSON.stringify drops it
	}
	rt.Set("updatedAt", e.iso())
	deriveStatuses(m, s)
	if err := e.saveState(s); err != nil {
		return nil, err
	}
	return e.snapshot()
}

// ---- packets --------------------------------------------------------------

func (e *engine) latestRunReports(taskID string, blockIDs []string, s *jsonx.Object) []string {
	const maxChars = 1600
	blocks, _ := jsonx.AsObject(s.Val("blocks"))
	var out []string
	for _, bid := range blockIDs {
		rt, ok := jsonx.AsObject(blocks.Val(makeRef(taskID, bid)))
		if !ok || num(rt, "runs") == 0 {
			continue
		}
		runs := fmtNum(num(rt, "runs"))
		p := filepath.Join(resultsDir(e.root), taskID, bid+".run-"+runs+".md")
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		content := jsonx.TrimJS(decodeUTF8(b))
		if jsLen(content) > maxChars {
			content = jsSlice(content, maxChars) + "\n…(truncated — read the full report at the path below)"
		}
		out = append(out, "### "+taskID+":"+bid+" (run "+runs+")\n\n"+content+"\n\n_Full report: "+p+"_")
	}
	return out
}

func bullets(items []string) []string {
	out := make([]string, len(items))
	for i, a := range items {
		out[i] = "- " + a
	}
	return out
}

func (e *engine) renderBlockPacket(m, s, task, block *jsonx.Object) string {
	tid, bid := sval(task, "id"), sval(block, "id")
	ref := makeRef(tid, bid)
	rt := blockRuntime(s, ref)
	btype := sval(block, "type")
	var l []string
	l = append(l, "# Work packet — "+ref+": "+sval(block, "title"), "",
		"**Plan:** "+sval(m, "title"), "**Goal:** "+sval(m, "goal"), "",
		"## Task "+tid+": "+sval(task, "title"))
	if d := sval(task, "description"); d != "" {
		l = append(l, "", d)
	}
	if acc := list(task, "acceptance"); len(acc) > 0 {
		l = append(l, "", "### Acceptance criteria", "")
		l = append(l, bullets(acc)...)
	}
	deps := list(block, "deps")
	if len(deps) > 0 {
		l = append(l, "", "### Upstream blocks (all done)", "")
		for _, d := range deps {
			title := ""
			if db := findBlockIn(task, d); db != nil {
				title = sval(db, "title")
			}
			l = append(l, "- "+tid+":"+d+" — "+title)
		}
	}
	l = append(l, "", "## Your "+btype+" block", "", jsonx.TrimJS(sval(block, "instructions")))
	if btype == "review" {
		impl := deps
		if len(impl) == 0 {
			impl = nil
			for _, b := range blocksOf(task) {
				if b.Val("type") == "implementation" {
					impl = append(impl, sval(b, "id"))
				}
			}
		}
		if reports := e.latestRunReports(tid, impl, s); len(reports) > 0 {
			l = append(l, "", "## Implementation reports under review", "", strings.Join(reports, "\n\n"))
		}
		l = append(l, "", "## How to conclude", "",
			"This is review attempt "+fmtNum(num(rt, "cycles")+1)+" of "+fmtNum(maxCycles(block))+".",
			"Judge the work against the acceptance criteria. Do NOT fix anything yourself.",
			"",
			"- Pass:",
			"  `alma plan review "+ref+` --verdict passed --notes "<evidence>"`+"`",
			"- Request changes (be concrete and scoped):",
			"  `alma plan review "+ref+` --verdict needs_changes --notes "<required changes>"`+"`")
	} else {
		l = append(l, "", "## How to conclude", "",
			"When the work is done and verified, write a short report (summary, changed files,",
			"verification performed, remaining risks) and submit it:",
			"",
			"  `alma plan submit "+ref+" --report <report.md>`  (or pipe: `... | alma plan submit "+ref+" --report -`)")
	}
	return strings.Join(l, "\n")
}

func renderFeedbackPacket(m, fb *jsonx.Object) string {
	source := sval(fb, "sourceRef")
	taskID, _, _ := parseRef(source) // claimNext has already found it
	task := findTask(m, taskID)
	l := []string{"# Work packet — " + sval(fb, "id") + ": rework requested by " + source, "",
		"**Plan:** " + sval(m, "title"), "**Goal:** " + sval(m, "goal")}
	if task != nil {
		l = append(l, "", "## Task "+sval(task, "id")+": "+sval(task, "title"))
		if acc := list(task, "acceptance"); len(acc) > 0 {
			l = append(l, "", "### Acceptance criteria", "")
			l = append(l, bullets(acc)...)
		}
	}
	l = append(l, "", "## Review feedback to address", "", jsonx.TrimJS(sval(fb, "content")), "",
		"## How to conclude", "",
		"Address every item above with the smallest scoped change, verify, then submit a rework report:",
		"",
		"  `alma plan resolve --report <report.md>`  (or pipe: `... | alma plan resolve --report -`)",
		"",
		"After that, the review block is automatically re-opened for re-review.")
	return strings.Join(l, "\n")
}

func (e *engine) blockDetail(ref string) (*jsonx.Object, error) {
	m, err := e.requireManifest()
	if err != nil {
		return nil, err
	}
	s, err := e.loadState()
	if err != nil {
		return nil, err
	}
	deriveStatuses(m, s)
	task, block, err := findBlock(m, ref)
	if err != nil {
		return nil, err
	}
	rt := blockRuntime(s, ref)
	dir := filepath.Join(resultsDir(e.root), sval(task, "id"))
	artifacts := []any{}
	if ents, err := os.ReadDir(dir); err == nil {
		for _, ent := range ents {
			if strings.HasPrefix(ent.Name(), sval(block, "id")+".") {
				artifacts = append(artifacts, filepath.Join(dir, ent.Name()))
			}
		}
	}
	o := jsonx.NewObject()
	o.Set("ref", ref)
	o.Set("type", block.Val("type"))
	o.Set("title", block.Val("title"))
	o.Set("instructions", block.Val("instructions"))
	o.Set("status", rt.Val("status"))
	o.Set("runs", rt.Val("runs"))
	o.Set("cycles", rt.Val("cycles"))
	copyIfPresent(o, rt, "outcome", "outcome")
	copyIfPresent(o, rt, "blockedReason", "blockedReason")
	o.Set("deps", orEmpty(block.Val("deps")))
	t := jsonx.NewObject()
	t.Set("id", task.Val("id"))
	t.Set("title", task.Val("title"))
	t.Set("acceptance", orEmpty(task.Val("acceptance")))
	o.Set("task", t)
	o.Set("artifacts", artifacts)
	return o, nil
}

func orEmpty(v any) any {
	if v == nil {
		return []any{}
	}
	return v
}

// HasPlanRoot is findPlanRoot(dir) for the reference search (B84): found
// when a plan manifest is at dir or above; ok=false when Node could resolve
// dir differently (not absolute).
func HasPlanRoot(dir string) (found, ok bool) {
	abs, ok := absDir(dir)
	if !ok {
		return false, false
	}
	_, found = findPlanRoot(abs)
	return found, true
}
