package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/i18n"
)

func makeCrewHandoff(id, fromRun, toAgentID, toAgentName, toRun, status, goal, deliverable, writeBack, result, createdAt string) api.CVCrewHandoff {
	h := api.CVCrewHandoff{
		ID:            id,
		FromRunID:     fromRun,
		ToAgentID:     toAgentID,
		ToAgentName:   toAgentName,
		ToRunID:       toRun,
		Status:        status,
		ResultSummary: result,
		CreatedAt:     createdAt,
	}
	h.Packet.Goal = goal
	h.Packet.Deliverable = deliverable
	h.Packet.WriteBack = writeBack
	return h
}

func TestCVCrewPairingDeduplication(t *testing.T) {
	i18n.SetLanguage("en")
	sharedOutcome := "Conclusion: fork expoli/arcmd-plugins instead of creating a new repo."
	m := &api.CVCrewMission{
		ID:     "m-1",
		Title:  "Verify plugin mechanism",
		Status: "failed",
		Handoffs: []api.CVCrewHandoff{
			makeCrewHandoff("h-1", "", "researcher", "Researcher", "r-1", "completed",
				"Clarify plugin protocol and install pipeline",
				"Plugin protocol notes with code evidence", "summary", sharedOutcome,
				"2026-12-12T10:09:00Z"),
			// Fallback pairing case: neither toRunId nor spawnedByHandoffId set.
			makeCrewHandoff("h-2", "", "developer", "Developer", "", "failed",
				"Build installable fork host",
				"Local commits and Linux binary", "patch", "Tool results are missing for call8d83",
				"2026-12-12T10:15:00Z"),
		},
		Runs: []api.CVCrewRun{
			{
				ID: "r-1", TaskID: "task-1", AgentID: "researcher", AgentName: "Researcher",
				SpawnedByHandoffID: "h-1", ExecutionMode: "general-purpose", Status: "completed",
				InputSummary:  "Read-only audit of ArcMD plugin install flow in /home/lab-worker/Github/arcmd-fork",
				OutputSummary: sharedOutcome, CreatedAt: "2026-12-12T10:09:02Z",
			},
			{
				ID: "r-2", TaskID: "task-2", AgentID: "developer", AgentName: "Developer",
				ExecutionMode: "coder", Status: "failed",
				InputSummary:  "Build installable fork host", // identical to h-2 goal -> should not duplicate into inputDetail
				OutputSummary: "Tool results are missing for call8d83", CreatedAt: "2026-12-12T10:15:04Z",
			},
		},
		Summary: api.CVCrewSummary{TotalRuns: 2, CompletedRuns: 1, FailedRuns: 1},
	}

	rows := cvCrewBuildTree(m)
	if len(rows) != 2 {
		t.Fatalf("expected 2 unified paired rows (zero duplication), got %d: %+v", len(rows), rows)
	}
	r0 := rows[0]
	if r0.kind != cvCrewNodePaired || r0.agentName != "Researcher" || r0.fromLabel != "Lead" {
		t.Fatalf("row 0 unexpected: kind=%v from=%q agent=%q", r0.kind, r0.fromLabel, r0.agentName)
	}
	if r0.goal != "Clarify plugin protocol and install pipeline" {
		t.Fatalf("row 0 goal = %q", r0.goal)
	}
	if r0.outcome != sharedOutcome {
		t.Fatalf("row 0 outcome = %q", r0.outcome)
	}
	if r0.inputDetail == "" || !strings.Contains(r0.inputDetail, "arcmd-fork") {
		t.Fatalf("row 0 distinct run input should be kept in inputDetail for expanded view, got %q", r0.inputDetail)
	}
	if r0.writeBack != "summary" || r0.mode != "General purpose" {
		t.Fatalf("row 0 meta = mode:%q writeBack:%q", r0.mode, r0.writeBack)
	}

	r1 := rows[1]
	if r1.kind != cvCrewNodePaired || r1.handoff == nil || r1.handoff.ID != "h-2" || r1.run == nil || r1.run.ID != "r-2" {
		t.Fatalf("fallback heuristic should pair h-2 with r-2, got kind=%v h=%v r=%v", r1.kind, r1.handoff, r1.run)
	}
	if r1.inputDetail != "" {
		t.Fatalf("identical run input and handoff goal must not duplicate into inputDetail, got %q", r1.inputDetail)
	}
}

