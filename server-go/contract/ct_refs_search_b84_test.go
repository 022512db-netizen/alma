//go:build contract

package contract

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

// B84: GET /api/refs/search, now Go's where every requested kind has a Go
// provider — the default all-kinds request, queries, kind filters, favorites,
// the date phrases, limits — byte for byte. Rows no HTTP route creates are
// seeded into the server's database (ctDB) with fixed ids and 2099 times,
// so they sort ahead of anything else there. Dates near today are written
// as DATE and checked against bounds worked out here, so the golden holds
// on any day and in any zone. Node, Go, go-proxy and TURNS share
// one golden.
func TestCtRefsSearchB84(t *testing.T) {
	c := newClient(t)
	sdb := ctDB(t)
	ex := func(q string, args ...any) { ctExec(t, sdb, q, args...) }
	type seed struct{ table, id string }
	var seeded []seed
	ins := func(table, id, cols string, args ...any) {
		ph := "?"
		for i := 1; i < len(args); i++ {
			ph += ", ?"
		}
		ex(`INSERT INTO `+table+` (`+cols+`) VALUES (`+ph+`)`, args...)
		seeded = append(seeded, seed{table, id})
	}
	t.Cleanup(func() {
		for i := len(seeded) - 1; i >= 0; i-- {
			sdb.Exec(`DELETE FROM `+seeded[i].table+` WHERE id = ?`, seeded[i].id)
		}
	})
	const ts = "2099-01-02T03:04:05.000Z"
	ins("chat_threads", "ct-b84-t1", "id, title, model, created_at, updated_at", "ct-b84-t1", "Quarterly budget review", "openai:gpt-ct", ts, "2099-01-03T00:00:00.000Z")
	ins("chat_threads", "ct-b84-t2", "id, title, is_favorited, created_at, updated_at", "ct-b84-t2", "Budget notes", 1, ts, "2099-01-02T00:00:00.000Z")
	ins("chat_threads", "ct-b84-t3", "id, title, is_incognito, created_at, updated_at", "ct-b84-t3", "Budget secret", 1, ts, "2099-01-04T00:00:00.000Z")
	ins("remote_hosts", "ct-b84-h1", "id, name, ssh_target, port, created_at, updated_at", "ct-b84-h1", "build box", "me@build", 2222, "2099-01-02T00:00:00.000Z", ts)
	ins("remote_hosts", "ct-b84-h2", "id, name, ssh_target, created_at, updated_at", "ct-b84-h2", "", "x@y", "2099-01-01T00:00:00.000Z", ts)
	ins("workspaces", "ct-b84-w1", "id, path, name, show_in_list, created_at, updated_at", "ct-b84-w1", "/nonexistent/ct-b84/alpha", "Alpha Budget", 1, "2099-01-02T00:00:00.000Z", ts)
	ins("workspaces", "ct-b84-w2", "id, path, name, show_in_list, remote_host_id, created_at, updated_at", "ct-b84-w2", "/srv/ct-b84", "Remote one", 1, "ct-b84-h1", "2099-01-01T00:00:00.000Z", ts)
	ins("reference_snippets", "ct-b84-s1", "id, thread_id, text, text_hash, created_at", "ct-b84-s1", "ct-b84-t1", "Budget   line items\nfor Q3, which run well past the ninety unit clip so the subtitle is cut at a word end", "h1", "2099-01-02T00:00:00.000Z")
	ins("reference_snippets", "ct-b84-s2", "id, thread_id, text, text_hash, title, created_at", "ct-b84-s2", "ct-b84-t2", "A quote kept elsewhere", "h2", "Pinned quote", "2099-01-03T00:00:00.000Z")
	ins("prompts", "ct-b84-p1", "id, name, content, sort_order, created_at, updated_at", "ct-b84-p1", "Summarize budget", "Summarize the budget in three bullets.", -1000, ts, ts)
	ins("agent_missions", "ct-b84-m1", "id, thread_id, root_message_id, title, objective, status, created_at, updated_at", "ct-b84-m1", "ct-b84-t1", "r1", "Budget mission", "Cut costs by ten percent", "running", ts, "2099-01-03T00:00:00.000Z")
	ins("agent_missions", "ct-b84-m2", "id, thread_id, root_message_id, title, objective, status, created_at, updated_at", "ct-b84-m2", "ct-b84-t2", "r2", "Other mission", "Plan the budget offsite", "done", ts, "2099-01-04T00:00:00.000Z")
	ins("agent_runs", "ct-b84-r1", "id, mission_id, task_id, agent_id, agent_name, execution_mode, status, input_summary, created_at, updated_at", "ct-b84-r1", "ct-b84-m1", "ct-b84-task1", "researcher", "Researcher", "inline", "done", "Look into the budget", ts, "2099-01-03T00:00:00.000Z")
	ins("memories", "ct-b84-mem1", "id, content, metadata, created_at, updated_at", "ct-b84-mem1", "User keeps the budget in CNY\nand reviews it monthly", "{}", ts, "2099-01-03T00:00:00.000Z")
	ins("providers", "ct-b84-pr1", "id, name, type, models, api_key, enabled, created_at, updated_at", "ct-b84-pr1", "CT Prov", "openai", `["gpt-ct","org/model-y",{"id":"obj-model"},{"name":"no id"},""]`, "ct-not-a-key", 1, "2099-01-02T00:00:00.000Z", ts)
	ins("providers", "ct-b84-pr2", "id, name, type, models, api_key, enabled, created_at, updated_at", "ct-b84-pr2", "CT Off", "anthropic", `["claude-ct"]`, "ct-not-a-key", 0, "2099-01-01T00:00:00.000Z", ts)
	ins("crystals", "ct-b84-c1", "id, origin, stage, name, type, dormant, created_at, updated_at", "ct-b84-c1", "seed", "candidate", "Budget crystal", "habit", 1, ts, "2099-01-03T00:00:00.000Z")
	ins("crystals", "ct-b84-c2", "id, origin, stage, name, created_at, updated_at", "ct-b84-c2", "mined", "formal", "Formal one", ts, "2099-01-02T00:00:00.000Z")
	ins("crystals", "ct-b84-c3", "id, origin, stage, name, created_at, updated_at", "ct-b84-c3", "mined", "archived", "Gone", ts, "2099-01-04T00:00:00.000Z")
	ins("crystal_bundles", "ct-b84-b1", "id, thread_id, anchor_ids, created_at", "ct-b84-b1", "ct-b84-t1", `["a","b","c"]`, "2099-01-03T00:00:00.000Z")
	ins("crystal_bundles", "ct-b84-b2", "id, name, thread_id, anchor_ids, created_at", "ct-b84-b2", "Budget bundle", "ct-b84-t2", `["a"]`, "2099-01-02T00:00:00.000Z")
	ctInboxItem(t, ctDBExec{exec: ex}, "ct-b84-i1", "ct-b84-acct", "pending", "2099-01-03T00:00:00.000Z", map[string]any{"subject": "Budget approved", "from_addr": "cfo@example.invalid", "snippet": "ok"})
	ctInboxItem(t, ctDBExec{exec: ex}, "ct-b84-i2", "ct-b84-acct", "done", "2099-01-02T00:00:00.000Z", map[string]any{})

	// The sandbox's own workspaces (the Default one) have a random id and a
	// temp path: write them as WSn.
	var subs []string
	if rows, err := sdb.Query(`SELECT id, path FROM workspaces WHERE id NOT LIKE 'ct-b84-%' ORDER BY created_at`); err == nil {
		for n := 1; rows.Next(); n++ {
			var id, p string
			if rows.Scan(&id, &p) == nil {
				subs = append(subs, id, "WS"+itoa(n), p, "WS"+itoa(n)+"-PATH")
			}
		}
		rows.Close()
	}
	norm := strings.NewReplacer(subs...)
	var lines []string
	get := func(q string) {
		t.Helper()
		res := c.get("/api/refs/search" + q)
		loc := time.Local // Node's Intl default: the same machine
		if strings.Contains(q, "timeZone=UTC") {
			loc = time.UTC
		} else if strings.Contains(q, "timeZone=Asia") {
			loc, _ = time.LoadLocation("Asia/Shanghai")
		}
		static := strings.Contains(q, "kinds=module") || strings.Contains(q, "kinds=cron")
		body := b84Own(b84DropRearview(norm.Replace(string(res.Body))), static)
		if !strings.Contains(q, "timeZone=") {
			// The machine's own zone (and so its dates) differ between test
			// hosts; the explicit-zone requests below cover the date logic.
			body = b84DropDates(body)
		}
		lines = append(lines, "GET "+q+" -> "+itoa(res.Status)+" "+b84Days(body, loc))
	}
	// The date phrases' bounds, worked out here from today in UTC: the golden
	// writes near dates as DATE (week and month bounds move with the
	// weekday), so the values themselves are checked against these.
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	mon := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	month := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	year := time.Date(day.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	span := func(a, b time.Time) [2]string { return [2]string{a.Format("2006-01-02"), b.Format("2006-01-02")} }
	want := map[string][2]string{
		"今天":        span(day, day.AddDate(0, 0, 1)),
		"@明天":       span(day.AddDate(0, 0, 1), day.AddDate(0, 0, 2)),
		"yesterday": span(day.AddDate(0, 0, -1), day),
		"本周":        span(mon, mon.AddDate(0, 0, 7)),
		"上周":        span(mon.AddDate(0, 0, -7), mon),
		"next week": span(mon.AddDate(0, 0, 7), mon.AddDate(0, 0, 14)),
		"本月":        span(month, month.AddDate(0, 1, 0)),
		"下个月":       span(month.AddDate(0, 1, 0), month.AddDate(0, 2, 0)),
		"今年":        span(year, year.AddDate(1, 0, 0)),
		"next year": span(year.AddDate(1, 0, 0), year.AddDate(2, 0, 0)),
		"下周三":       span(mon.AddDate(0, 0, 9), mon.AddDate(0, 0, 10)),
		"上星期天":      span(mon.AddDate(0, 0, -1), mon),
		"这礼拜一":      span(mon, mon.AddDate(0, 0, 1)),
	}
	for d, w := range want {
		res := c.get("/api/refs/search?kinds=date&timeZone=UTC&q=" + esc(d))
		var out struct {
			Results []struct {
				Meta struct{ StartDate, EndDate string } `json:"meta"`
			} `json:"results"`
		}
		if json.Unmarshal(res.Body, &out) != nil || len(out.Results) == 0 {
			t.Errorf("date %q: no result: %s", d, res.Body)
			continue
		}
		if g := out.Results[0].Meta; g.StartDate != w[0] || g.EndDate != w[1] {
			t.Errorf("date %q: got %s..%s, want %s..%s", d, g.StartDate, g.EndDate, w[0], w[1])
		}
	}
	get("")
	get("?limit=5")
	get("?limitPerKind=2")
	get("?q=budget")
	get("?q=%20Budget%20&limitPerKind=2&limit=7")
	get("?query=budget&threadId=ct-b84-t1&kinds=snippet,mission,bundle,task")
	get("?threadId=ct-b84-t2&kinds=snippet,mission,bundle")
	get("?favoritesOnly=true")
	get("?favoritesOnly=true&kinds=date,project")
	get("?kinds=thread,model,provider,host,project,prompt,crystal,mail,memory,mission,task,bundle,snippet")
	get("?kinds=bogus,%20thread%20,thread")
	get("?kind=model&q=gpt")
	get("?kind=model&q=org%2Fmodel")
	get("?kinds=module&q=settings")
	get("?kinds=module")
	get("?kinds=cron,rearview,scratch,skill,agent,mcp")
	get("?kinds=message,artifact,tool,file,plan")
	get("?q=bu&kinds=thread")
	get("?q=quarterly%20budget&kinds=thread")
	for _, d := range []string{"", "今天", "@明天", "yesterday", "本周", "上周", "next week", "本月", "下个月", "今年", "next year", "下周三", "上星期天", "这礼拜一", "2030-02-03", "2030-02-30", "nope"} {
		get("?kinds=date&timeZone=UTC&q=" + esc(d))
	}
	get("?kinds=date&timeZone=Asia%2FShanghai")
	get("?kinds=date")
	get("?limit=abc&kinds=prompt")
	get("?limit=0&kinds=prompt")
	get("?q=budget&kinds=host,project,mail,crystal,bundle,memory,provider")
	get("?q=zz-no-such-ct-b84&kinds=project,prompt,mission,task,crystal")
	goldenCompare(t, "refs_search_b84.golden", lines)
}

// b84DropRearview drops rearview entries and generated (bun_) bundles:
// other contract tests in the same server add them, and none of this test's
// rows is one. Each is a flat object, so the cut is exact.
var b84RearviewRe = regexp.MustCompile(`,?\{"uri":"alma://(rearview/|bundle/bun_)[^{}]*\}`)

func b84DropRearview(s string) string {
	s = b84RearviewRe.ReplaceAllString(s, "")
	return strings.Replace(s, `"results":[,`, `"results":[`, 1)
}

// b84Own keeps only this test's own rows (ct-b84-*), the date entries, and,
// where the request names those kinds, the static modules, skills and
// agents. Other tests in the same server leave their own threads, tasks,
// crystals and MCP servers behind, and those also take up limit slots, so
// only rows this test seeded can be compared byte for byte.
var b84EntryRe = regexp.MustCompile(`\{"uri":"alma://[^"]*","kind":"([^"]*)","id":"([^"]*)"(?:[^{}]|\{[^{}]*\})*\}`)

func b84Own(s string, static bool) string {
	i := strings.Index(s, `"results":[`)
	j := strings.LastIndex(s, `]`)
	if i < 0 || j < i {
		return s
	}
	i += len(`"results":[`)
	var keep []string
	for _, m := range b84EntryRe.FindAllStringSubmatch(s[i:j], -1) {
		kind, id := m[1], m[2]
		switch {
		case strings.HasPrefix(id, "ct-b84-"), kind == "date":
		case static && (kind == "module" || kind == "skill" || kind == "agent"):
		default:
			continue
		}
		keep = append(keep, m[0])
	}
	return s[:i] + strings.Join(keep, ",") + s[j:]
}

// b84DropDates drops the date entries (each holds one nested meta object).
var b84DateEntryRe = regexp.MustCompile(`,?\{"uri":"alma://date/[^{}]*\{[^{}]*\}\}`)

func b84DropDates(s string) string {
	s = b84DateEntryRe.ReplaceAllString(s, "")
	return strings.Replace(s, `"results":[,`, `"results":[`, 1)
}

var b84DateRe = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

// b84Days writes each date within 800 days of today (in loc) as DATE: the
// bounds of a week, month or year move with the day, and the test checks
// those values itself. Far dates (an explicit 2030 one) stay.
func b84Days(s string, loc *time.Location) string {
	l := time.Now().In(loc)
	today := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	return b84DateRe.ReplaceAllStringFunc(s, func(m string) string {
		d, err := time.Parse("2006-01-02", m)
		if err != nil {
			return m
		}
		if n := int(d.Sub(today).Hours() / 24); n >= -800 && n <= 800 {
			return "DATE"
		}
		return m
	})
}
