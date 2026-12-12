package threadshttp

// B8: the read routes of electron/server.ts that only read SQLite (plus the
// diff-stats cache upsert):
//
//	GET /api/threads/:id/goal                                getGoalApi
//	GET /api/threads/:id/loop                                getLoopApi
//	GET /api/threads/:threadId/missions/:missionId/harness   getMissionHarnessTimeline
//	GET /api/threads/:threadId/file-writes                   getThreadFileWrites
//	GET /api/threads/:threadId/diff-stats                    getThreadDiffStats
//	GET /api/threads/:threadId/traces                        getThreadTraces
//	GET /api/messages/:messageId/trace                       getMessageTrace
//
// agentTracingService's getters read agent_op_traces/agent_op_trace_steps
// only (its in-memory op state feeds writes, never these reads), and goal
// and loop live in chat_threads.metadata. The writes of goal/loop (which
// start turns and own the loop timer) stay in Node.

import (
	"database/sql"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

func registerB8(r *router.Registry, s *Service) {
	r.Handle(http.MethodGet, "/api/threads/:id/goal", Group, false, s.goal)
	r.Handle(http.MethodGet, "/api/threads/:id/loop", Group, false, s.loop)
	r.Handle(http.MethodGet, "/api/threads/:threadId/missions/:missionId/harness", Group, false, s.harness)
	r.Handle(http.MethodGet, "/api/threads/:threadId/file-writes", Group, false, s.fileWrites)
	r.Handle(http.MethodGet, "/api/threads/:threadId/diff-stats", Group, false, s.diffStats)
	r.Handle(http.MethodGet, "/api/threads/:threadId/traces", Group, false, s.traces)
	r.Handle(http.MethodGet, "/api/messages/:messageId/trace", Group, false, s.trace)
}

// prop is `v.key` for a JSON value: present=false is undefined. Only an
// object has own keys; the keys read here are not on any prototype.
func prop(v any, key string) (any, bool) {
	if o, ok := jsonx.AsObject(v); ok {
		return o.Get(key)
	}
	return nil, false
}

func propVal(v any, key string) any { x, _ := prop(v, key); return x }

// ---- goal / loop ---------------------------------------------------------

func (s *Service) goal(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	return s.metaState(w, r, "goal", "condition", "achievedAt")
}

func (s *Service) loop(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	return s.metaState(w, r, "loop", "prompt", "stoppedAt")
}

// metaState is getGoalApi/getLoopApi: getGoal/getLoop read
// `(getThreadById(id)?.metadata || {})[key]`, kept when it is truthy and its
// `need` property is a string; active is isGoalActive/isLoopActive
// (`!!v && !v[end]`).
func (s *Service) metaState(w http.ResponseWriter, r *http.Request, key, need, end string) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	var th *jsonx.Object
	if err := readTx(r.Context(), db, func(tx dbtx) error {
		th, err = threadsTable.One(tx, `WHERE "id" = ?`, router.Param(r, "id"))
		return err
	}); err != nil {
		return err
	}
	var v any
	if th != nil {
		g := propVal(th.Val("metadata"), key)
		if _, ok := propVal(g, need).(string); ok && jsonx.Truthy(g) {
			v = g
		}
	}
	out := jsonx.NewObject()
	out.Set(key, v)
	out.Set("active", v != nil && !jsonx.Truthy(propVal(v, end)))
	httpx.JSON(w, r, 200, out)
	return nil
}

// ---- harness -------------------------------------------------------------

var missionsTable = &dbrow.Table{Name: "agent_missions", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "threadId", Name: "thread_id", Kind: dbrow.Text, NotNull: true},
	{Key: "rootMessageId", Name: "root_message_id", Kind: dbrow.Text, NotNull: true},
	{Key: "title", Name: "title", Kind: dbrow.Text, NotNull: true},
	{Key: "objective", Name: "objective", Kind: dbrow.Text, NotNull: true},
	{Key: "status", Name: "status", Kind: dbrow.Text, NotNull: true},
	{Key: "sharedSummary", Name: "shared_summary", Kind: dbrow.Text},
	{Key: "harnessMode", Name: "harness_mode", Kind: dbrow.Text},
	{Key: "specArtifactPath", Name: "spec_artifact_path", Kind: dbrow.Text},
	{Key: "maxIterations", Name: "max_iterations", Kind: dbrow.Int},
	{Key: "currentPhase", Name: "current_phase", Kind: dbrow.Text},
	{Key: "currentSprintId", Name: "current_sprint_id", Kind: dbrow.Text},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