func TestCVCrewTreeHierarchyAndConnectors(t *testing.T) {
	i18n.SetLanguage("en")
	// Topology:
	// Lead -> Researcher (r-1)
	//   ├── Frontend (r-2) -> CSS (r-4, unhanded child run)
	//   ├── Backend (r-3) -> Standalone Handoff (h-feedback, no run)
	// Lead -> Docs (r-5, parallel root sibling)
	// Orphan (r-orphan, missing parentRunId "r-missing" -> promoted to root)
	m := &api.CVCrewMission{
		ID:     "m-tree",
		Title:  "Full tree test",
		Status: "running",
		Handoffs: []api.CVCrewHandoff{
			makeCrewHandoff("h-1", "", "researcher", "Researcher", "r-1", "completed", "Audit spec", "", "summary", "Spec audited", "2026-10-28T09:00:00Z"),
			makeCrewHandoff("h-2", "r-1", "frontend", "Frontend", "r-2", "completed", "Build UI", "", "patch", "UI built", "2026-10-28T09:01:00Z"),
			makeCrewHandoff("h-3", "r-1", "backend", "Backend", "r-3", "running", "Build API", "", "patch", "", "2026-10-28T09:02:00Z"),
			makeCrewHandoff("h-feedback", "r-3", "reviewer", "Reviewer", "", "created", "Review API schema", "Sign-off checklist", "decision", "", "2026-10-28T09:03:00Z"),
			makeCrewHandoff("h-5", "", "docs", "Docs", "r-5", "completed", "Write docs", "", "artifact", "Docs written", "2026-10-28T09:04:00Z"),
		},
		Runs: []api.CVCrewRun{
			{ID: "r-1", TaskID: "t-1", AgentName: "Researcher", SpawnedByHandoffID: "h-1", Status: "completed", CreatedAt: "2026-10-28T09:00:01Z"},
			{ID: "r-2", TaskID: "t-2", AgentName: "Frontend", ParentRunID: "r-1", SpawnedByHandoffID: "h-2", Status: "completed", CreatedAt: "2026-10-28T09:01:01Z"},
			{ID: "r-3", TaskID: "t-3", AgentName: "Backend", ParentRunID: "r-1", SpawnedByHandoffID: "h-3", Status: "running", CreatedAt: "2026-10-28T09:02:01Z"},
			{ID: "r-4", TaskID: "t-4", AgentName: "CSS", ParentRunID: "r-2", Status: "completed", InputSummary: "Polish tokens", CreatedAt: "2026-10-28T09:01:30Z"},
			{ID: "r-5", TaskID: "t-5", AgentName: "Docs", SpawnedByHandoffID: "h-5", Status: "completed", CreatedAt: "2026-10-28T09:04:01Z"},
			{ID: "r-orphan", TaskID: "t-6", AgentName: "Orphan", ParentRunID: "r-missing", Status: "queued", InputSummary: "Fallback task", CreatedAt: "2026-10-28T09:05:00Z"},
		},
	}

	rows := cvCrewBuildTree(m)
	wantOrder := []struct {
		name         string
		kind         cvCrewNodeKind
		depth        int
		from         string
		hasChildRail bool
		railContinue bool
		guides       []bool
	}{
		{"Researcher", cvCrewNodePaired, 0, "Lead", true, false, nil},
		{"Frontend", cvCrewNodePaired, 1, "Researcher", true, true, nil},
		{"CSS", cvCrewNodeRun, 2, "Frontend", false, false, []bool{true}},
		{"Backend", cvCrewNodePaired, 1, "Researcher", true, false, nil},
		{"Reviewer", cvCrewNodeHandoff, 2, "Backend", false, false, []bool{false}},
		{"Docs", cvCrewNodePaired, 0, "Lead", false, false, nil},
		{"Orphan", cvCrewNodeRun, 0, "", false, false, nil},
	}
	if len(rows) != len(wantOrder) {
		t.Fatalf("got %d rows, want %d", len(rows), len(wantOrder))
	}
	for i, w := range wantOrder {
		got := rows[i]
		if got.agentName != w.name || got.kind != w.kind || got.depth != w.depth || got.fromLabel != w.from {
			t.Errorf("row %d (%s): got name=%q kind=%v depth=%d from=%q; want name=%q kind=%v depth=%d from=%q",
				i, w.name, got.agentName, got.kind, got.depth, got.fromLabel, w.name, w.kind, w.depth, w.from)
		}
		if got.hasChildRail != w.hasChildRail || got.railContinue != w.railContinue {
			t.Errorf("row %d (%s): rails got child=%v cont=%v; want child=%v cont=%v",
				i, w.name, got.hasChildRail, got.railContinue, w.hasChildRail, w.railContinue)
		}
		if len(got.guides) != len(w.guides) {
			t.Errorf("row %d (%s): guides len=%d (%v), want %d (%v)", i, w.name, len(got.guides), got.guides, len(w.guides), w.guides)
			continue
		}
		for k := range w.guides {
			if got.guides[k] != w.guides[k] {
				t.Errorf("row %d (%s): guides[%d]=%v, want %v", i, w.name, k, got.guides[k], w.guides[k])
			}
		}
	}
}

