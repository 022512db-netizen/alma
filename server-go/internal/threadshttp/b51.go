package threadshttp

// B51: GET /api/threads/:threadId/agent-crew (server.ts getThreadAgentCrew)
// in Go. databaseService.getAgentCrewTimelineByThreadId is read here (the
// thread's missions, newest update first, their runs and handoffs by
// createdAt, buildAgentMissionSummary), and a harness mission gets
// getHarnessDataByMissionId's sprints, contracts and evaluations. The
// hydration — a run's task prompt and output as inputSummary and
// outputSummary, a handoff's resultSummary from the run it spawned, the
// mission objective from its first prompt — uses summarizeAgentCrewMarkdown
// (src/lib/agentCrew.ts), ported below. The task records live in Node's
// taskManager; they come from go-bridge(b35) op "list" in one call.
//
// Node keeps: a task record Node would throw on (a prompt that is not a
// string, a truthy result that is not one) or whose text holds a lone
// surrogate, a summary cut through a surrogate pair, a row dbrow cannot
// read as Drizzle does.

import (
	"database/sql"
	"log"
	"net/http"
	"strings"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

func registerB51(r *router.Registry, s *Service) {
	r.Handle(http.MethodGet, "/api/threads/:threadId/agent-crew", Group, false, s.agentCrew)
}

var runsTable = &dbrow.Table{Name: "agent_runs", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "missionId", Name: "mission_id", Kind: dbrow.Text, NotNull: true},
	{Key: "taskId", Name: "task_id", Kind: dbrow.Text, NotNull: true},
	{Key: "agentId", Name: "agent_id", Kind: dbrow.Text, NotNull: true},
	{Key: "agentName", Name: "agent_name", Kind: dbrow.Text, NotNull: true},
	{Key: "parentRunId", Name: "parent_run_id", Kind: dbrow.Text},
	{Key: "spawnedByHandoffId", Name: "spawned_by_handoff_id", Kind: dbrow.Text},
	{Key: "executionMode", Name: "execution_mode", Kind: dbrow.Text, NotNull: true},
	{Key: "model", Name: "model", Kind: dbrow.Text},
	{Key: "status", Name: "status", Kind: dbrow.Text, NotNull: true},
	{Key: "inputSummary", Name: "input_summary", Kind: dbrow.Text, NotNull: true},
	{Key: "outputSummary", Name: "output_summary", Kind: dbrow.Text},
	{Key: "harnessRole", Name: "harness_role", Kind: dbrow.Text},
	{Key: "sprintId", Name: "sprint_id", Kind: dbrow.Text},
	{Key: "attemptNumber", Name: "attempt_number", Kind: dbrow.Int},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

var handoffsTable = &dbrow.Table{Name: "agent_handoffs", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "missionId", Name: "mission_id", Kind: dbrow.Text, NotNull: true},
	{Key: "fromRunId", Name: "from_run_id", Kind: dbrow.Text},
	{Key: "toAgentId", Name: "to_agent_id", Kind: dbrow.Text, NotNull: true},
	{Key: "toAgentName", Name: "to_agent_name", Kind: dbrow.Text, NotNull: true},
	{Key: "toRunId", Name: "to_run_id", Kind: dbrow.Text},
	{Key: "status", Name: "status", Kind: dbrow.Text, NotNull: true},
	{Key: "packet", Name: "packet", Kind: dbrow.JSON, NotNull: true},
	{Key: "resultSummary", Name: "result_summary", Kind: dbrow.Text},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

// inList is Drizzle's inArray placeholder list.
func inList(n int) string {
	return `(` + strings.TrimSuffix(strings.Repeat("?, ", n), ", ") + `)`
}

func nonNil(a []any) []any {
	if a == nil {
		return []any{}
	}
	return a
}

func objs(rows []any) []*jsonx.Object {
	out := make([]*jsonx.Object, len(rows))
	for i, v := range rows {
		out[i] = v.(*jsonx.Object)
	}
	return out
}

// crewMission is one mission with its timeline rows.
type crewMission struct {
	m                               *jsonx.Object
	runs, handoffs                  []*jsonx.Object
	sprints, contracts, evaluations []any
	harness                         bool
}

// taskText is a task record's trimmed prompt and output, as the handler
// reads them; ok=false where Node would throw.
type taskText struct{ prompt, output string }

func readTaskTexts(text string) (map[string]taskText, bool) {
	if loneSurrogate.MatchString(text) {
		return nil, false
	}
	v, err := jsonx.Parse([]byte(text))
	if err != nil {
		return nil, false
	}
	all, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make(map[string]taskText, len(all))
	for _, t := range all {
		o, ok := jsonx.AsObject(t)
		if !ok {
			return nil, false
		}
		id, ok := o.Val("id").(string)
		if !ok {
			return nil, false
		}
		var tt taskText
		// task?.prompt?.trim() || ''
		switch p := o.Val("prompt").(type) {
		case nil:
		case string:
			tt.prompt = jsonx.TrimJS(p)
		default:
			return nil, false
		}
		// (task?.result?.result || task?.result?.error || '').trim()
		var res any
		if ro, ok := jsonx.AsObject(o.Val("result")); ok {
			res = ro.Val("result")
			if !jsonx.Truthy(res) {
				res = ro.Val("error")
			}
		} // a primitive or an array has no .result: ''

		if jsonx.Truthy(res) {
			s, ok := res.(string)
			if !ok {
				return nil, false
			}
			tt.output = jsonx.TrimJS(s)
		}
		out[id] = tt
	}
	return out, true
}

func (s *Service) agentCrew(w http.ResponseWriter, r *http.Request, _ []byte, _ bool) error {
	db, err := s.db()
	if err != nil {
		return err
	}
	threadID := router.Param(r, "threadId")
	var missions []*crewMission
	if err := readTx(r.Context(), db, func(tx *sql.Tx) error {
		ms, err := missionsTable.All(tx, `WHERE "thread_id" = ? ORDER BY "updated_at" DESC`, threadID)
		if err != nil || len(ms) == 0 {
			return err
		}
		ids := make([]any, len(ms))
		byID := map[string]*crewMission{}
		for i, m := range objs(ms) {
			cm := &crewMission{m: m}
			missions = append(missions, cm)
			id, _ := m.Val("id").(string)
			ids[i] = id
			byID[id] = cm
		}
		runs, err := runsTable.All(tx, `WHERE "mission_id" IN `+inList(len(ids))+` ORDER BY "created_at" ASC`, ids...)
		if err != nil {
			return err
		}
		for _, run := range objs(runs) {
			id, _ := run.Val("missionId").(string)
			if cm := byID[id]; cm != nil {
				cm.runs = append(cm.runs, run)
			}
		}
		hs, err := handoffsTable.All(tx, `WHERE "mission_id" IN `+inList(len(ids))+` ORDER BY "created_at" ASC`, ids...)
		if err != nil {
			return err
		}
		for _, h := range objs(hs) {
			id, _ := h.Val("missionId").(string)
			if cm := byID[id]; cm != nil {
				cm.handoffs = append(cm.handoffs, h)
			}
		}
		for _, cm := range missions {
			if !jsonx.Truthy(cm.m.Val("harnessMode")) {
				continue
			}
			cm.harness = true
			cm.sprints, cm.contracts, cm.evaluations = []any{}, []any{}, []any{}
			id := cm.m.Val("id")
			sprints, err := sprintsTable.All(tx, `WHERE "mission_id" = ? ORDER BY "sprint_number" ASC`, id)
			if err != nil {
				return err
			}
			if len(sprints) == 0 {
				continue
			}
			cm.sprints = sprints
			sids := make([]any, len(cm.sprints))
			for i, sp := range objs(cm.sprints) {
				sids[i] = sp.Val("id")
			}
			if cm.contracts, err = contractsTable.All(tx, `WHERE "sprint_id" IN `+inList(len(sids))+` ORDER BY "created_at" ASC`, sids...); err != nil {
				return err
			}
			if cm.evaluations, err = evaluationsTable.All(tx, `WHERE "sprint_id" IN `+inList(len(sids))+` ORDER BY "attempt_number" ASC`, sids...); err != nil {
				return err
			}
			cm.contracts, cm.evaluations = nonNil(cm.contracts), nonNil(cm.evaluations)
		}
		return nil
	}); err != nil {
		return err
	}

	tasks := map[string]taskText{}
	for _, cm := range missions {
		if len(cm.runs) == 0 {
			continue
		}
		if s.Tasks == nil {
			return httpx.ErrDefer
		}
		text, err := s.Tasks(r.Context())
		if err != nil {
			return httpx.ErrDefer
		}
		var ok bool
		if tasks, ok = readTaskTexts(text); !ok {
			return httpx.ErrDefer
		}
		break
	}

	out := make([]any, 0, len(missions))
	for _, cm := range missions {
		m, err := hydrateMission(cm, tasks)
		if err != nil {
			return err
		}
		out = append(out, m)
	}
	res := jsonx.NewObject()
	res.Set("missions", out)
	log.Printf("[threads-b51] agent crew of %s in Go (%d missions)", threadID, len(missions))
	httpx.JSON(w, r, 200, res)
	return nil
}

func hydrateMission(cm *crewMission, tasks map[string]taskText) (*jsonx.Object, error) {
	prompts := map[string]string{}
	outputs := map[string]string{}
	runs := make([]any, len(cm.runs))
	hydrated := make([]*jsonx.Object, len(cm.runs))
	primary := ""
	completed, failed, active := 0, 0, 0
	for i, run := range cm.runs {
		switch run.Val("status") {
		case "completed":
			completed++
		case "failed", "cancelled":
			failed++
		case "queued", "running":
			active++
		}
		taskID, _ := run.Val("taskId").(string)
		id, _ := run.Val("id").(string)
		tt := tasks[taskID]
		o := run.Clone()
		if tt.prompt != "" {
			prompts[id] = tt.prompt
			sum, ok := summarizeCrewMarkdown(tt.prompt, 240)
			if !ok {
				return nil, httpx.ErrDefer
			}
			o.Set("inputSummary", sum)
			if primary == "" {
				primary = tt.prompt
			}
		}
		if tt.output != "" {
			outputs[id] = tt.output
			sum, ok := summarizeCrewMarkdown(tt.output, 280)
			if !ok {
				return nil, httpx.ErrDefer
			}
			o.Set("outputSummary", sum)
		}
		runs[i] = o
		hydrated[i] = o
	}
	handoffs := make([]any, len(cm.handoffs))
	for i, h := range cm.handoffs {
		o := h.Clone()
		hid := h.Val("id")
		for _, run := range hydrated {
			if run.Val("spawnedByHandoffId") == hid {
				// matchingRun?.id ? runOutputById.get(matchingRun.id) : ''
				if rid, _ := run.Val("id").(string); rid != "" {
					if res := outputs[rid]; res != "" {
						sum, ok := summarizeCrewMarkdown(res, 280)
						if !ok {
							return nil, httpx.ErrDefer
						}
						o.Set("resultSummary", sum)
					}
				}
				break
			}
		}
		handoffs[i] = o
	}

	m := cm.m.Clone()
	if primary != "" {
		sum, ok := summarizeCrewMarkdown(primary, 480)
		if !ok {
			return nil, httpx.ErrDefer
		}
		m.Set("objective", sum)
	}
	m.Set("runs", runs)
	m.Set("handoffs", handoffs)
	summary := jsonx.NewObject()
	summary.Set("totalRuns", len(cm.runs))
	summary.Set("completedRuns", completed)
	summary.Set("failedRuns", failed)
	summary.Set("activeRuns", active)
	m.Set("summary", summary)
	if cm.harness {
		m.Set("sprints", cm.sprints)
		m.Set("contracts", cm.contracts)
		m.Set("evaluations", cm.evaluations)
	}
	return m, nil
}

// ---- summarizeAgentCrewMarkdown ------------------------------------------

func isJSSpaceUnit(u uint16) bool { return jsonx.IsJSSpace(rune(u)) }

func trimEndUnits(u []uint16) []uint16 {
	for len(u) > 0 && isJSSpaceUnit(u[len(u)-1]) {
		u = u[:len(u)-1]
	}
	return u
}

// summarizeCrewMarkdown is summarizeAgentCrewMarkdown; ok=false when the
// cut would leave half a surrogate pair (Node's JSON would carry a lone
// surrogate escape).
func summarizeCrewMarkdown(value string, max int) (string, bool) {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	lines := strings.Split(value, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	value = strings.Join(lines, "\n")
	var b strings.Builder
	run := 0
	flush := func() {
		if run >= 3 {
			run = 2
		}
		b.WriteString(strings.Repeat("\n", run))
		run = 0
	}
	for _, c := range value {
		if c == '\n' {
			run++
			continue
		}
		flush()
		b.WriteRune(c)
	}
	flush()
	return truncateCrewText(jsonx.TrimJS(b.String()), max)
}

// truncateCrewText is truncateAgentCrewText, in UTF-16 units.
func truncateCrewText(value string, max int) (string, bool) {
	u := utf16.Encode([]rune(value))
	if len(u) <= max {
		return value, true
	}
	end := max - 1
	if end < 0 {
		end = 0
	}
	t := trimEndUnits(u[:end])
	last := -1
	for i := len(t) - 1; i >= 0; i-- {
		if t[i] == '\n' || t[i] == ' ' {
			last = i
			break
		}
	}
	cut := len(t)
	if last >= max*6/10 { // Math.floor(maxLength * 0.6)
		cut = last
	}
	out := trimEndUnits(t[:cut])
	if n := len(out); n > 0 && out[n-1] >= 0xD800 && out[n-1] <= 0xDBFF {
		return "", false
	}
	return string(utf16.Decode(out)) + "…", true
}
