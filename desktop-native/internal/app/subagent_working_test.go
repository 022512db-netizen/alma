package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestAlmaThreadActiveSubagentInStatusInboxGtdAndBusy(t *testing.T) {
	a := New()
	a.sidebarMode = "project"
	a.sbInit()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = []api.Thread{
		{ID: "open", Title: "Open", UpdatedAt: now, Metadata: json.RawMessage(`{"gtdStatus":"inbox"}`)},
		{ID: "t_sub", Title: "Subagent Chat", UpdatedAt: now, Metadata: json.RawMessage(`{"gtdStatus":"inbox"}`)},
		{ID: "t_lead", Title: "Lead Chat", UpdatedAt: now, Metadata: json.RawMessage(`{"gtdStatus":"inbox"}`)},
		{ID: "t_lead_idle", Title: "Idle Lead", UpdatedAt: now, Metadata: json.RawMessage(`{"gtdStatus":"inbox"}`)},
		{ID: "t_todo", Title: "Explicit Todo", UpdatedAt: now, Metadata: json.RawMessage(`{"gtdStatus":"todo"}`)},
	}
	a.current = "open"

	emitSub := func(typ, threadID, subID string) {
		b, _ := json.Marshal(map[string]any{
			"context": map[string]any{
				"threadId":          threadID,
				"subagentMessageId": subID,
				"taskId":            "task-1",
			},
		})
		a.handleEvent(api.Event{Type: typ, Data: b})
	}

	// Main agent is idle (generating == false), background subagent starts on t_sub.
	emitSub("subagent_message_added", "t_sub", "subagent-1-1000")
	if !a.sbBusy("t_sub") {
		t.Fatal("expected sbBusy true while background subagent is running")
	}

	// Project sidebar "Running" ("进行中") lists t_sub even though a.generating["t_sub"] is false.
	rows := a.sbStatusRows()
	if len(rows) != 1 || rows[0].t.ID != "t_sub" || rows[0].kind != sbStRunning {
		t.Fatalf("sbStatusRows = %+v, want t_sub running", rows)
	}

	// Needs you (approval/question) ALWAYS wins over Running.
	a.msgPend = &msgPendState{approvals: []api.ApprovalRequest{{RequestID: "r1", ThreadID: "t_sub"}}}
	rows = a.sbStatusRows()
	if len(rows) != 1 || rows[0].t.ID != "t_sub" || rows[0].kind != sbStNeeds {
		t.Fatalf("needs must win over running, got %+v", rows)
	}
	a.msgPend = nil

	// Time-sorted Inbox sidebar folds t_sub into Working.
	if !a.inboxWorking("t_sub", time.Now()) {
		t.Fatal("expected inboxWorking true while background subagent runs")
	}

	// GTD sidebar surfaces inbox thread t_sub in In Progress, while explicit todo stays todo.
	emitSub("subagent_message_added", "t_todo", "subagent-2-1000")
	a.sidebarMode = "gtd"
	a.sb.gtdOpen["inbox"] = true
	a.sb.gtdOpen["todo"] = true
	a.sbGtdBuild()
	bySec := map[string][]string{}
	for _, it := range a.sb.gtdItems {
		if it.kind == sbGKRow {
			bySec[it.sec] = append(bySec[it.sec], a.threads[it.ti].ID)
		}
	}
	if got := strings.Join(bySec["status-in_progress"], ","); got != "t_sub" {
		t.Fatalf("gtd in_progress = %q, want t_sub", got)
	}
	if got := strings.Join(bySec["status-todo"], ","); got != "t_todo" {
		t.Fatalf("gtd todo = %q, want t_todo", got)
	}

	// Completing the subagent cleanly removes t_sub from Running / Working / In Progress / sbBusy.
	emitSub("subagent_message_completed", "t_sub", "subagent-1-1000")
	emitSub("subagent_message_completed", "t_todo", "subagent-2-1000")
	if a.sbBusy("t_sub") {
		t.Fatal("expected sbBusy false after subagent completed")
	}
	if got := a.sbStatusRows(); len(got) != 0 {
		t.Fatalf("expected empty sbStatusRows after completion, got %+v", got)
	}
	if a.inboxWorking("t_sub", time.Now()) {
		t.Fatal("expected inboxWorking false after completion")
	}

	// Alma Lead thread with working children appears in sbStatusRows Running;
	// an active Lead with 0 working children does NOT.
	h := a.leadHub()
	h.all["alma:t_lead"] = api.LeadSummary{Ref: "alma:t_lead", Active: true, Counts: api.LeadCounts{Working: 1}}
	h.all["alma:t_lead_idle"] = api.LeadSummary{Ref: "alma:t_lead_idle", Active: true, Counts: api.LeadCounts{Working: 0}}
	h.allVer++
	rows = a.sbStatusRows()
	if len(rows) != 1 || rows[0].t.ID != "t_lead" || rows[0].kind != sbStRunning {
		t.Fatalf("lead sbStatusRows = %+v, want only t_lead running", rows)
	}
	if !a.sbBusy("t_lead") || a.sbBusy("t_lead_idle") {
		t.Fatalf("sbBusy lead=%v idleLead=%v", a.sbBusy("t_lead"), a.sbBusy("t_lead_idle"))
	}

	// Connect-time generating_snapshot with subagents marks thread running immediately.
	h.all = map[string]api.LeadSummary{}
	snapData, _ := json.Marshal(map[string]any{"ids": []string{}, "subagents": []string{"t_sub"}})
	a.handleEvent(api.Event{Type: "generating_snapshot", Data: snapData})
	if !a.sbBusy("t_sub") {
		t.Fatal("expected generating_snapshot subagents to mark t_sub busy")
	}
	rows = a.sbStatusRows()
	if len(rows) != 1 || rows[0].t.ID != "t_sub" || rows[0].kind != sbStRunning {
		t.Fatalf("snapshot sbStatusRows = %+v, want t_sub running", rows)
	}
}