func TestCVCrewCycleAndDeepIndentClamping(t *testing.T) {
	i18n.SetLanguage("en")
	// 1. Cycle protection: r1 <-> r2 and self-cycle r3 -> r3.
	cyc := &api.CVCrewMission{
		ID: "m-cyc",
		Runs: []api.CVCrewRun{
			{ID: "r1", AgentName: "A", ParentRunID: "r2", Status: "completed", CreatedAt: "2026-10-28T09:00:00Z"},
			{ID: "r2", AgentName: "B", ParentRunID: "r1", Status: "completed", CreatedAt: "2026-10-28T09:01:00Z"},
			{ID: "r3", AgentName: "Self", ParentRunID: "r3", Status: "failed", CreatedAt: "2026-10-28T09:02:00Z"},
		},
	}
	cycRows := cvCrewBuildTree(cyc)
	if len(cycRows) != 3 {
		t.Fatalf("cycle mission lost nodes: got %d, want 3", len(cycRows))
	}

	// 2. Deep nesting (depth 0..6) plus sibling at depth 4 to test clamped rail continuity.
	deep := &api.CVCrewMission{
		ID: "m-deep",
		Runs: []api.CVCrewRun{
			{ID: "d0", AgentName: "D0", Status: "completed", CreatedAt: "2026-10-28T09:00:00Z"},
			{ID: "d1", AgentName: "D1", ParentRunID: "d0", Status: "completed", CreatedAt: "2026-10-28T09:01:00Z"},
			{ID: "d2", AgentName: "D2", ParentRunID: "d1", Status: "completed", CreatedAt: "2026-10-28T09:02:00Z"},
			{ID: "d3", AgentName: "D3", ParentRunID: "d2", Status: "completed", CreatedAt: "2026-10-28T09:03:00Z"},
			{ID: "d4a", AgentName: "D4a", ParentRunID: "d3", Status: "completed", CreatedAt: "2026-10-28T09:04:00Z"},
			{ID: "d5", AgentName: "D5", ParentRunID: "d4a", Status: "completed", CreatedAt: "2026-10-28T09:05:00Z"},
			{ID: "d6", AgentName: "D6", ParentRunID: "d5", Status: "running", CreatedAt: "2026-10-28T09:06:00Z"},
			{ID: "d4b", AgentName: "D4b", ParentRunID: "d3", Status: "queued", CreatedAt: "2026-10-28T09:07:00Z"},
		},
	}
	rows := cvCrewBuildTree(deep)
	if len(rows) != 8 {
		t.Fatalf("deep tree len = %d, want 8", len(rows))
	}
	// D4a (idx 4): depth=4, visualDepth=4, hasChildRail=false, railContinue=true (has D5 and D4b below).
	if rows[4].visualDepth != cvCrewMaxIndent || rows[4].depthBadge != "" || rows[4].hasChildRail || !rows[4].railContinue {
		t.Fatalf("D4a unexpected: %+v", rows[4])
	}
	// D5 (idx 5): depth=5, visualDepth=4, depthBadge="L5", railContinue=true (has D6 + ancestor D4b below).
	if rows[5].depth != 5 || rows[5].visualDepth != cvCrewMaxIndent || rows[5].depthBadge != "L5" || !rows[5].railContinue {
		t.Fatalf("D5 unexpected: %+v", rows[5])
	}
	// D6 (idx 6): depth=6, visualDepth=4, depthBadge="L6", railContinue=true (ancestor D4a still has sibling D4b below!).
	if rows[6].depth != 6 || rows[6].visualDepth != cvCrewMaxIndent || rows[6].depthBadge != "L6" || !rows[6].railContinue {
		t.Fatalf("D6 unexpected: %+v", rows[6])
	}
	// D4b (idx 7): depth=4, visualDepth=4, isLast=true, no children -> railContinue=false!
	if rows[7].agentName != "D4b" || rows[7].railContinue {
		t.Fatalf("D4b unexpected: %+v", rows[7])
	}
}

