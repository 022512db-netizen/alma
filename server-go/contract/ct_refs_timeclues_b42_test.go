//go:build contract

package contract

import (
	"testing"
	"time"
)

// TestCtTimeCluesB42 checks the time-clue list, its calendar days and seen
// receipts with real data (B42): a user message that names a date in a far
// week, a one-shot cron job in that week linked to the thread, then the list
// in Asia/Shanghai, the days of the month, a seen receipt for today and the
// list again. Node, Go and go-proxy share one golden.
func TestCtTimeCluesB42(t *testing.T) {
	c := newClient(t)
	ws := wsDial(t, "/ws/threads")
	cronReady(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	n := newB22Norm()
	var lines []string
	step := func(name string, r *ctResp) *ctResp {
		lines = append(lines, name+" "+itoa(r.Status)+" "+n.str(string(r.Body)))
		return r
	}

	tid := refThread(t, c, ws, model, "ct-b42: let's review the launch plan on 2031-07-03 at 15:00 and ship it by 2031-07-05.", nil)
	n.learn(c.get("/api/threads/" + esc(tid)).Want(200).Obj())
	job := ctCronJob(t, c, map[string]any{
		"name": "ct-b42 reminder", "scheduleType": "at", "schedule": "2031-07-04T02:30:00.000Z",
		"payload": map[string]any{"agentTurn": "remind me", "model": model, "threadId": tid},
	})
	n.add(str(job["id"]), "<job>")

	const week = "2031-07-01..2031-07-08~Asia/Shanghai"
	var first map[string]any
	eventually(t, 15*time.Second, "the message's time clues", func() bool {
		first = c.get("/api/refs/time-clues?rangeId=" + esc(week)).Want(200).Obj()
		cl, _ := first["clues"].([]any)
		return len(cl) > 0
	})
	var ids []string
	for _, x := range first["clues"].([]any) {
		id := str(dig(x, "id"))
		n.add(id, "<clue"+itoa(len(ids)+1)+">")
		ids = append(ids, id)
	}
	step("list", c.get("/api/refs/time-clues?rangeId="+esc(week)))
	step("list offset", c.get("/api/refs/time-clues?rangeId="+esc(week)+"&offset=1"))
	step("list utc", c.get("/api/refs/time-clues?rangeId="+esc("2031-07-03..2031-07-04~UTC")))
	step("days", c.get("/api/refs/time-clues/days?rangeId="+esc("2031-07-01..2031-08-01~Asia/Shanghai")))
	step("days utc", c.get("/api/refs/time-clues/days?rangeId="+esc("2031-06-20..2031-07-20~UTC")))

	today := todayRange()
	mark := ws.mark()
	step("seen", c.post("/api/refs/time-clues/seen", map[string]any{"rangeId": today, "ids": append(ids, "ct-no-such-clue")}))
	ws.waitFor(mark, 5*time.Second, "time_clues_seen", refEvent("time_clues_seen", "day", today[:10]))
	step("list after seen", c.get("/api/refs/time-clues?rangeId="+esc(week)))
	goldenCompare(t, "timeclues_b42.golden", lines)
}
