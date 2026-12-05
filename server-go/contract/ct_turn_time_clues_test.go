//go:build contract

package contract

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtTurnTimeClues (PLAN.md "S4b"): the time clues of the user message a
// turn begins with — prepareTurn's indexMessageTimeClues (electron/
// references/timeClues.ts): the tool model's reading (timeClueModel.ts: the
// cheap gate, the anchor, the prompt, the answer's schema, the verification
// against the text), the offline grammar when the model has no usable
// answer (shared/lib/references/timeClues.ts), date chips, and the
// time_clues_changed broadcast. Per case the golden keeps the clues the
// turn's reading wrote (by offset; a grammar day near today as "<as of
// today>"), whether time_clues_changed came, the clues after a later
// reading when they differ, how many tool-model requests the row cost and
// the first one's body (anchor normalised to its shape). The turn's reading
// is answered only after the turn's snapshot wrote the row (the write drops
// the index state), so the count does not hang on which lands first.
//
// In go mode with S4a and S4b on, the server log carries "[TimeClues]
// message M: read in Go" once per case that has a reading.
func TestCtTurnTimeClues(t *testing.T) {
	c := newClient(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	ws := wsDial(t, "/ws/threads")
	var lines []string

	const chip = "@[7月10日](alma://date/2031-07-10..2031-07-12~Asia%2FShanghai)"
	cases := []struct {
		name, zone, text string
		reply            *mockllm.Reply // nil: no model call expected
	}{
		{"plain", "Asia/Shanghai", "TAG hello there", nil},
		{"model", "Asia/Shanghai", "TAG 下周五下午3点开 Meeting，2031年7月3日到7月5日出差，回来 " + chip + " 再说。每周一次。",
			&mockllm.Reply{Text: "```json\n[" +
				`{"expression":"  下周五下午3点 ","date":"2031-01-03","time":"15:00"},` +
				`{"expression":"meeting","date":"2031-01-03","endDate":"2031-01-02"},` +
				`{"expression":"2031年7月3日到7月5日","date":"2031-07-03","endDate":"2031-07-05","note":"span"},` +
				`{"expression":"never said","date":"2031-01-01"},` +
				`{"expression":"每周一次","date":null}` +
				"]\n```"}},
		{"garbage", "Asia/Shanghai", "TAG 下周五 3点 和后天见。2031-07-03 至 2031-07-05 出差！下个月、明年，本周期不算？今天下午三点半，明天 十点，12月1号上午十二点，这周日",
			&mockllm.Reply{Text: "I cannot do that."}},
		{"error", "", "TAG 2031-07-03 15:00 见，7月3日，明天下午两点 " + chip,
			&mockllm.Reply{Status: 400, ErrorMessage: "no clues today"}},
		{"unknown-zone-model", "", "TAG next Friday 10am, then 2031-07-04",
			&mockllm.Reply{Text: `[{"expression":"next friday 10am","date":null,"time":"10:00"},{"expression":"2031-07-04","date":"2031-07-04","endDate":"2031-07-06"}]`}},
		{"zod", "Asia/Shanghai", "TAG 明天 和 2031-07-03",
			&mockllm.Reply{Text: `[{"expression":"明天","date":"2031-02-30"}]`}},
		{"prose", "Asia/Tokyo", "TAG 明日の朝 9時 " + chip,
			&mockllm.Reply{Text: `Here you go: [{"expression":"明日の朝 9時","date":"2031-03-01","time":"09:00"}] thanks`}},
		{"empty", "Asia/Shanghai", "TAG nothing on the 3rd " + chip,
			&mockllm.Reply{Text: "[]"}},
	}
	from := b25LogLen(t)
	for _, tc := range cases {
		tag := letterTag()
		sub := func(s string) string { return strings.ReplaceAll(s, "TAG", tag) }
		norm := func(s string) string { return ctClueNorm(strings.ReplaceAll(s, tag, "TAG")) }
		tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
		wsMark := ws.mark()
		if tc.reply != nil {
			reply := *tc.reply
			reply.Text = sub(reply.Text)
			// The turn's reading and the turn's workspace snapshot run side
			// by side, and the snapshot's metadata write drops the index
			// state: written before the reading's, Node's indexing joins the
			// reading in flight (one request); after it, Node reads the row
			// again (two). The turn's reading is held until the snapshot's
			// message_updated, so it is always the first; a later reading
			// (none expected) would wait, so the clues the turn's reading
			// wrote can be looked at before it lands.
			gate := make(chan struct{})
			reply.Gate = gate
			go clueGateOnSnapshot(ws, wsMark, tid, gate)
			llm.Once(isClueReq(tag), reply)
			later := *tc.reply
			later.Text = sub(later.Text)
			later.Wait = clueLaterWait
			llm.On(isClueReq(tag), later)
		}
		data := map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{},
			"userMessage": tfUser(sub(tc.text)),
		}
		if tc.zone != "" {
			data["userMessageMetadata"] = map[string]any{"sentAtTimeZone": tc.zone}
		}
		mark := tfSend(ws, "generate_response", data)
		evs := turnEvents(t, ws, mark, tid)
		users := tfAdded(evs, "user")
		if len(users) != 1 {
			t.Fatalf("%s: user rows %v", tc.name, users)
		}
		msg := users[0]
		lines = append(lines, "== "+tc.name)
		changedSeen := func() bool {
			for _, m := range ws.since(0) {
				if m["type"] == "time_clues_changed" && dig(m, "data", "threadId") == tid {
					return true
				}
			}
			return false
		}
		if tc.name != "plain" {
			eventually(t, 60*time.Second, tc.name+": time_clues_changed", changedSeen)
		}
		// The turn's reading: in go mode Go's.
		first := ctClueLines(t, c, tc.name, tid, norm)
		lines = append(lines, first...)
		tfIdle(t, c, tid)
		clueReqs := func() []mockllm.Request {
			var reqs []mockllm.Request
			for _, r := range llm.Requests() {
				if isClueReq(tag)(&r) {
					reqs = append(reqs, r)
				}
			}
			return reqs
		}
		if tc.reply != nil {
			// Let a later reading (none expected) show up and land before
			// the next case (the tool model's two slots stay free for the
			// next turn's reading); a request is counted when it arrives.
			time.Sleep(clueLaterWait + 500*time.Millisecond)
		}
		changed := 0
		for _, m := range ws.since(0) {
			if m["type"] == "time_clues_changed" && dig(m, "data", "threadId") == tid {
				changed++
				b, _ := json.Marshal(m["data"])
				if norm(string(b)) != `{"threadId":"`+tid+`"}` {
					lines = append(lines, "time_clues_changed "+norm(string(b)))
				}
			}
		}
		lines = append(lines, "time_clues_changed: "+itoa(changed))
		if final := ctClueLines(t, c, tc.name, tid, norm); strings.Join(final, "\n") != strings.Join(first, "\n") {
			lines = append(lines, "after the later reading:")
			lines = append(lines, final...)
		}
		reqs := clueReqs()
		// The count catches a reading too many or too few.
		lines = append(lines, "model requests: "+itoa(len(reqs)))
		if len(reqs) > 0 {
			b, _ := json.Marshal(reqs[0].JSON)
			lines = append(lines, "model request: "+norm(string(b)))
			for k, r := range reqs[1:] {
				b2, _ := json.Marshal(r.JSON)
				if norm(string(b2)) != norm(string(b)) {
					lines = append(lines, "model request "+itoa(k+2)+": "+norm(string(b2)))
				}
			}
		}
		if b24HasLog(t) {
			want := 0
			if ctTimeCluesInGo() {
				want = 1
			}
			if k := b27Count(t, from, "[TimeClues] message "+msg+": read in Go"); k != want {
				t.Errorf("%s: %d reading(s) in Go, want %d (mode %s)", tc.name, k, want, ctServer())
			}
		}
	}
	goldenCompare(t, "turn-time-clues.golden.txt", lines)
}