func TestCVCrewFlowStrip(t *testing.T) {
	i18n.SetLanguage("en")
	m := &api.CVCrewMission{
		ID: "m-flow",
		Handoffs: []api.CVCrewHandoff{
			makeCrewHandoff("h1", "", "r", "Researcher", "r1", "completed", "G1", "", "summary", "", "2026-10-28T09:00:00Z"),
			makeCrewHandoff("h2", "r1", "d", "Designer", "r2", "completed", "G2", "", "artifact", "", "2026-10-28T09:01:00Z"),
			makeCrewHandoff("h3", "r1", "e", "Engineer", "r3", "failed", "G3", "", "patch", "", "2026-10-28T09:02:00Z"),
		},
		Runs: []api.CVCrewRun{
			{ID: "r1", AgentName: "Researcher", SpawnedByHandoffID: "h1", Status: "completed", CreatedAt: "2026-10-28T09:00:01Z"},
			{ID: "r2", AgentName: "Designer", ParentRunID: "r1", SpawnedByHandoffID: "h2", Status: "completed", CreatedAt: "2026-10-28T09:01:01Z"},
			{ID: "r3", AgentName: "Engineer", ParentRunID: "r1", SpawnedByHandoffID: "h3", Status: "failed", CreatedAt: "2026-10-28T09:02:01Z"},
		},
	}
	rows := cvCrewBuildTree(m)
	fromLead, chips, more := cvCrewBuildFlow(rows)
	if !fromLead || more != 0 || len(chips) != 3 {
		t.Fatalf("flow = fromLead:%v chips:%d more:%d", fromLead, len(chips), more)
	}
	// Lead -> Researcher (arrow=true) -> Designer (child of Researcher, arrow=true) · Engineer (sibling of Designer, arrow=false)
	if !chips[0].arrow || !chips[1].arrow || chips[2].arrow {
		t.Fatalf("flow arrows = [%v, %v, %v], want [true, true, false]", chips[0].arrow, chips[1].arrow, chips[2].arrow)
	}
}

