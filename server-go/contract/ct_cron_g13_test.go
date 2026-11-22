//go:build contract

package contract

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G13a: a routine's result delivered to Discord (deliveryPlatform
// discord), against the in-process REST and gateway mocks of B20/B91 (no
// real Discord, a made-up token): a reply over 2000 units sent as two
// parts with no reply reference, an unknown channel (the bridge answers
// null), and the bot switched off ("Discord bot not active"). The
// transcript — each run's error and the requests the mock received — is
// compared with testdata/cron-g13-discord.golden.txt, recorded from Node;
// in go mode the delivery is sent by the Go server.
func TestCtCronG13Discord(t *testing.T) {
	c := newClient(t)
	cronReady(t, c)
	m := ctAuthServer(t)
	ctSandboxHome(t, c)
	gw := ctDiscordGateway(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")

	const api = "/discord.com/api/v10"
	const token = "ct-g13-discord-token"
	m.json("GET", api+"/gateway/bot", 200, map[string]any{
		"url": gw.url, "shards": 1,
		"session_start_limit": map[string]any{"total": 1000, "remaining": 999, "reset_after": 14400000, "max_concurrency": 1},
	})
	var mu sync.Mutex
	next := 400
	m.on("POST", api+"/channels/700/messages", func(w http.ResponseWriter, _ *http.Request, _ string) {
		mu.Lock()
		next++
		id := strconv.Itoa(next)
		mu.Unlock()
		msg := ctDiscordMessage(id, ctDiscordBot, "")
		msg["channel_id"] = "700"
		ctAuthWrite(w, 200, msg)
	})

	var lines []string
	var subs []string
	norm := func(s string) string {
		s = ctDiscordNormalize(s)
		for i := len(subs) - 2; i >= 0; i -= 2 {
			s = strings.ReplaceAll(s, subs[i], subs[i+1])
		}
		return s
	}
	rec := func(label string, v any) {
		s, ok := v.(string)
		if !ok {
			s = string(mustJSON(v))
		}
		lines = append(lines, label+" "+norm(s))
	}
	reqs := func(label string) {
		for _, q := range m.take() {
			lines = append(lines, label+" > "+norm(q.String()))
		}
	}

	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	var names []string
	t.Cleanup(func() {
		seen := map[string]bool{}
		for _, msg := range ws.since(mark) {
			tid := str(dig(msg, "data", "threadId"))
			if tid == "" || seen[tid] {
				continue
			}
			seen[tid] = true
			r := c.get("/api/threads/" + esc(tid))
			for _, n := range names {
				if r.Status == 200 && strings.Contains(string(r.Body), "⏰ Cron: "+n) {
					c.del("/api/threads/" + esc(tid))
				}
			}
		}
	})

	ctPatchSettingsUndo(t, c, map[string]any{"discord": map[string]any{"enabled": true, "botToken": token}})
	gw.waitFor(t, `"op":3,`)
	m.take()

	marker := uniq("g13-dc")
	subs = append(subs, marker, "<marker>")
	// 2430 units: two parts.
	llm.On(mockllm.MatchUserText(marker), mockllm.Reply{Text: strings.Repeat("A line of the routine. ", 105) + marker})
	job := func(target string) string {
		n := uniq("ct g13 discord")
		names = append(names, n)
		subs = append(subs, n, "<name>")
		j := ctCronJob(t, c, map[string]any{
			"name": n, "scheduleType": "every", "schedule": "1h", "enabled": false,
			"payload": map[string]any{"agentTurn": "send " + marker, "model": model, "deliverTo": target, "deliveryPlatform": "discord"},
		})
		return str(j["id"])
	}
	okJob := job("700")
	r := g10bRun(t, c, okJob, 1)
	rec("discord run", map[string]any{"result": r["result"] != nil, "error": r["error"]})
	reqs("discord")

	r = g10bRun(t, c, job("799"), 1)
	rec("unknown channel run", map[string]any{"result": r["result"] != nil, "error": r["error"]})
	reqs("unknown channel")

	c.put("/api/settings", map[string]any{"discord": map[string]any{"enabled": false, "botToken": token}}).Want(200)
	gw.waitFor(t, "gw 1 closed")
	time.Sleep(500 * time.Millisecond)
	m.take()
	r = g10bRun(t, c, okJob, 2)
	rec("bot off run", map[string]any{"result": r["result"] != nil, "error": r["error"]})
	if q := m.take(); len(q) != 0 {
		t.Fatalf("a send with the bot off: %v", q)
	}
	lines = append(lines, fmt.Sprintf("runs %d", len(c.get("/api/cron/jobs/"+esc(okJob)+"/runs").Want(200).Arr())))
	goldenCompare(t, "cron-g13-discord.golden.txt", lines)
}
