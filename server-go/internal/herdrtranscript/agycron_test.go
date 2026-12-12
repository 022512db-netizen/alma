package herdrtranscript

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// keep-going.test.ts's agy cron jobs, on the Go scan: agy 1.5.29's own
// lines, as its schedule and manage_task tools write them.

const agyConv = "25216fba-2ab0-4471-8a6d-f98c22283703"

func agySec(ms float64) string { return strings.Replace(kgISO(ms), ".000Z", "Z", 1) }

func agyStep(at float64, typ, content, status string) kgMap {
	src := "MODEL"
	if typ == "SYSTEM_MESSAGE" {
		src = "SYSTEM"
	}
	return kgMap{"step_index": 0, "source": src, "type": typ, "status": status, "created_at": agySec(at), "content": content}
}

func agyStartedLine(at float64, task int, cron, prompt string) kgMap {
	return agyStep(at, "GENERIC", fmt.Sprintf("Created At: %s\nTool is running as a background task with task id: %s/task-%d\nTask Description: Cron: %s, Prompt: %s\nTask logs are available at: file:///Users/me/.gemini/antigravity-cli/brain/%s/.system_generated/tasks/task-%d.log\nYOU MUST TAKE ONE OF THE FOLLOWING TWO ACTIONS: …", kgISO(at), agyConv, task, cron, prompt, agyConv, task), "RUNNING")
}

func agyMessageLine(at float64, sender, content string) kgMap {
	return agyStep(at, "SYSTEM_MESSAGE", fmt.Sprintf("The following is a <SYSTEM_MESSAGE> not actually sent by the user.\n\n<SYSTEM_MESSAGE>\n[Message] timestamp=%s sender=%s priority=MESSAGE_PRIORITY_HIGH content=%s\n</SYSTEM_MESSAGE>", agySec(at), sender, content), "DONE")
}