func TestCVCrewSmartMissionFolding(t *testing.T) {
	i18n.SetLanguage("en")

	// Single completed mission stays expanded by default.
	single := cvCrewPrepare(&api.CVCrewTimeline{
		Missions: []api.CVCrewMission{
			{ID: "m-only", Title: "Only mission", Status: "completed", UpdatedAt: "2026-10-28T09:00:00Z"},
		},
	})
	if !single.missions[0].defaultOpen {
		t.Fatal("single completed mission should default to expanded")
	}

	// Multi-mission: latest + any active/running stay expanded; older completed/failed collapse.
	multi := cvCrewPrepare(&api.CVCrewTimeline{
		Missions: []api.CVCrewMission{
			{ID: "m-latest", Title: "Latest failed", Status: "failed", UpdatedAt: "2026-12-12T18:20:00Z"},
			{ID: "m-old-done", Title: "Older done", Status: "completed", UpdatedAt: "2026-12-12T17:00:00Z"},
			{ID: "m-old-active", Title: "Still running", Status: "running", UpdatedAt: "2026-12-12T16:00:00Z", Summary: api.CVCrewSummary{ActiveRuns: 1}},
			{ID: "m-old-failed", Title: "Older failed", Status: "failed", UpdatedAt: "2026-12-12T15:00:00Z"},
		},
	})
	wantOpen := []bool{true, false, true, false}
	for i, want := range wantOpen {
		if got := multi.missions[i].defaultOpen; got != want {
			t.Errorf("mission %d (%s): defaultOpen=%v, want %v", i, multi.missions[i].m.ID, got, want)
		}
	}

	// Explicit toggle overrides default.
	a := New()
	if !a.cvCrewMissionOpen(&multi.missions[0]) || a.cvCrewMissionOpen(&multi.missions[1]) {
		t.Fatal("initial mission open state mismatch")
	}
	a.cvCrewToggleMission(&multi.missions[1])
	if !a.cvCrewMissionOpen(&multi.missions[1]) {
		t.Fatal("toggling collapsed mission should expand it")
	}
	a.cvCrewToggleMission(&multi.missions[0])
	if a.cvCrewMissionOpen(&multi.missions[0]) {
		t.Fatal("toggling expanded mission should collapse it")
	}
}

