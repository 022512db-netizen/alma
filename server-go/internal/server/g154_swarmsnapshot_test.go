package server

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G154: snapshot(q) for a finished swarm, from its files and herdr's panes.
func TestG154SwarmSnapshot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "swarms")
	const swarm = `{"id":"sw_a","title":"Ship it","createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-02T00:00:00.000Z","workspaceId":"w1",
		"done":{"seq":3,"at":"2026-01-02T00:00:00.000Z","summary":"ok"},
		"members":{
			"coordinator":{"name":"coordinator","role":"coordinator","paneId":"w1:p1","agent":"claude","channels":["main"],"lastReadSeq":3,"joinedAt":"2026-01-01T00:00:00.000Z"},
			"api":{"name":"api","role":"worker","paneId":"w1:p2","agent":"codex","model":"gpt-5","parent":"coordinator","channels":["main","db","old"],"done":true,"brief":1,"lastReadSeq":1,"workdir":"/w/api","joinedAt":"2026-01-01T00:00:00.000Z"}},
		"channels":[{"name":"main"},{"name":"db","createdBy":"coordinator"},{"name":"old","archived":true}],
		"monitor":{"alerts":2},"nextSeq":4}`
	const posts = `{"seq":1,"agent":"coordinator","text":"@api build the API, see #7 and #7 #8","time":"t1","to":["api"],"kind":"brief"}
{"seq":2,"agent":"api","text":"[done] shipped","time":"t2","to":["coordinator"],"kind":"done"}

{"seq":3,"agent":"coordinator","text":"@api thanks #2","time":"t3","to":["api"]}
{"seq":4,`
	write := func(id, name, body string) {
		t.Helper()
		d := filepath.Join(root, id)
		os.MkdirAll(d, 0o755)
		if err := os.WriteFile(filepath.Join(d, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("sw_a", "swarm.json", swarm)
	write("sw_a", "board.jsonl", posts)
	write("sw_a", "plan.json", `{"goal":{"title":"G"}}`)
	now := float64(time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC).UnixMilli())
	panes, _ := herdrPanesIdle(mustObj(t, `{"panes":[{"pane_id":"w1:p1","tab_id":"w1:t1","agent":"claude","agent_status":"idle","turn_title":"Wrap up"}]}`))
	snap := func(sw *jsonx.Object, q string, panes map[string]*jsonx.Object) string {
		t.Helper()
		v, _ := url.ParseQuery(q)
		o, ok := swarmSnapshotIdle(filepath.Join(root, "sw_a"), sw, v, panes, now)
		if !ok {
			return "defer"
		}
		return jsonx.MarshalString(o)
	}
	const tag = "2026-01-02T00:00:00.000Z|3|coordinator:waiting:Wrap up,api:stopped:"
	want := `{"etag":` + jsonx.MarshalString(tag) + `,"me":"api","swarm":{"id":"sw_a","title":"Ship it","createdAt":"2026-01-01T00:00:00.000Z","updatedAt":"2026-01-02T00:00:00.000Z","workspaceId":"w1","done":{"seq":3,"at":"2026-01-02T00:00:00.000Z","summary":"ok"},"counts":{"members":2,"working":0,"waiting":1,"blocked":0,"starting":0,"stopped":1,"done":1,"workers":1},"stalls":2},` +
		`"members":[` +
		`{"name":"coordinator","role":"coordinator","pane":"w1:p1","tab":"w1:t1","agent":"claude","model":null,"parent":null,"group":null,"state":"waiting","done":false,"posts":2,"lastPostAt":"t3","activity":"Wrap up","unread":0,"brief":null,"channels":["main"],"workdir":null,"joinedAt":"2026-01-01T00:00:00.000Z"},` +
		`{"name":"api","role":"worker","pane":"w1:p2","tab":null,"agent":"codex","model":"gpt-5","parent":"coordinator","group":null,"state":"stopped","done":true,"posts":1,"lastPostAt":"t2","activity":null,"unread":1,"brief":"build the API, see #7 and #7 #8","channels":["main","db"],"workdir":"/w/api","joinedAt":"2026-01-01T00:00:00.000Z"}],` +
		`"posts":[{"seq":1,"agent":"coordinator","text":"@api build the API, see #7 and #7 #8","time":"t1","to":["api"],"kind":"brief","refs":[7,8]},{"seq":2,"agent":"api","text":"[done] shipped","time":"t2","to":["coordinator"],"kind":"done","refs":[]},{"seq":3,"agent":"coordinator","text":"@api thanks #2","time":"t3","to":["api"],"refs":[2]}],` +
		`"total":3,"edges":[{"from":"coordinator","to":"api","count":2,"last":3},{"from":"api","to":"coordinator","count":1,"last":2}],` +
		`"channels":[{"name":"main"},{"name":"db","createdBy":"coordinator"},{"name":"old","archived":true}],"plan":{"goal":{"title":"G"}}}`
	sw := mustObj(t, swarm)
	if got := snap(sw, "pane=w1:p2", panes); got != want {
		t.Fatalf("snapshot:\n got %s\nwant %s", got, want)
	}
	// The etag it handed out: unchanged.
	if got := snap(sw, "pane=w1:p2&etag="+url.QueryEscape(tag), panes); got != `{"unchanged":true,"etag":`+jsonx.MarshalString(tag)+`}` {
		t.Fatal(got)
	}
	// herdr offline: everyone waiting, no tabs or titles; by id, no me.
	got := snap(sw, "id=sw_a", nil)
	for _, w := range []string{`"etag":"2026-01-02T00:00:00.000Z|3|coordinator:waiting:,api:waiting:"`, `"me":null`, `"tab":null,"agent":"claude"`, `"activity":null,"unread":0`} {
		if !strings.Contains(got, w) {
			t.Errorf("offline: %s lacks %s", got, w)
		}
	}
	// load()'s defaults: channels [{ name: main }], monitor { alerts: 0 }.
	bare := mustObj(t, swarm)
	bare.Delete("channels")
	bare.Delete("monitor")
	if got := snap(bare, "", panes); !strings.Contains(got, `"stalls":0}`) || !strings.HasSuffix(got, `"channels":[{"name":"main"}],"plan":{"goal":{"title":"G"}}}`) || !strings.Contains(got, `"brief":"build the API, see #7 and #7 #8","channels":["main"]`) {
		t.Fatal(got)
	}
	bare.Set("monitor", jsonx.NewRecord(0))
	if got := snap(bare, "", panes); !strings.Contains(got, `"counts":{"members":2,"working":0,"waiting":1,"blocked":0,"starting":0,"stopped":1,"done":1,"workers":1}},`) {
		t.Fatal("no alerts: no stalls:", got)
	}
	// What Node reads otherwise, or throws on: Node's.
	for name, edit := range map[string]func(o *jsonx.Object){
		"a member under another name": func(o *jsonx.Object) { mem(o, "api").Set("name", "web") },
		"lastReadSeq null":            func(o *jsonx.Object) { mem(o, "api").Set("lastReadSeq", nil) },
		"no channels":                 func(o *jsonx.Object) { mem(o, "api").Delete("channels") },
		"a channel no string":         func(o *jsonx.Object) { mem(o, "api").Set("channels", []any{float64(1)}) },
		"channels no array":           func(o *jsonx.Object) { o.Set("channels", "main") },
		"monitor no object":           func(o *jsonx.Object) { o.Set("monitor", float64(1)) },
	} {
		o := mustObj(t, swarm)
		edit(o)
		if got := snap(o, "pane=w1:p2", panes); got != "defer" {
			t.Errorf("%s: %s", name, got)
		}
	}
	titled, _ := herdrPanesIdle(mustObj(t, `{"panes":[{"pane_id":"w1:p1","agent":"claude","turn_title":5}]}`))
	if got := snap(sw, "", titled); got != "defer" {
		t.Fatal("a title no string:", got)
	}
	for name, body := range map[string]string{
		"to no array":      `{"seq":1,"agent":"a","text":"x","time":"t","to":"api"}`,
		"a lone half":      `{"seq":1,"agent":"a","text":"\ud800","time":"t","to":[]}`,
		"a post no object": `5`,
		"seq no number":    `{"seq":"1","agent":"a","text":"x","time":"t","to":[]}`,
	} {
		write("sw_a", "board.jsonl", body+"\n")
		if got := snap(sw, "", panes); got != "defer" {
			t.Errorf("%s: %s", name, got)
		}
	}
	// No posts, no plan.
	os.Remove(filepath.Join(root, "sw_a", "board.jsonl"))
	write("sw_a", "plan.json", `{torn`)
	if got := snap(sw, "", panes); !strings.Contains(got, `|0|`) || !strings.HasSuffix(got, `"posts":[],"total":0,"edges":[],"channels":[{"name":"main"},{"name":"db","createdBy":"coordinator"},{"name":"old","archived":true}],"plan":null}`) {
		t.Fatal(got)
	}
}

func TestG154SwarmLookupAndText(t *testing.T) {
	sw := func(id, created string) *jsonx.Object {
		return mustObj(t, `{"id":"`+id+`","createdAt":`+created+`,"members":{"a":{"name":"a","paneId":"w1:p1"},"b":{"name":"b","paneId":"w1:p2","killed":true}}}`)
	}
	q := func(s string) url.Values { v, _ := url.ParseQuery(s); return v }
	list := []*jsonx.Object{sw("sw_1", `"2026-01-01T00:00:00.000Z"`), sw("sw_2", `"2026-02-01T00:00:00.000Z"`), sw("sw_3", `"2026-02-01T00:00:00.000Z"`)}
	for qs, want := range map[string]string{
		"pane=w1:p1":         "sw_2", // created last; the first of a tie
		"pane=w1:p2":         "",     // killed
		"id=sw_3":            "sw_3",
		"id=sw_9&pane=w1:p1": "",
		"":                   "",
	} {
		got, ok := swarmOfQueryIdle(list, q(qs))
		if !ok {
			t.Fatal(qs, "deferred")
		}
		id := ""
		if got != nil {
			id = got.Val("id").(string)
		}
		if id != want {
			t.Errorf("%s: %s, want %s", qs, id, want)
		}
	}
	if _, ok := swarmOfQueryIdle([]*jsonx.Object{sw("sw_1", `1`)}, q("pane=w1:p1")); ok {
		t.Fatal("a createdAt no ISO string")
	}
	for in, want := range map[string]string{
		"@api build it": "build it",
		"@api 　 hi":     "hi",
		"@ hi":          "@ hi",
		"hi @api":       "hi @api",
		"@api":          "",
	} {
		if got := swarmBriefText(in); got != want {
			t.Errorf("brief %q: %q", in, got)
		}
	}
	for in, want := range map[string]string{
		"see #1, #2 and #1 again; a#3 &#4 ##5 #1234567 x#6": "[1,2]",
		"#12#13 (#14)": "[12,14]",
	} {
		if got := jsonx.MarshalString(swarmRefsIdle(in)); got != want {
			t.Errorf("refs %q: %s", in, got)
		}
	}
	long := strings.Repeat("a", 201)
	if v, ok := swarmActivityIdle(mustObj(t, `{"turn_title":"","terminal_title_stripped":"`+long+`"}`)); !ok || v != long[:200] {
		t.Fatal(v, ok)
	}
	if _, ok := swarmActivityIdle(mustObj(t, `{"turn_title":"`+strings.Repeat("a", 199)+`😀"}`)); ok {
		t.Fatal("a cut through a pair")
	}
	if v, ok := swarmActivityIdle(mustObj(t, `{"turn_title":"`+strings.Repeat("a", 198)+`😀b"}`)); !ok || v != strings.Repeat("a", 198)+"😀" {
		t.Fatal(v, ok)
	}

	// One id in two folders: load() mixes their posts and plans.
	root := t.TempDir()
	for _, d := range []string{"sw_x", "sw_y", "sw_z"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	os.WriteFile(filepath.Join(root, "sw_x", "swarm.json"), []byte(`{"id":"sw_x","members":{}}`), 0o644)
	os.WriteFile(filepath.Join(root, "sw_y", "swarm.json"), []byte(`{"id":"sw_x","members":{}}`), 0o644)
	os.WriteFile(filepath.Join(root, "sw_z", "swarm.json"), []byte(`{"id":"sw_q","members":{}}`), 0o644)
	_, dirs, ok := swarmsIdleLoadDirs(root)
	if !ok || dirs["sw_x"] != "" || dirs["sw_q"] != "sw_z" {
		t.Fatal(dirs, ok)
	}
}

func mustObj(t *testing.T, s string) *jsonx.Object {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err, s)
	}
	o, _ := jsonx.AsObject(v)
	if o == nil {
		t.Fatal("no object", s)
	}
	return o
}