func TestHdsSectionsIncludesIdleHerdrLeadWithWorkingChildren(t *testing.T) {
	a := New()
	makeConv := func(tab, pane string, st herdr.AgentStatus, sleeping bool) herdr.Conversation {
		return herdr.Conversation{
			Tab:  herdr.Tab{ID: tab},
			Pane: herdr.Pane{ID: pane, TabID: tab, Agent: "claude", AgentStatus: st, Sleeping: sleeping},
		}
	}

	leadWorking := makeConv("t_lead", "hc:p_lead", herdr.StatusDone, false)
	leadBlocked := makeConv("t_blk", "hc:p_blk", herdr.StatusBlocked, false)
	leadSleeping := makeConv("t_slp", "hc:p_slp", herdr.StatusIdle, true)
	leadDoneKids := makeConv("t_idle", "hc:p_idle", herdr.StatusDone, false)
	normalIdle := makeConv("t_norm", "hc:p_norm", herdr.StatusIdle, false)

	h := a.leadHub()
	// Idle Herdr Lead whose working child is an Alma thread (not a same-host Herdr pane).
	h.all["herdr:hc:p_lead"] = api.LeadSummary{Ref: "herdr:hc:p_lead", Active: true, Counts: api.LeadCounts{Working: 1}}
	h.all["herdr:hc:p_blk"] = api.LeadSummary{Ref: "herdr:hc:p_blk", Active: true, Counts: api.LeadCounts{Working: 1}}
	h.all["herdr:hc:p_slp"] = api.LeadSummary{Ref: "herdr:hc:p_slp", Active: true, Counts: api.LeadCounts{Working: 1}}
	h.all["herdr:hc:p_idle"] = api.LeadSummary{Ref: "herdr:hc:p_idle", Active: true, Counts: api.LeadCounts{Working: 0}}

	shown := []herdr.Conversation{leadWorking, leadBlocked, leadSleeping, leadDoneKids, normalIdle}
	urgent := hdsUrgent(shown)
	wk, st := a.hdsSectionsForHost(herdr.LocalHostID, shown, urgent, "", nil)

	if got := hdsIDs(wk); got != "t_lead " {
		t.Fatalf("working = %q, want %q", got, "t_lead ")
	}
	if got := hdsIDs(st); got != "t_slp t_idle t_norm " {
		t.Fatalf("settled = %q, want %q", got, "t_slp t_idle t_norm ")
	}
	if len(urgent) != 1 || urgent[0].Tab.ID != "t_blk" {
		t.Fatalf("urgent = %+v, want only t_blk", urgent)
	}

	// Remote host Herdr Lead ref (`herdr:<hostID>/<paneID>`).
	remoteLead := makeConv("t_rem", "hc:p_rem", herdr.StatusIdle, false)
	h.refs["herdr:mac2/hc:p_rem"] = &leadRef{
		ref: "herdr:mac2/hc:p_rem",
		links: &api.LeadLinks{
			Ref: "herdr:mac2/hc:p_rem",
			Children: []api.LeadChild{
				{Ref: "alma:child1", State: "starting"},
			},
		},
	}
	wkRem, stRem := a.hdsSectionsForHost("mac2", []herdr.Conversation{remoteLead}, nil, "", nil)
	if fmt.Sprint(hdsIDs(wkRem), "|", hdsIDs(stRem)) != "t_rem |" {
		t.Fatalf("remote lead: working=%q settled=%q", hdsIDs(wkRem), hdsIDs(stRem))
	}

	// Merged sidebar order and collapsed group status also promote the Herdr Lead.
	merged := hdsMergeOrderWithLeads([]herdr.Conversation{leadDoneKids, leadWorking}, map[string]bool{"hc:p_lead": true})
	if len(merged) != 2 || merged[0].Lead.Tab.ID != "t_lead" {
		t.Fatalf("hdsMergeOrderWithLeads should rank active lead ahead of done: got %+v", merged)
	}
	if st := hdsGroupStatusWithLeads([]hdsUnit{{Lead: leadWorking}}, map[string]bool{"hc:p_lead": true}); st != herdr.StatusWorking {
		t.Fatalf("hdsGroupStatusWithLeads want working, got %q", st)
	}
}