func sampleCrewTimelineZH() *api.CVCrewTimeline {
	return &api.CVCrewTimeline{
		Missions: []api.CVCrewMission{
			{
				ID:            "m-zh-1",
				ThreadID:      "th-crew",
				RootMessageID: "msg-root",
				Title:         "核实社区插件接入机制",
				Objective:     "只读核查 ArcMD 社区插件的安装、目录源、更新机制及最小发布方式，并完成 fork 宿主改造与验证。",
				Status:        "failed",
				CreatedAt:     "2026-12-12T10:08:00.000Z",
				UpdatedAt:     "2026-12-12T10:20:00.000Z",
				Summary:       api.CVCrewSummary{TotalRuns: 4, CompletedRuns: 2, FailedRuns: 1, ActiveRuns: 1},
				Handoffs: []api.CVCrewHandoff{
					makeCrewHandoff("hz-1", "", "researcher", "Researcher", "rz-1", "completed",
						"明确现有社区插件协议及可行发布安装链路",
						"带代码依据的社区插件接入和独立仓库发布建议", "summary",
						"结论 用既有的 expoli/arcmd-plugins fork 落地最合适，不需要新建独立仓。宿主只有一个目录源，fork 的 catalog 能同时承载 publisher 和 cloud-sync。",
						"2026-12-12T10:09:00.000Z"),
					makeCrewHandoff("hz-2", "rz-1", "developer", "Developer", "rz-2", "failed",
						"产出可安装日常使用的 0.8.4 fork 宿主，含发布协议和持久化社区目录设置",
						"本地提交、测试证据、Linux fork 二进制、使用说明", "patch",
						"Tool results are missing for tool calls call8d837afa9151435590251b16, calld615426850be46b2b9a877a1.",
						"2026-12-12T10:15:00.000Z"),
					makeCrewHandoff("hz-3", "rz-1", "reviewer", "Reviewer", "rz-3", "completed",
						"核验目录源持久化策略与向后兼容性",
						"兼容性核查清单与边界风险说明", "decision",
						"配置 schema 保持向后兼容，缺失字段默认回落到官方目录源。",
						"2026-12-12T10:16:00.000Z"),
					makeCrewHandoff("hz-4", "rz-3", "tester", "QA Tester", "rz-4", "accepted",
						"在干净 Linux 环境中回归测试插件安装与升级",
						"端到端测试日志与安装包校验结果", "artifact", "",
						"2026-12-12T10:18:00.000Z"),
				},
				Runs: []api.CVCrewRun{
					{
						ID: "rz-1", MissionID: "m-zh-1", TaskID: "task-rz-1", AgentID: "researcher", AgentName: "Researcher",
						SpawnedByHandoffID: "hz-1", ExecutionMode: "general-purpose", Model: "claude-sonnet-4",
						Status:        "completed",
						InputSummary:  "只读核查 ArcMD 社区插件的安装、目录源、更新机制及最小发布方式。工作区 /home/lab-worker/Github/arcmd-fork",
						OutputSummary: "结论 用既有的 expoli/arcmd-plugins fork 落地最合适，不需要新建独立仓。宿主只有一个目录源，fork 的 catalog 能同时承载 publisher 和 cloud-sync。",
						CreatedAt:     "2026-12-12T10:09:01.000Z",
					},
					{
						ID: "rz-2", MissionID: "m-zh-1", TaskID: "task-rz-2", AgentID: "developer", AgentName: "Developer",
						ParentRunID: "rz-1", SpawnedByHandoffID: "hz-2", ExecutionMode: "coder",
						Status:        "failed",
						InputSummary:  "完成宿主改动接入自己的 fork，并补可保存的社区插件源设置。只在 /home/lab-worker/Github/arcmd-fork/.worktree 操作。",
						OutputSummary: "Tool results are missing for tool calls call8d837afa9151435590251b16, calld615426850be46b2b9a877a1.",
						CreatedAt:     "2026-12-12T10:15:01.000Z",
					},
					{
						ID: "rz-3", MissionID: "m-zh-1", TaskID: "task-rz-3", AgentID: "reviewer", AgentName: "Reviewer",
						ParentRunID: "rz-1", SpawnedByHandoffID: "hz-3", ExecutionMode: "general-purpose",
						Status:        "completed",
						InputSummary:  "检查社区目录源设置的序列化格式与旧配置迁移逻辑。",
						OutputSummary: "配置 schema 保持向后兼容，缺失字段默认回落到官方目录源。",
						CreatedAt:     "2026-12-12T10:16:01.000Z",
					},
					{
						ID: "rz-4", MissionID: "m-zh-1", TaskID: "task-rz-4", AgentID: "tester", AgentName: "QA Tester",
						ParentRunID: "rz-3", SpawnedByHandoffID: "hz-4", ExecutionMode: "background",
						Status:       "running",
						InputSummary: "执行插件安装、切换自定义目录源、热更新三项回归用例。",
						CreatedAt:    "2026-12-12T10:18:01.000Z",
					},
				},
			},
			{
				ID:            "m-zh-2",
				ThreadID:      "th-crew",
				RootMessageID: "msg-root",
				Title:         "整理历史发布日志与镜像源",
				Objective:     "梳理旧版插件仓库的发布日志。",
				Status:        "completed",
				CreatedAt:     "2026-12-11T08:00:00.000Z",
				UpdatedAt:     "2026-12-11T08:30:00.000Z",
				Summary:       api.CVCrewSummary{TotalRuns: 2, CompletedRuns: 2},
				Handoffs: []api.CVCrewHandoff{
					makeCrewHandoff("hz-old-1", "", "researcher", "Researcher", "rz-old-1", "completed",
						"拉取近 6 个月 release 记录", "Markdown 摘要", "summary", "已完成 12 个版本日志归档。", "2026-12-11T08:01:00.000Z"),
					makeCrewHandoff("hz-old-2", "", "writer", "Writer", "rz-old-2", "completed",
						"汇总迁移指南", "迁移文档", "artifact", "已生成 MIGRATION.md。", "2026-12-11T08:15:00.000Z"),
				},
				Runs: []api.CVCrewRun{
					{ID: "rz-old-1", MissionID: "m-zh-2", TaskID: "t-old-1", AgentName: "Researcher", SpawnedByHandoffID: "hz-old-1", ExecutionMode: "general-purpose", Status: "completed", OutputSummary: "已完成 12 个版本日志归档。", CreatedAt: "2026-12-11T08:01:02Z"},
					{ID: "rz-old-2", MissionID: "m-zh-2", TaskID: "t-old-2", AgentName: "Writer", SpawnedByHandoffID: "hz-old-2", ExecutionMode: "general-purpose", Status: "completed", OutputSummary: "已生成 MIGRATION.md。", CreatedAt: "2026-12-11T08:15:02Z"},
				},
			},
		},
	}
}