// clueLaterWait holds a later reading's answer (see TestCtTurnTimeClues).
const clueLaterWait = 3 * time.Second

// clueGateOnSnapshot opens gate once the thread's user row has its
// snapshotId (the snapshot's message_updated), or after 30 s without one.
func clueGateOnSnapshot(ws *ctWS, mark int, tid string, gate chan struct{}) {
	defer close(gate)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range ws.since(mark) {
			if m["type"] == "message_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "message", "role") == "user" &&
				str(dig(m, "data", "metadata", "snapshotId")) != "" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ctClueLines is the thread's clues, by offset (a grammar day near today
// as "<as of today>").
func ctClueLines(t *testing.T, c *ctClient, name, tid string, norm func(string) string) []string {
	t.Helper()
	res := c.get("/api/refs/time-clues?rangeId=" + esc("2040-01-01..2040-01-02~UTC") + "&threadId=" + esc(tid)).Want(200).Obj()
	clues, _ := res["clues"].([]any)
	sort.SliceStable(clues, func(a, b int) bool {
		return dig(clues[a], "offset").(float64) < dig(clues[b], "offset").(float64)
	})
	var lines []string
	for _, cl := range clues {
		m, _ := cl.(map[string]any)
		if str(m["threadId"]) != tid {
			continue
		}
		pick := map[string]any{}
		for _, k := range []string{"expression", "date", "endDate", "time", "offset", "quote", "originalTimeZone"} {
			pick[k] = m[k]
		}
		// A relative word's day the grammar resolved, checked against
		// today in the zone (a model's day stands as answered).
		if d, ok := m["date"].(string); ok && (name == "garbage" || name == "zod") {
			if want := ctRelativeDay(str(m["expression"]), str(m["originalTimeZone"])); want != "" {
				if d == want {
					pick["date"] = "<as of today>"
				} else {
					pick["date"] = "<wrong: " + d + " want " + want + ">"
				}
			}
		}
		b, _ := json.Marshal(pick)
		lines = append(lines, "clue "+norm(string(b)))
	}
	return lines
}

func isClueReq(tag string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("You extract calendar time expressions")) && bytes.Contains(r.Body, []byte(tag))
	}
}