var sprintsTable = &dbrow.Table{Name: "mission_sprints", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "missionId", Name: "mission_id", Kind: dbrow.Text, NotNull: true},
	{Key: "sprintNumber", Name: "sprint_number", Kind: dbrow.Int, NotNull: true},
	{Key: "title", Name: "title", Kind: dbrow.Text, NotNull: true},
	{Key: "description", Name: "description", Kind: dbrow.Text, NotNull: true},
	{Key: "agentId", Name: "agent_id", Kind: dbrow.Text},
	{Key: "status", Name: "status", Kind: dbrow.Text, NotNull: true},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

var contractsTable = &dbrow.Table{Name: "sprint_contracts", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "sprintId", Name: "sprint_id", Kind: dbrow.Text, NotNull: true},
	{Key: "version", Name: "version", Kind: dbrow.Int, NotNull: true},
	{Key: "criteria", Name: "criteria", Kind: dbrow.JSON, NotNull: true},
	{Key: "negotiationLog", Name: "negotiation_log", Kind: dbrow.JSON},
	{Key: "status", Name: "status", Kind: dbrow.Text, NotNull: true},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

var evaluationsTable = &dbrow.Table{Name: "sprint_evaluations", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "sprintId", Name: "sprint_id", Kind: dbrow.Text, NotNull: true},
	{Key: "contractId", Name: "contract_id", Kind: dbrow.Text, NotNull: true},
	{Key: "attemptNumber", Name: "attempt_number", Kind: dbrow.Int, NotNull: true},
	{Key: "generatorRunId", Name: "generator_run_id", Kind: dbrow.Text},
	{Key: "evaluatorRunId", Name: "evaluator_run_id", Kind: dbrow.Text},
	{Key: "grades", Name: "grades", Kind: dbrow.JSON, NotNull: true},
	{Key: "overallPassed", Name: "overall_passed", Kind: dbrow.Int, NotNull: true},
	{Key: "feedbackSummary", Name: "feedback_summary", Kind: dbrow.Text},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

// harness is getMissionHarnessTimeline: the mission's harness fields and
// getHarnessDataByMissionId (sprints by sprintNumber, then their contracts
// by createdAt and evaluations by attemptNumber).
func (s *Service) harness(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	missionID := router.Param(r, "missionId")
	var mission *jsonx.Object
	sprints, contracts, evaluations := []any{}, []any{}, []any{}
	if err := readTx(r.Context(), db, func(tx dbtx) error {
		mission, err = missionsTable.One(tx, `WHERE "id" = ?`, missionID)
		if err != nil || mission == nil {
			return err
		}
		sprints, err = sprintsTable.All(tx, `WHERE "mission_id" = ? ORDER BY "sprint_number" ASC`, missionID)
		if err != nil || len(sprints) == 0 {
			return err
		}
		ids := make([]any, len(sprints))
		for i, sp := range sprints {
			ids[i] = sp.(*jsonx.Object).Val("id")
		}
		in := `(` + strings.TrimSuffix(strings.Repeat("?, ", len(ids)), ", ") + `)`
		if contracts, err = contractsTable.All(tx, `WHERE "sprint_id" IN `+in+` ORDER BY "created_at" ASC`, ids...); err != nil {
			return err
		}
		evaluations, err = evaluationsTable.All(tx, `WHERE "sprint_id" IN `+in+` ORDER BY "attempt_number" ASC`, ids...)
		return err
	}); err != nil {
		return err
	}
	if mission == nil {
		httpx.Error(w, r, 404, "Mission not found")
		return nil
	}
	out := jsonx.NewObject()
	out.Set("missionId", mission.Val("id"))
	for _, k := range []string{"harnessMode", "currentPhase", "currentSprintId", "maxIterations", "specArtifactPath", "status"} {
		out.Set(k, mission.Val(k))
	}
	out.Set("sprints", sprints)
	out.Set("contracts", contracts)
	out.Set("evaluations", evaluations)
	httpx.JSON(w, r, 200, out)
	return nil
}

// ---- file-writes / diff-stats -------------------------------------------