func TestCVCrewRenderAndInteraction(t *testing.T) {
	prevLang := i18n.Language()
	prevStill := cvCrewSpinStill
	cvCrewSpinStill = true
	t.Cleanup(func() {
		i18n.SetLanguage(prevLang)
		cvCrewSpinStill = prevStill
	})

	i18n.SetLanguage("zh")
	tl := sampleCrewTimelineZH()

	a := New()
	a.current = "th-crew"
	a.crew.thread = "th-crew"
	a.crew.open = true
	a.crew.widthLoaded = true
	a.crew.width = cvCrewDefW
	a.crew.cache = map[string]*cvCrewData{"th-crew": cvCrewPrepare(tl)}
	a.crew.fetchedAt = map[string]time.Time{"th-crew": time.Now()}
	a.states["th-crew"] = &threadState{
		id: "th-crew",
		data: &api.ThreadWithMessages{
			Thread: api.Thread{ID: "th-crew", Title: "Crew test"},
			Messages: []api.Message{
				{ID: "msg-root", ThreadID: "th-crew", Message: api.UIMessage{Role: "assistant"}},
			},
		},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		p := a.palette(c)
		ui.Box(c).Fill().Background(p.Background).Children(func() {
			a.cvCrewPill(c, p)
		})
	}, 720, 860)
	tt.SetScale(2)
	tt.SetDark(true)

	stepFrames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	stepFrames(40)

	// Verify ZERO duplicated conclusion text in rendered UI texts!
	errMatches := 0
	conclMatches := 0
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "call8d837afa9151435590251b16") {
			errMatches++
		}
		if strings.Contains(txt, "expoli/arcmd-plugins fork") {
			conclMatches++
		}
	}
	if errMatches != 1 {
		t.Fatalf("expected failed error text exactly once (deduplicated), got %d occurrences", errMatches)
	}
	if conclMatches != 1 {
		t.Fatalf("expected researcher conclusion text exactly once (deduplicated), got %d occurrences", conclMatches)
	}

	// Older completed mission (m-zh-2) starts collapsed: its title & flow show, its inner node goal is hidden.
	if _, ok := tt.Find("整理历史发布日志与镜像源"); !ok {
		t.Fatal("collapsed older mission header not rendered")
	}
	if _, ok := tt.Find("拉取近 6 个月 release 记录"); ok {
		t.Fatal("collapsed older mission body should be hidden by default")
	}

	if dir := os.Getenv("ALMA_CREW_SHOTS"); dir != "" {
		saveShot := func(name string) {
			var b bytes.Buffer
			_ = png.Encode(&b, tt.Image())
			_ = os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644)
		}
		saveShot("crew-dark-zh-default.png")

		// Expand first node details and capture.
		a.cvCrewToggleNode("r:rz-1")
		stepFrames(30)
		saveShot("crew-dark-zh-expanded-node.png")
		a.cvCrewToggleNode("r:rz-1")
		stepFrames(30)

		// Light mode at default width.
		tt.SetDark(false)
		stepFrames(20)
		saveShot("crew-light-zh-default.png")

		// Narrow min width (360px) in dark mode to verify zero text overlap.
		tt.SetDark(true)
		a.crew.width = cvCrewMinW
		stepFrames(20)
		saveShot("crew-dark-zh-narrow-360.png")
		a.crew.width = cvCrewDefW
		stepFrames(20)
	}

	// Clicking toggle chevron expands node details WITHOUT jumping.
	if r, ok := tt.Find("展开详情"); ok {
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		stepFrames(30)
	} else {
		t.Fatal("could not find node details toggle button")
	}
	if !a.cvCrewNodeOpen("r:rz-1") {
		t.Fatal("clicking details chevron did not expand node r:rz-1")
	}
	if a.crew.jump != nil {
		t.Fatalf("clicking details chevron should not trigger jump, got %+v", a.crew.jump)
	}
	if _, ok := tt.Find("带代码依据的社区插件接入和独立仓库发布建议"); !ok {
		t.Fatal("expanded node did not reveal deliverable detail")
	}

	// Collapse node details and collapse mission 1 so older mission 2 is in view,
	// then verify clicking mission 2's header expands it cleanly.
	if r, ok := tt.Find("收起详情"); ok {
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		stepFrames(30)
	}
	if a.cvCrewNodeOpen("r:rz-1") {
		t.Fatal("clicking hide details chevron did not collapse node r:rz-1")
	}

	if r, ok := tt.Find("核实社区插件接入机制"); ok {
		tt.ClickAt(r.X+12, r.Y+r.H/2)
		stepFrames(35)
	}
	if a.cvCrewMissionOpen(&a.crew.cache["th-crew"].missions[0]) {
		t.Fatal("clicking expanded mission header did not collapse m-zh-1")
	}
	if dir := os.Getenv("ALMA_CREW_SHOTS"); dir != "" {
		var b bytes.Buffer
		_ = png.Encode(&b, tt.Image())
		_ = os.WriteFile(filepath.Join(dir, "crew-dark-zh-missions-collapsed.png"), b.Bytes(), 0o644)
	}

	// Clicking collapsed mission header expands m-zh-2.
	if r, ok := tt.Find("整理历史发布日志与镜像源"); ok {
		tt.ClickAt(r.X+12, r.Y+r.H/2)
		stepFrames(35)
	} else {
		t.Fatal("could not find collapsed mission header")
	}
	if !a.cvCrewMissionOpen(&a.crew.cache["th-crew"].missions[1]) {
		t.Fatal("clicking collapsed mission header did not expand m-zh-2")
	}
	if _, ok := tt.Find("拉取近 6 个月 release 记录"); !ok {
		t.Fatal("expanding m-zh-2 did not render its delegation node")
	}

	// Clicking node header triggers jump and keeps panel open (postmortem/190).
	if r, ok := tt.Find("拉取近 6 个月 release 记录"); ok {
		tt.ClickAt(r.X+12, r.Y+r.H/2)
		stepFrames(5)
	} else {
		t.Fatal("could not find m-zh-2 node goal text")
	}
	if !a.crew.open {
		t.Fatal("clicking a delegation node closed the Crew panel (violates PM-190)")
	}
}

