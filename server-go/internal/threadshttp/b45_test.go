package threadshttp

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestB45ParseInterval(t *testing.T) {
	for in, want := range map[string]string{
		"5m check the deploy":            "300000 check the deploy",
		"5M  check":                      "300000 check",
		"90s poll":                       "90000 poll",
		"2h":                             "7200000 ",
		"3d x":                           "259200000 x",
		"5mins check":                    "300000 check",
		"10 minutes check":               "600000 check",
		"10min check":                    "600000 check",
		"2 HRS check":                    "7200000 check",
		"5mx check":                      "- 5mx check",
		"every 2 hours":                  "7200000 ",
		"every 10m check":                "600000 check",
		"每10分钟检查一下邮件":                   "600000 检查一下邮件",
		"每隔 2 小时 看下 CI":                 "7200000 看下 CI",
		"10分钟一次，检查部署":                   "600000 检查部署",
		"每天整理收件箱":                        "86400000 整理收件箱",
		"检查部署，每10分钟":                     "600000 检查部署",
		"检查部署 每2个小时一次。":                 "7200000 检查部署",
		"check the deploy every 2 hours": "7200000 check the deploy",
		"check EVERY Minute":             "60000 check",
		"check every day":                "86400000 check",
		"check every 10 mins":            "600000 check",
		"a every 2 hours every 3 days":   "259200000 a every 2 hours",
		"check every 2 hourss":           "- check every 2 hourss",
		"check every 2 ſeconds":          "- check every 2 ſeconds",
		"  plain prompt  ":               "- plain prompt",
		"review PR 1234":                 "- review PR 1234",
		"summarise the last 5 commits":   "- summarise the last 5 commits",
		"0m x":                           "0 x",
		"x every 0 seconds":              "0 x",
	} {
		ms, has, prompt := parseInterval(in)
		got := "- " + prompt
		if has {
			got = jsonx.FormatNumber(ms) + " " + prompt
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestB45NormalizeInterval(t *testing.T) {
	for in, want := range map[float64]string{
		0: "60000 1m", 30_000: "60000 1m", 89_999: "60000 1m", 90_000: "120000 2m", -1e9: "60000 1m",
		3_600_000: "3600000 1h", 86_400_000: "86400000 1d", 1e12: "86400000 1d", 5_400_000: "5400000 90m",
	} {
		n := normalizeInterval(in)
		if got := jsonx.FormatNumber(n) + " " + describeInterval(n); got != want {
			t.Errorf("%v: %s, want %s", in, got, want)
		}
	}
}

func meta(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var m string
	if err := db.QueryRow(`SELECT metadata FROM chat_threads WHERE id = ?`, id).Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestB45GoalClear(t *testing.T) {
	node := &fakeNode{}
	db, reg, log := setupB22(t, node)
	thread(t, db, "t", "T", `{"a":1,"goal":{"condition":"ship it","setAt":1,"turnsEvaluated":2},"z":2}`)
	thread(t, db, "odd", "T", `{"goal":"not an object"}`)
	thread(t, db, "bad", "T", `[1]`)

	if got := js(routetest.Obj(t, reg, "DELETE", "/api/threads/t/goal", "", 200)); got != `{"cleared":"ship it"}` {
		t.Fatalf("clear: %s", got)
	}
	if m := meta(t, db, "t"); m != `{"a":1,"z":2}` {
		t.Fatalf("metadata %s", m)
	}
	if got := js(routetest.Obj(t, reg, "DELETE", "/api/threads/odd/goal", "", 200)); got != `{"cleared":null}` {
		t.Fatalf("odd: %s", got)
	}
	if m := meta(t, db, "odd"); m != `{}` {
		t.Fatalf("odd metadata %s", m)
	}
	if got := js(routetest.Obj(t, reg, "DELETE", "/api/threads/none/goal", "", 200)); got != `{"cleared":null}` {
		t.Fatalf("missing: %s", got)
	}
	isDefer(t, reg, "DELETE", "/api/threads/bad/goal", "")
	var types []string
	for _, s := range *log {
		types = append(types, s.typ+" "+s.data)
	}
	if want := `goal_updated {"threadId":"t","goal":null}|goal_updated {"threadId":"odd","goal":null}|goal_updated {"threadId":"none","goal":null}`; strings.Join(types, "|") != want {
		t.Fatalf("broadcasts %s", strings.Join(types, "|"))
	}
	if len(node.ops) != 0 {
		t.Fatalf("ops %v", node.ops)
	}
}

func TestB45LoopSet(t *testing.T) {
	node := &fakeNode{}
	db, reg, _ := setupB22(t, node)
	thread(t, db, "t", "T", `{"keep":true,"loop":{"prompt":"old","intervalMs":60000,"startedAt":1,"iterations":3}}`)

	o := routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"  10m check the deploy ","model":"p:m"}`, 200)
	loop := o.Val("loop").(*jsonx.Object)
	if strings.Join(o.Keys(), ",") != "loop,interval" || o.Val("interval") != "10m" ||
		strings.Join(loop.Keys(), ",") != "prompt,intervalMs,startedAt,iterations" ||
		loop.Val("prompt") != "check the deploy" || loop.Val("intervalMs") != float64(600_000) || loop.Val("iterations") != float64(0) {
		t.Fatalf("set: %s", js(o))
	}
	if m := meta(t, db, "t"); m != `{"keep":true,"loop":`+js(loop)+`}` {
		t.Fatalf("metadata %s", m)
	}
	var model string
	db.QueryRow(`SELECT model FROM chat_threads WHERE id = 't'`).Scan(&model)
	if model != "p:m" {
		t.Fatalf("model %q", model)
	}
	if len(node.ops) != 1 || node.ops[0] != `{"op":"loop-written","threadId":"t","loop":`+js(loop)+`,"written":true,"start":true}` {
		t.Fatalf("ops %v", node.ops)
	}

	// intervalMs wins over the parsed one; the words stay out of the prompt.
	o = routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"poll every 5 minutes","intervalMs":"7200000"}`, 200)
	if l := o.Val("loop").(*jsonx.Object); l.Val("prompt") != "poll" || l.Val("intervalMs") != float64(7_200_000) || o.Val("interval") != "2h" {
		t.Fatalf("given: %s", js(o))
	}
	// "5m" alone: the prompt is the whole text.
	o = routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"5m"}`, 200)
	if l := o.Val("loop").(*jsonx.Object); l.Val("prompt") != "5m" || o.Val("interval") != "5m" {
		t.Fatalf("bare: %s", js(o))
	}
	o = routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":42}`, 200)
	// No interval in the text: ten minutes, never the one-minute floor.
	if l := o.Val("loop").(*jsonx.Object); l.Val("prompt") != "42" || o.Val("interval") != "10m" {
		t.Fatalf("number: %s", js(o))
	}
	o = routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"每10分钟检查一下部署"}`, 200)
	if l := o.Val("loop").(*jsonx.Object); l.Val("prompt") != "检查一下部署" || o.Val("interval") != "10m" {
		t.Fatalf("chinese: %s", js(o))
	}
	o = routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"x `+strings.Repeat("é", 4100)+`"}`, 200)
	if l := o.Val("loop").(*jsonx.Object); len([]rune(l.Val("prompt").(string))) != 4000 {
		t.Fatalf("cut: %d", len([]rune(l.Val("prompt").(string))))
	}

	for _, body := range []string{`{}`, `{"prompt":null}`, `{"prompt":"   "}`} {
		if got := js(routetest.Obj(t, reg, "PUT", "/api/threads/t/loop", body, 400)); got != `{"error":"prompt is required"}` {
			t.Fatalf("%s: %s", body, got)
		}
	}
	if got := js(routetest.Obj(t, reg, "PUT", "/api/threads/none/loop", `{"prompt":"x"}`, 404)); got != `{"error":"thread not found"}` {
		t.Fatalf("missing: %s", got)
	}
	isDefer(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"x","model":5}`)
	isDefer(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"\ud800"}`)
	isDefer(t, reg, "PUT", "/api/threads/t/loop", `{"prompt":"`+strings.Repeat("x", 3999)+`😀"}`)
	thread(t, db, "bad", "T", `[1]`)
	isDefer(t, reg, "PUT", "/api/threads/bad/loop", `{"prompt":"x"}`)
}