func mem(o *jsonx.Object, name string) *jsonx.Object {
	ms, _ := jsonx.AsObject(o.Val("members"))
	m, _ := jsonx.AsObject(ms.Val(name))
	return m
}

// swarm.ts snapshot() and core.ts as ported.
func TestG154SwarmSnapshotNodeSource(t *testing.T) {
	read := func(f string) string {
		src, err := os.ReadFile(filepath.Join("..", "..", "..", "electron", "swarm", f))
		if err != nil {
			t.Skip(err)
		}
		return string(src)
	}
	swarmTS, coreTS := read("swarm.ts"), read("core.ts")
	for _, want := range []string{
		"const SNAPSHOT_POSTS = 600;",
		"        const etag = `${s.updatedAt}|${posts.at(-1)?.seq ?? 0}|${Object.entries(states)\n            .map(([k, v]) => `${k}:${v}:${panes?.get(s!.members[k].paneId)?.turn_title ?? ''}`)\n            .join(',')}`;\n        if (q.etag === etag) return { unchanged: true, etag };",
		"const me = typeof q.pane === 'string' ? Object.values(s.members).find(m => m.paneId === q.pane)?.name : undefined;",
		"                name: m.name,\n                role: m.role,\n                pane: m.paneId,\n                tab: pane?.tab_id ?? null,\n                agent: m.agent,\n                model: m.model ?? null,\n                parent: m.parent ?? null,\n                group: m.group ?? null,\n                state: states[m.name],\n                done: !!m.done,\n                posts: mine.length,\n                lastPostAt: mine.at(-1)?.time ?? null,\n                activity: (pane?.turn_title || pane?.terminal_title_stripped || '').slice(0, 200) || null,\n                unread: pendingFor(m, posts).length,\n                brief: briefPost ? briefPost.text.replace(/^@\\S+\\s*/, '') : null,\n                channels: liveChannels(s!, m.channels),\n                workdir: m.workdir ?? null,\n                joinedAt: m.joinedAt,",
		"                id: s.id,\n                title: s.title,\n                createdAt: s.createdAt,\n                updatedAt: s.updatedAt,\n                workspaceId: s.workspaceId,\n                done: s.done ?? null,\n                counts: this.counts(s, states),\n                stalls: s.monitor.alerts,",
		"            posts: tail.map(p => ({ ...p, refs: parseRefs(p.text) })),\n            total: posts.length,\n            edges: edges(posts),\n            channels: s.channels,\n            plan: this.plans.get(s.id) ?? null,",
		"const briefPost = m.brief ? posts.find(p => p.seq === m.brief) : undefined;",
		"return chans.filter(c => c === MAIN || s.channels.some(x => x.name === c && !x.archived));",
		"                s.channels ??= [{ name: MAIN }];\n                s.monitor ??= { alerts: 0 };",
		"for (const line of fs.readFileSync(path.join(this.dirOf(id), 'board.jsonl'), 'utf8').split('\\n')) {\n                        if (!line.trim()) continue;",
		"this.plans.set(s.id, JSON.parse(fs.readFileSync(path.join(this.dirOf(id), 'plan.json'), 'utf8')) as SwarmPlan);",
	} {
		if !strings.Contains(swarmTS, want) {
			t.Errorf("swarm.ts lost %q", want)
		}
	}
	for _, want := range []string{
		"for (const m of text.matchAll(/(^|[^A-Za-z0-9_&#])#(\\d{1,6})\\b/g)) {",
		"return posts.filter(p => p.seq > m.lastReadSeq && p.agent !== m.name && p.to.includes(m.name));",
		"            const k = `${p.agent}\\u0000${to}`;\n            const e = map.get(k) ?? { from: p.agent, to, count: 0, last: 0 };\n            e.count++;\n            e.last = p.seq;",
	} {
		if !strings.Contains(coreTS, want) {
			t.Errorf("core.ts lost %q", want)
		}
	}
}