func TestCVHarnessIntact(t *testing.T) {
	i18n.SetLanguage("en")
	prevStill := cvCrewSpinStill
	cvCrewSpinStill = true
	t.Cleanup(func() { cvCrewSpinStill = prevStill })

	m := api.CVCrewMission{
		ID:           "m-h",
		ThreadID:     "th-h",
		Title:        "Checklist app (harness)",
		HarnessMode:  "sprint-harness",
		CurrentPhase: "evaluating",
		Status:       "running",
		Sprints: []api.CVHarnessSprint{
			{ID: "s-1", SprintNumber: 1, Title: "Checklist data model", AgentID: "engineer", Status: "passed"},
			{ID: "s-2", SprintNumber: 2, Title: "Checklist screen", AgentID: "engineer", Status: "active"},
		},
		Summary: api.CVCrewSummary{TotalRuns: 2, CompletedRuns: 1, ActiveRuns: 1},
	}
	d := cvCrewPrepare(&api.CVCrewTimeline{Missions: []api.CVCrewMission{m}})
	if len(d.missions) != 1 || !d.missions[0].harness || len(d.missions[0].h.sprints) != 2 {
		t.Fatalf("harness mission preparation broken: %+v", d)
	}

	a := New()
	a.current = "th-h"
	a.crew.thread = "th-h"
	a.crew.open = true
	a.crew.widthLoaded = true
	a.crew.width = cvCrewDefW
	a.crew.cache = map[string]*cvCrewData{"th-h": d}
	a.crew.fetchedAt = map[string]time.Time{"th-h": time.Now()}

	tt := ui.NewTester(func(c *ui.Context) {
		p := a.palette(c)
		ui.Box(c).Fill().Background(p.Background).Children(func() {
			a.cvCrewPill(c, p)
		})
	}, 720, 760)
	for i := 0; i < 30; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if _, ok := tt.Find("Checklist data model"); !ok {
		t.Fatalf("harness sprint view failed to render: %v", tt.Texts())
	}
	if _, ok := tt.Find("1/2 sprints"); !ok {
		t.Fatalf("harness sprint progress missing: %v", tt.Texts())
	}
}