func TestB45LoopClear(t *testing.T) {
	node := &fakeNode{}
	db, reg, _ := setupB22(t, node)
	thread(t, db, "t", "T", `{"loop":{"prompt":"p","intervalMs":60000,"startedAt":1,"iterations":3,"stoppedReason":"x"},"z":1}`)
	thread(t, db, "done", "T", `{"loop":{"prompt":"q","stoppedAt":5,"stoppedReason":"r"}}`)

	if got := js(routetest.Obj(t, reg, "DELETE", "/api/threads/t/loop", "", 200)); got != `{"stopped":"p"}` {
		t.Fatalf("stop: %s", got)
	}
	m := meta(t, db, "t")
	if !strings.HasPrefix(m, `{"loop":{"prompt":"p","intervalMs":60000,"startedAt":1,"iterations":3,"stoppedReason":"stopped by user","stoppedAt":`) || !strings.HasSuffix(m, `},"z":1}`) {
		t.Fatalf("metadata %s", m)
	}
	if got := js(routetest.Obj(t, reg, "DELETE", "/api/threads/done/loop", "", 200)); got != `{"stopped":"q"}` {
		t.Fatalf("done: %s", got)
	}
	if m := meta(t, db, "done"); m != `{"loop":{"prompt":"q","stoppedAt":5,"stoppedReason":"r"}}` {
		t.Fatalf("done metadata %s", m)
	}
	if got := js(routetest.Obj(t, reg, "DELETE", "/api/threads/none/loop", "", 200)); got != `{"stopped":null}` {
		t.Fatalf("missing: %s", got)
	}
	if len(node.ops) != 3 || !strings.HasPrefix(node.ops[0], `{"op":"loop-written","threadId":"t","loop":{"prompt":"p",`) || !strings.HasSuffix(node.ops[0], `"written":true,"start":false}`) ||
		node.ops[1] != `{"op":"loop-written","threadId":"done","loop":null,"written":false,"start":false}` ||
		node.ops[2] != `{"op":"loop-written","threadId":"none","loop":null,"written":false,"start":false}` {
		t.Fatalf("ops %v", node.ops)
	}
	thread(t, db, "bad", "T", `[1]`)
	isDefer(t, reg, "DELETE", "/api/threads/bad/loop", "")
}