func agyKillLines(at float64, task int) []any {
	return []any{
		kgMap{"step_index": 0, "source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "created_at": kgISO(at), "tool_calls": []any{kgMap{"name": "manage_task", "args": kgMap{"Action": `"kill"`, "TaskId": fmt.Sprintf(`"%s/task-%d"`, agyConv, task)}}}},
		agyStep(at+2000, "GENERIC", fmt.Sprintf("Created At: %s\nCompleted At: %s\nTask \"%s/task-%d\" cancelled.", kgISO(at), kgISO(at+2000), agyConv, task), "DONE"),
	}
}

func agyTasksOf(crons []AgyCron) []string {
	out := []string{}
	for _, c := range crons {
		out = append(out, c.Task[strings.LastIndex(c.Task, "/")+1:])
	}
	return out
}

func TestAgyCronsEnd(t *testing.T) {
	file := filepath.Join(t.TempDir(), "transcript.jsonl")
	kgWrite(t, file,
		agyStartedLine(kgT0, 2, "*/30 * * * *", "Reply with the single word: tick"),
		agyStartedLine(kgT0+30_000, 6, "* * * * *", "Reply with the single word: tock"),
		agyMessageLine(kgT0+60_000, agyConv+"/task-6", "Reply with the single word: tock (iteration 1)"),
		agyMessageLine(kgT0+120_000, agyConv+"/task-6", "Reply with the single word: tock (iteration 2)"),
	)
	scan := kgScan()
	got := scan.AgyCrons(file)
	if !reflect.DeepEqual(agyTasksOf(got), []string{"task-2", "task-6"}) {
		t.Fatalf("crons %v", agyTasksOf(got))
	}
	if got[0].Cron != "*/30 * * * *" || got[0].Prompt != "Reply with the single word: tick" || got[0].Runs != 0 || got[0].Last != nil {
		t.Errorf("task-2 %+v", got[0])
	}
	if got[1].Runs != 2 || got[1].Last == nil || *got[1].Last != kgT0+120_000 {
		t.Errorf("task-6 %+v", got[1])
	}
	kgAppend(t, file, append([]any{agyMessageLine(kgT0+120_000, agyConv+"/task-6", "Cron schedule completed after reaching its maximum of 2 iterations.")}, agyKillLines(kgT0+180_000, 2)...)...)
	if got := scan.AgyCrons(file); len(got) != 0 {
		t.Fatalf("after completed and kill %v", agyTasksOf(got))
	}
	kgAppend(t, file, agyStartedLine(kgT0+240_000, 19, "0 9 * * *", "Summarize the day"))
	if got := agyTasksOf(scan.AgyCrons(file)); !reflect.DeepEqual(got, []string{"task-19"}) {
		t.Fatalf("restarted %v", got)
	}
	kgAppend(t, file, agyMessageLine(kgT0+300_000, "system", "[Notice] All your subagents and background tasks have been stopped due to server restart. If you want a subagent to continue working, it needs to be revived by sending it a new message."))
	if got := scan.AgyCrons(file); len(got) != 0 {
		t.Fatalf("after restart %v", agyTasksOf(got))
	}
}

func TestAgyCronCommasAndLines(t *testing.T) {
	file := filepath.Join(t.TempDir(), "transcript.jsonl")
	kgWrite(t, file, agyStartedLine(kgT0, 3, "0,30 9-17 * * 1-5", "Check the build.\nThen say done"))
	got := kgScan().AgyCrons(file)
	if len(got) != 1 || got[0].Cron != "0,30 9-17 * * 1-5" || got[0].Prompt != "Check the build.\nThen say done" {
		t.Fatalf("%+v", got)
	}
}

func TestAgyScreenCrons(t *testing.T) {
	rule := strings.Repeat("─", 40)
	box := func(rows []string, footer string) string {
		lines := []string{"  answer", rule, ">", rule}
		lines = append(lines, rows...)
		if len(rows) > 0 {
			lines = append(lines, rule)
		}
		return strings.Join(append(lines, footer), "\n")
	}
	cases := []struct {
		screen string
		n      int
		ok     bool
	}{
		{box([]string{"  ● [08:59:24] cron (daily at 10:00) running"}, "? for shortcuts      auto · Gemini · low · 1 task(s) · /tasks"), 1, true},
		{box([]string{"  ● [08:51:36] cron (every 30 minutes) running", "  ● [08:52:06] cron (28 */2 * * *) running", "  ● [08:53:00] npm test running"}, "? for shortcuts      auto · Gemini · low · 3 task(s) · /tasks"), 2, true},
		{box([]string{"  ● [08:52:06] cron (every minute) completed"}, "? for shortcuts      auto · Gemini · low"), 0, true},
		{box(nil, "? for shortcuts                       auto · Gemini 4 Hydrogen · low"), 0, true},
		{box([]string{"  ● [08:59:24] cron (daily at 10:00) running"}, "? for shortcuts   auto · 4 task(s) · /tasks"), 0, false},
		{"  /tasks\n  Tasks\n  › task-19 cron running", 0, false},
		{"", 0, false},
	}
	for i, c := range cases {
		if n, ok := AgyScreenCrons(c.screen); n != c.n || ok != c.ok {
			t.Errorf("case %d: %d %v, want %d %v", i, n, ok, c.n, c.ok)
		}
	}
}

func TestAgyLoop(t *testing.T) {
	job := func(n int, cron string) AgyCron {
		return AgyCron{Task: fmt.Sprintf("%s/task-%d", agyConv, n), Cron: cron, Prompt: fmt.Sprintf("p%d", n), At: kgT0 + float64(n)}
	}
	jobs := []AgyCron{job(1, "0 9 * * *"), job(2, "*/30 * * * *"), job(3, "0 10 * * *")}
	now := kgT0 + 1000
	l := AgyLoop(jobs, 1, true, now)
	next, _ := CronNext("0 10 * * *", now)
	if l == nil || l.Prompt != "p3" || *l.Cron != "0 10 * * *" || l.Next == nil || *l.Next != next || l.Every != nil || l.Since != kgT0+3 || l.Runs != 0 || l.Last != nil {
		t.Fatalf("newest on screen: %+v", l)
	}
	if l := AgyLoop(jobs, 3, true, now); l == nil || *l.Cron != "*/30 * * * *" {
		t.Errorf("soonest of three: %+v", l)
	}
	if l := AgyLoop(jobs, 0, false, now); l == nil || *l.Cron != "*/30 * * * *" {
		t.Errorf("screen unknown: %+v", l)
	}
	if l := AgyLoop(jobs, 0, true, now); l != nil {
		t.Errorf("none on screen: %+v", l)
	}
	if l := AgyLoop(jobs, 0, false, kgT0+CronRecurringMaxMs+10); l != nil {
		t.Errorf("week old, screen unknown: %+v", l)
	}
	if got := AgyLoop(jobs, 1, true, now).JS(); got.Val("every") != nil || got.Val("cron") != "0 10 * * *" {
		t.Errorf("js %v", got)
	}
}