// letterTag is a uniq tag of letters only (a digit would make any text
// "time-bearing").
func letterTag() string {
	return "ctz" + strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return 'g' + (r - '0')
		}
		return r
	}, strings.TrimPrefix(uniq("x"), "x-"))
}

// ctTimeCluesInGo: Go reads a Go-saved user row's time clues (S4b on).
func ctTimeCluesInGo() bool {
	return ctUserSaveInGo() && os.Getenv("ALMA_NODE_GEN_TIME_CLUES") != "1"
}

var (
	ctClueZoned   = regexp.MustCompile(`\d{4}-\d{2}-\d{2} \d{2}:\d{2} \((Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday)\), time zone `)
	ctClueInstant = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z \(UTC instant`)
)

// ctClueNorm: the model's anchor to its shape.
func ctClueNorm(s string) string {
	s = ctClueZoned.ReplaceAllString(s, "<local> (<weekday>), time zone ")
	return ctClueInstant.ReplaceAllString(s, "<instant> (UTC instant")
}

// ctRelativeDay is the day a relative word of the grammar case means today
// in zone ("" for a word this test does not use).
func ctRelativeDay(expression, zone string) string {
	loc, err := time.LoadLocation(zone)
	if zone == "" || zone == "unknown" || err != nil {
		return ""
	}
	l := time.Now().In(loc)
	today := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	wd := int(today.Weekday())
	if wd == 0 {
		wd = 7
	}
	monday := today.AddDate(0, 0, 1-wd)
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	switch {
	case strings.HasPrefix(expression, "下周五"):
		return day(monday.AddDate(0, 0, 11))
	case strings.HasPrefix(expression, "后天"):
		return day(today.AddDate(0, 0, 2))
	case strings.HasPrefix(expression, "明天"):
		return day(today.AddDate(0, 0, 1))
	case strings.HasPrefix(expression, "今天"):
		return day(today)
	case expression == "下个月":
		return day(time.Date(today.Year(), today.Month()+1, 1, 0, 0, 0, 0, time.UTC))
	case expression == "明年":
		return itoa(today.Year()+1) + "-01-01"
	case expression == "这周日":
		return day(monday.AddDate(0, 0, 6))
	case strings.HasPrefix(expression, "12月1号"):
		return itoa(today.Year()) + "-12-01"
	}
	return ""
}