func TestActiveSubagentKeepAwakeAndArchiveProtection(t *testing.T) {
	orig := ux22KeepAwake
	defer func() { ux22KeepAwake = orig }()
	held, released := 0, 0
	ux22KeepAwake = func() func() {
		held++
		return func() { released++ }
	}

	wsID := "ws1"
	a := &App{
		generating: map[string]bool{},
		threads: []api.Thread{
			{ID: "t_sub", Title: "Subagent", WorkspaceID: &wsID},
			{ID: "t_idle", Title: "Idle", WorkspaceID: &wsID},
		},
		threadsReady: true,
	}

	a.msgSubOnEvent("subagent_message_added", json.RawMessage(`{"context":{"threadId":"t_sub","subagentMessageId":"s1","parentToolCallId":"tc1"}}`))
	if held != 1 || released != 0 {
		t.Fatalf("expected keep-awake hold while subagent runs, got held=%d released=%d", held, released)
	}
	archivable := a.ux38ProjectThreads(wsID)
	if len(archivable) != 1 || archivable[0] != "t_idle" {
		t.Fatalf("ux38ProjectThreads should skip thread with active subagent, got %v", archivable)
	}

	a.msgSubOnEvent("subagent_message_completed", json.RawMessage(`{"context":{"threadId":"t_sub","subagentMessageId":"s1","parentToolCallId":"tc1"}}`))
	if held != 1 || released != 1 {
		t.Fatalf("expected keep-awake release once subagent completes, got held=%d released=%d", held, released)
	}
	archivable = a.ux38ProjectThreads(wsID)
	if len(archivable) != 2 {
		t.Fatalf("ux38ProjectThreads should include thread once subagent completes, got %v", archivable)
	}
}