// diffToolMessages is getDiffToolMessagesByThreadId (the same SQL). A
// stored message carrying a lone \uD800-\uDFFF escape defers: JSON.parse
// keeps a lone surrogate that jsonx turns into U+FFFD, and these routes
// compare and measure strings. A well-formed pair decodes alike, and an
// escaped backslash before "ud" (a Windows path, a regex in code) is no
// escape at all (G412: the LIKE alone took both for lone surrogates).
func diffToolMessages(tx dbtx, threadID string) ([]any, error) {
	const where = `"thread_id" = ? AND ("message" LIKE '%tool-Edit%' OR "message" LIKE '%tool-Write%')`
	rows, err := tx.Query(`SELECT "message" FROM "chat_messages" WHERE `+where+` AND "message" LIKE '%\ud%'`, threadID)
	if err != nil {
		return nil, err
	}
	lone := false
	for rows.Next() && !lone {
		var msg sql.NullString
		if err := rows.Scan(&msg); err != nil {
			rows.Close()
			return nil, err
		}
		lone = loneSurrogateEscape(msg.String)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if lone {
		return nil, deferWhy("surrogate escape in tool parts")
	}
	return messagesTable.All(tx, `WHERE (`+where+`) ORDER BY "timestamp" ASC`, threadID)
}

// eachToolPart walks `for (const part of message.message.parts)` of every
// row, skipping `!uiMessage || !uiMessage.parts`, and calls fn with each
// object part. A part that is null (`part.state` throws) or a parts value
// that is not iterable defers; a string iterates characters, which have
// no properties.
func eachToolPart(rows []any, fn func(row, part *jsonx.Object) error) error {
	for _, x := range rows {
		row := x.(*jsonx.Object)
		msg := row.Val("message")
		if !jsonx.Truthy(msg) {
			continue
		}
		parts := propVal(msg, "parts")
		if !jsonx.Truthy(parts) {
			continue
		}
		switch ps := parts.(type) {
		case string:
			continue
		case []any:
			for _, p := range ps {
				if p == nil {
					return deferWhy("null tool part")
				}
				if o, ok := jsonx.AsObject(p); ok {
					if err := fn(row, o); err != nil {
						return err
					}
				}
			}
		default:
			return deferWhy("tool parts not an array")
		}
	}
	return nil
}

// editInput is a tool-Edit part's input once the route's condition holds:
// string file_path/old_string/new_string (anything else defers).
func editInput(input any) (filePath, oldS, newS string, ok bool, err error) {
	fp := propVal(input, "file_path")
	o, hasOld := prop(input, "old_string")
	n, hasNew := prop(input, "new_string")
	if !jsonx.Truthy(fp) || !hasOld || !hasNew {
		return "", "", "", false, nil
	}
	fps, ok1 := fp.(string)
	os, ok2 := o.(string)
	ns, ok3 := n.(string)
	if !ok1 || !ok2 || !ok3 {
		return "", "", "", false, deferWhy("edit input not strings")
	}
	return fps, os, ns, true, nil
}

// writeInput is a tool-Write part's input once `file_path && content`
// holds: both strings (anything else defers).
func writeInput(input any) (filePath, content string, ok bool, err error) {
	fp, c := propVal(input, "file_path"), propVal(input, "content")
	if !jsonx.Truthy(fp) || !jsonx.Truthy(c) {
		return "", "", false, nil
	}
	fps, ok1 := fp.(string)
	cs, ok2 := c.(string)
	if !ok1 || !ok2 {
		return "", "", false, deferWhy("write input not strings")
	}
	return fps, cs, true, nil
}

// jsReplaceFirst is String.prototype.replace(string, string): the first
// occurrence, with GetSubstitution's $$, $&, $` and $' (no captures, so
// $n and $< stay literal). Both strings are well-formed, so a UTF-8 match
// is the UTF-16 one.
func jsReplaceFirst(s, pat, rep string) string {
	i := strings.Index(s, pat)
	if i < 0 {
		return s
	}
	var b strings.Builder
	b.WriteString(s[:i])
	for j := 0; j < len(rep); j++ {
		if rep[j] == '$' && j+1 < len(rep) {
			switch rep[j+1] {
			case '$':
				b.WriteByte('$')
				j++
				continue
			case '&':
				b.WriteString(pat)
				j++
				continue
			case '`':
				b.WriteString(s[:i])
				j++
				continue
			case '\'':
				b.WriteString(s[i+len(pat):])
				j++
				continue
			}
		}
		b.WriteByte(rep[j])
	}
	b.WriteString(s[i+len(pat):])
	return b.String()
}

// jsSplitJoin is s.split(sep).join(rep). An empty separator splits into
// UTF-16 code units; one that would cut a surrogate pair returns ok=false
// (the halves would be lone surrogates in later comparisons).
func jsSplitJoin(s, sep, rep string) (string, bool) {
	if sep != "" {
		return strings.ReplaceAll(s, sep, rep), true
	}
	if s == "" {
		return "", true
	}
	var b strings.Builder
	for i, c := range s {
		if c > 0xFFFF {
			return "", false
		}
		if i > 0 {
			b.WriteString(rep)
		}
		b.WriteRune(c)
	}
	return b.String(), true
}

func (s *Service) fileWrites(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	var rows []any
	if err := readTx(r.Context(), db, func(tx dbtx) error {
		rows, err = diffToolMessages(tx, router.Param(r, "threadId"))
		return err
	}); err != nil {
		return err
	}
	changes := []*jsonx.Object{}
	last := map[string]string{}
	err = eachToolPart(rows, func(row, part *jsonx.Object) error {
		typ := part.Val("type")
		st := part.Val("state")
		done := st == "done" || st == "output-available" || st == "input-available"
		input := propVal(part, "input")
		if typ == "tool-Write" && done {
			filePath, content, ok, err := writeInput(input)
			if err != nil {
				return err
			}
			if ok {
				var bytes any = float64(len(content))
				if b := propVal(part.Val("output"), "bytes_written"); b != nil {
					bytes = b
				}
				c := jsonx.NewObject()
				c.Set("type", "write")
				c.Set("filePath", filePath)
				c.Set("content", content)
				c.Set("bytesWritten", bytes)
				if id, has := part.Get("toolCallId"); has {
					c.Set("toolCallId", id)
				}
				c.Set("messageId", row.Val("id"))
				c.Set("timestamp", row.Val("timestamp"))
				if prev, has := last[filePath]; has && prev != content {
					c.Set("previousContent", prev)
				}
				last[filePath] = content
				changes = append(changes, c)
			}
		}
		if typ == "tool-Edit" && done {
			filePath, oldS, newS, ok, err := editInput(input)
			if err != nil {
				return err
			}
			if ok {
				var replaceAll any = false
				if v := propVal(input, "replace_all"); v != nil {
					replaceAll = v
				}
				c := jsonx.NewObject()
				c.Set("type", "edit")
				c.Set("filePath", filePath)
				c.Set("oldString", oldS)
				c.Set("newString", newS)
				c.Set("replaceAll", replaceAll)
				if id, has := part.Get("toolCallId"); has {
					c.Set("toolCallId", id)
				}
				c.Set("messageId", row.Val("id"))
				c.Set("timestamp", row.Val("timestamp"))
				changes = append(changes, c)
				if tracked, has := last[filePath]; has {
					if jsonx.Truthy(replaceAll) {
						next, ok := jsSplitJoin(tracked, oldS, newS)
						if !ok {
							return deferWhy("replace all split")
						}
						last[filePath] = next
					} else {
						last[filePath] = jsReplaceFirst(tracked, oldS, newS)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// fileChanges.sort((a, b) => a.timestamp.localeCompare(b.timestamp)):
	// stable, and byte order for toISOString stamps (V8 calls no
	// comparator for fewer than two elements).
	if len(changes) > 1 {
		for _, c := range changes {
			ts, ok := c.Val("timestamp").(string)
			if !ok || !strictISO.MatchString(ts) {
				return deferWhy("change timestamp not strict ISO")
			}
		}
		sort.SliceStable(changes, func(i, j int) bool {
			return changes[i].Val("timestamp").(string) < changes[j].Val("timestamp").(string)
		})
	}
	list := make([]any, len(changes))
	for i, c := range changes {
		list[i] = c
	}
	out := jsonx.NewObject()
	out.Set("fileWrites", list)
	httpx.JSON(w, r, 200, out)
	return nil
}

var diffCacheTable = &dbrow.Table{Name: "thread_diff_stats_cache", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "threadUpdatedAt", Name: "thread_updated_at", Kind: dbrow.Text, NotNull: true},
	{Key: "additions", Name: "additions", Kind: dbrow.Int, NotNull: true},
	{Key: "deletions", Name: "deletions", Kind: dbrow.Int, NotNull: true},
	{Key: "filesChanged", Name: "files_changed", Kind: dbrow.Int, NotNull: true},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

// utf16Len is String.prototype.length.
func utf16Len(s string) int {
	n := 0
	for _, c := range s {
		n++
		if c > 0xFFFF {
			n++
		}
	}
	return n
}

// countLines is the route's countLines: 0 for "", else split('\n').length.
func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func diffStatsObj(a, d, f any) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set("additions", a)
	o.Set("deletions", d)
	o.Set("filesChanged", f)
	return o
}

// diffStatsCacheVersion is DIFF_STATS_CACHE_VERSION (electron/thread-diff-stats.ts):
// rows cached by the old count carry no suffix and are recomputed.
const diffStatsCacheVersion = "#net"

// diffCacheFresh is `cached && cached.threadUpdatedAt === thread.updatedAt + DIFF_STATS_CACHE_VERSION`.
func diffCacheFresh(cached, th *jsonx.Object) bool {
	if cached == nil {
		return false
	}
	u, ok := th.Val("updatedAt").(string)
	return ok && cached.Val("threadUpdatedAt") == u+diffStatsCacheVersion
}

// lcsMaxCells is LCS_MAX_CELLS: above it the middle of a diff matches lines
// as a multiset.
const lcsMaxCells = 4_000_000

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// lineDiffCounts is lineDiffCounts (thread-diff-stats.ts): the lines a line
// diff of a → b adds and removes, common head and tail trimmed, then the
// longest common subsequence.
func lineDiffCounts(a, b string) (added, removed int) {
	x, y := splitLines(a), splitLines(b)
	s := 0
	for s < len(x) && s < len(y) && x[s] == y[s] {
		s++
	}
	ex, ey := len(x), len(y)
	for ex > s && ey > s && x[ex-1] == y[ey-1] {
		ex--
		ey--
	}
	n, m := ex-s, ey-s
	common := 0
	if n > 0 && m > 0 {
		if n*m <= lcsMaxCells {
			prev, cur := make([]int32, m+1), make([]int32, m+1)
			for i := 1; i <= n; i++ {
				xi := x[s+i-1]
				for j := 1; j <= m; j++ {
					if xi == y[s+j-1] {
						cur[j] = prev[j-1] + 1
					} else {
						cur[j] = max(prev[j], cur[j-1])
					}
				}
				prev, cur = cur, prev
			}
			common = int(prev[m])
		} else {
			left := map[string]int{}
			for _, l := range x[s:ex] {
				left[l]++
			}
			for _, l := range y[s:ey] {
				if left[l] > 0 {
					left[l]--
					common++
				}
			}
		}
	}
	return m - common, n - common
}

// netDiffStats is computeThreadDiffStats (thread-diff-stats.ts): per file,
// a net change. A file the thread wrote whole counts once, by its final
// content (Edits applied as file-writes tracks them); an Edit to any other
// file counts a line diff of old_string and new_string.
func netDiffStats(rows []any) (additions, deletions, files int, err error) {
	changed := map[string]bool{}
	written := map[string]string{}
	err = eachToolPart(rows, func(_, part *jsonx.Object) error {
		typ := part.Val("type")
		st := part.Val("state")
		done := st == "done" || st == "output-available"
		input := propVal(part, "input")
		if typ == "tool-Write" && done {
			filePath, content, ok, err := writeInput(input)
			if err != nil {
				return err
			}
			if ok {
				written[filePath] = content
				changed[filePath] = true
			}
		}
		if typ == "tool-Edit" && done {
			filePath, oldS, newS, ok, err := editInput(input)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			if content, has := written[filePath]; has {
				if jsonx.Truthy(propVal(input, "replace_all")) {
					next, ok := jsSplitJoin(content, oldS, newS)
					if !ok {
						return deferWhy("replace all split")
					}
					written[filePath] = next
				} else {
					written[filePath] = jsReplaceFirst(content, oldS, newS)
				}
			} else {
				a, d := lineDiffCounts(oldS, newS)
				additions += a
				deletions += d
			}
			changed[filePath] = true
		}
		return nil
	})
	for _, content := range written {
		additions += countLines(content)
	}
	return additions, deletions, len(changed), err
}

// diffStats is getThreadDiffStats. The thread, cache row and messages are
// read in one snapshot, so the counts belong to the updatedAt they are
// cached under; the upsert (setThreadDiffStatsCache) is its own BEGIN
// IMMEDIATE transaction, as Node's read-compute-write is not atomic either.
func (s *Service) diffStats(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	threadID := router.Param(r, "threadId")
	var th, cached *jsonx.Object
	var rows []any
	if err := readTx(r.Context(), db, func(tx dbtx) error {
		if th, err = threadsTable.One(tx, `WHERE "id" = ?`, threadID); err != nil || th == nil {
			return err
		}
		if cached, err = diffCacheTable.One(tx, `WHERE "id" = ?`, threadID); err != nil {
			return err
		}
		if diffCacheFresh(cached, th) {
			return nil
		}
		rows, err = diffToolMessages(tx, threadID)
		return err
	}); err != nil {
		return err
	}
	if th == nil {
		httpx.JSON(w, r, 200, diffStatsObj(0.0, 0.0, 0.0))
		return nil
	}
	if diffCacheFresh(cached, th) {
		httpx.JSON(w, r, 200, diffStatsObj(cached.Val("additions"), cached.Val("deletions"), cached.Val("filesChanged")))
		return nil
	}
	updatedAt, ok := th.Val("updatedAt").(string)
	if !ok {
		return deferWhy("updatedAt not a string")
	}
	additions, deletions, nfiles, err := netDiffStats(rows)
	if err != nil {
		return err
	}
	cacheKey := updatedAt + diffStatsCacheVersion
	// setThreadDiffStatsCache.
	if err := writeTx(r.Context(), db, func(tx *sql.Tx) error {
		now := dbrow.Now()
		var one int
		err := tx.QueryRow(`SELECT 1 FROM "thread_diff_stats_cache" WHERE "id" = ?`, threadID).Scan(&one)
		switch {
		case err == sql.ErrNoRows:
			_, err = tx.Exec(`INSERT INTO "thread_diff_stats_cache" ("id", "thread_updated_at", "additions", "deletions", "files_changed", "created_at", "updated_at") VALUES (?, ?, ?, ?, ?, ?, ?)`,
				threadID, cacheKey, additions, deletions, nfiles, now, now)
		case err == nil:
			_, err = tx.Exec(`UPDATE "thread_diff_stats_cache" SET "thread_updated_at" = ?, "additions" = ?, "deletions" = ?, "files_changed" = ?, "updated_at" = ? WHERE "id" = ?`,
				cacheKey, additions, deletions, nfiles, now, threadID)
		}
		return err
	}); err != nil {
		return err
	}
	httpx.JSON(w, r, 200, diffStatsObj(float64(additions), float64(deletions), float64(nfiles)))
	return nil
}

// ---- traces --------------------------------------------------------------

var opTracesTable = &dbrow.Table{Name: "agent_op_traces", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "messageId", Name: "message_id", Kind: dbrow.Text, NotNull: true},
	{Key: "threadId", Name: "thread_id", Kind: dbrow.Text, NotNull: true},
	{Key: "surface", Name: "surface", Kind: dbrow.Text, NotNull: true},
	{Key: "model", Name: "model", Kind: dbrow.Text},
	{Key: "providerId", Name: "provider_id", Kind: dbrow.Text},
	{Key: "status", Name: "status", Kind: dbrow.Text, NotNull: true},
	{Key: "turnEndReason", Name: "turn_end_reason", Kind: dbrow.Text, NotNull: true},
	{Key: "turnEndReasonNormalized", Name: "turn_end_reason_normalized", Kind: dbrow.Text},
	{Key: "turnEndReasonSource", Name: "turn_end_reason_source", Kind: dbrow.Text, NotNull: true},
	{Key: "stepCount", Name: "step_count", Kind: dbrow.Int, NotNull: true},
	{Key: "inputTokens", Name: "input_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "outputTokens", Name: "output_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "cachedInputTokens", Name: "cached_input_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "cacheWriteInputTokens", Name: "cache_write_input_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "reasoningTokens", Name: "reasoning_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "totalTokens", Name: "total_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "contextTokens", Name: "context_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "durationMs", Name: "duration_ms", Kind: dbrow.Int, NotNull: true},
	{Key: "errorName", Name: "error_name", Kind: dbrow.Text},
	{Key: "errorMessage", Name: "error_message", Kind: dbrow.Text},
	{Key: "providerResponseId", Name: "provider_response_id", Kind: dbrow.Text},
	{Key: "metadata", Name: "metadata", Kind: dbrow.JSON},
	{Key: "startedAt", Name: "started_at", Kind: dbrow.Text, NotNull: true},
	{Key: "endedAt", Name: "ended_at", Kind: dbrow.Text},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

var opStepsTable = &dbrow.Table{Name: "agent_op_trace_steps", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "opId", Name: "op_id", Kind: dbrow.Text, NotNull: true},
	{Key: "messageId", Name: "message_id", Kind: dbrow.Text, NotNull: true},
	{Key: "threadId", Name: "thread_id", Kind: dbrow.Text, NotNull: true},
	{Key: "seq", Name: "seq", Kind: dbrow.Int, NotNull: true},
	{Key: "stepNumber", Name: "step_number", Kind: dbrow.Int, NotNull: true},
	{Key: "stepType", Name: "step_type", Kind: dbrow.Text, NotNull: true},
	{Key: "rawFinishReason", Name: "raw_finish_reason", Kind: dbrow.Text},
	{Key: "finishReason", Name: "finish_reason", Kind: dbrow.Text},
	{Key: "inputTokens", Name: "input_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "outputTokens", Name: "output_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "cachedInputTokens", Name: "cached_input_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "cacheWriteInputTokens", Name: "cache_write_input_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "reasoningTokens", Name: "reasoning_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "totalTokens", Name: "total_tokens", Kind: dbrow.Int, NotNull: true},
	{Key: "toolCallCount", Name: "tool_call_count", Kind: dbrow.Int, NotNull: true},
	{Key: "toolNames", Name: "tool_names", Kind: dbrow.JSON},
	{Key: "textPreview", Name: "text_preview", Kind: dbrow.Text},
	{Key: "warnings", Name: "warnings", Kind: dbrow.JSON},
	{Key: "providerResponseId", Name: "provider_response_id", Kind: dbrow.Text},
	{Key: "durationMs", Name: "duration_ms", Kind: dbrow.Int, NotNull: true},
	{Key: "metadata", Name: "metadata", Kind: dbrow.JSON},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
}}

// traces is getThreadTraces: limit = Math.min(Number(q.limit) || 100, 500),
// bound as Drizzle binds it. A non-integer (a REAL SQLite's LIMIT rejects,
// which Node swallows into []) or one past 2^53 defers.
func (s *Service) traces(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	q, ok := query(r)
	if !ok {
		return httpx.ErrDefer
	}
	limit := math.NaN()
	if v, has := q["limit"]; has {
		limit = jsonx.StringToNumber(v)
	}
	if limit == 0 || math.IsNaN(limit) {
		limit = 100
	}
	limit = math.Min(limit, 500)
	if !safeInt(limit) {
		return httpx.ErrDefer
	}
	var rows []any
	if err := readTx(r.Context(), db, func(tx dbtx) error {
		rows, err = opTracesTable.All(tx, `WHERE "thread_id" = ? ORDER BY "started_at" DESC LIMIT ?`, router.Param(r, "threadId"), int64(limit))
		return err
	}); err != nil {
		return err
	}
	out := jsonx.NewObject()
	out.Set("traces", rows)
	httpx.JSON(w, r, 200, out)
	return nil
}

// trace is getMessageTrace (agentTracingService.getOperation, and
// formatTree for ?format=tree).
func (s *Service) trace(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	q, ok := query(r)
	if !ok {
		return httpx.ErrDefer
	}
	id := router.Param(r, "messageId")
	opID := id
	if !strings.HasPrefix(id, "op_") {
		opID = "op_" + id
	}
	var op *jsonx.Object
	var steps []any
	if err := readTx(r.Context(), db, func(tx dbtx) error {
		if op, err = opTracesTable.One(tx, `WHERE "id" = ?`, opID); err != nil {
			return err
		}
		if op == nil {
			if op, err = opTracesTable.One(tx, `WHERE "message_id" = ?`, id); err != nil || op == nil {
				return err
			}
		}
		steps, err = opStepsTable.All(tx, `WHERE "op_id" = ? ORDER BY "seq"`, op.Val("id"))
		return err
	}); err != nil {
		return err
	}
	if q["format"] == "tree" {
		var text string
		if op == nil {
			text = "(no trace for " + id + ")"
		} else if text, ok = formatTree(op, steps); !ok {
			return httpx.ErrDefer
		}
		httpx.Send(w, r, 200, "text/plain; charset=utf-8", []byte(text))
		return nil
	}
	if op == nil {
		httpx.Error(w, r, 404, "No trace for message")
		return nil
	}
	out := jsonx.NewObject()
	out.Set("op", op)
	out.Set("steps", steps)
	httpx.JSON(w, r, 200, out)
	return nil
}

// jsToFixed is Number.prototype.toFixed(digits): the n nearest x·10^f,
// the larger on a tie, of the exact binary value.
func jsToFixed(x float64, f int) string {
	if math.IsNaN(x) {
		return "NaN"
	}
	if math.Abs(x) >= 1e21 || math.IsInf(x, 0) {
		return jsonx.ToString(x)
	}
	sign := ""
	if x < 0 {
		sign = "-"
	}
	x = math.Abs(x)                                // (-0).toFixed is "0.0"
	exact := strconv.FormatFloat(x, 'f', 1100, 64) // every float64 is exact here
	dot := strings.IndexByte(exact, '.')
	digits := []byte(exact[:dot] + exact[dot+1:dot+1+f])
	if exact[dot+1+f] >= '5' {
		i := len(digits) - 1
		for ; i >= 0; i-- {
			if digits[i] == '9' {
				digits[i] = '0'
				continue
			}
			digits[i]++
			break
		}
		if i < 0 {
			digits = append([]byte{'1'}, digits...)
		}
	}
	intLen := len(digits) - f
	s := string(digits[:intLen])
	if f > 0 {
		s += "." + string(digits[intLen:])
	}
	return sign + s
}

// jsRound is Math.round: the nearest integer, ties toward +Infinity.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	fl := math.Floor(x)
	if x-fl >= 0.5 {
		return fl + 1
	}
	return fl
}

// utf16Slice is s.slice(0, n) on UTF-16 code units; a cut surrogate pair
// becomes U+FFFD, as Express's UTF-8 encoding of the lone half does.
func utf16Slice(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s
	}
	return string(utf16.Decode(u[:n]))
}

// collapseJSSpace is s.replace(/\s+/g, ' ').
func collapseJSSpace(s string) string {
	var b strings.Builder
	in := false
	for _, c := range s {
		if jsonx.IsJSSpace(c) {
			if !in {
				b.WriteByte(' ')
			}
			in = true
			continue
		}
		in = false
		b.WriteRune(c)
	}
	return b.String()
}

// formatTree is agentTracingService.formatTree. ok=false for a value whose
// coercion this port does not reproduce (a non-number count, a non-array
// toolNames with a length, a non-string preview).
func formatTree(op *jsonx.Object, steps []any) (string, bool) {
	ok := true
	num := func(o *jsonx.Object, k string) float64 {
		f, isNum := o.Val(k).(float64)
		if !isNum {
			ok = false
		}
		return f
	}
	k := func(n float64) string {
		if n >= 1000 {
			return jsToFixed(n/1000, 1) + "k"
		}
		return jsonx.ToString(n)
	}
	str := jsonx.ToString
	var lines []string
	model := "?"
	if m := op.Val("model"); m != nil {
		model = str(m)
	}
	lines = append(lines, "Agent Operation "+str(op.Val("id"))+" "+model+" "+k2(num(op, "stepCount"))+" steps "+jsToFixed(num(op, "durationMs")/1000, 1)+"s ["+str(op.Val("status"))+"]")
	for i, x := range steps {
		st := x.(*jsonx.Object)
		branch, cont := "├─", "│ "
		if i == len(steps)-1 {
			branch, cont = "└─", "  "
		}
		lines = append(lines, branch+" Step "+k2(num(st, "seq"))+" ["+str(st.Val("stepType"))+"] "+jsToFixed(num(st, "durationMs")/1000, 1)+"s")
		in := num(st, "inputTokens")
		cacheNote := ""
		if in > 0 {
			cacheNote = " cache:" + jsonx.ToString(jsRound(num(st, "cachedInputTokens")/in*100)) + "%"
		}
		lines = append(lines, cont+" ├─ LLM in:"+k(in)+" out:"+k(num(st, "outputTokens"))+" tokens"+cacheNote)
		if tn := st.Val("toolNames"); jsonx.Truthy(tn) {
			switch names := tn.(type) {
			case []any:
				if len(names) > 0 {
					parts := make([]string, len(names))
					for j, n := range names {
						if n != nil {
							parts[j] = str(n)
						}
					}
					lines = append(lines, cont+" ├─ → "+k2(num(st, "toolCallCount"))+" tool_calls: ["+strings.Join(parts, ", ")+"]")
				}
			case string:
				return "", false // "...".join is not a function
			}
		}
		reason := ""
		if rf := st.Val("rawFinishReason"); jsonx.Truthy(rf) {
			reason = " (" + str(rf) + ")"
		}
		if tp := st.Val("textPreview"); jsonx.Truthy(tp) {
			s, isStr := tp.(string)
			if !isStr {
				return "", false
			}
			lines = append(lines, cont+" └─ Output "+utf16Slice(collapseJSSpace(s), 80)+reason)
		} else if reason != "" {
			lines = append(lines, cont+" └─"+reason)
		}
	}
	errNote := ""
	if em := op.Val("errorMessage"); jsonx.Truthy(em) {
		s, isStr := em.(string)
		if !isStr {
			return "", false
		}
		errNote = ` error="` + utf16Slice(s, 120) + `"`
	}
	lines = append(lines, "   done turnEndReason="+str(op.Val("turnEndReason"))+" ("+str(op.Val("turnEndReasonSource"))+") tokens="+k(num(op, "totalTokens"))+" ctx="+k(num(op, "contextTokens"))+errNote)
	if !ok {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}

// k2 is a template literal's String(n) for a number.
func k2(n float64) string { return jsonx.ToString(n) }
