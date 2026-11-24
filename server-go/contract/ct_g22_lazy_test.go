//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"
)

// G22: the non-turn surface on a lazy server. Each step is a request the
// app makes outside a chat turn (start-up and settings pages, providers and
// models, threads, skills / plugins, MCP, cron, memory, artifacts, search,
// an upload, workspaces, herdr, speech); after each, the server log must
// show no Node wake. Steps named in ALMA_CT_G22_SKIP (comma-separated) are
// left out: the audit run skips each waker in turn to find the next one.
// A fresh server, run alone:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG22LazySurface$' sh server-go/scripts/contract.sh go
//
// Nothing here reaches the network, a browser or a real account.
//
// g22StillWake are the steps that still start Node (the G22 audit's list,
// shortened as each is ported); each wakes it, so they are left out.
var g22StillWake = []string{
	// Plugins (none installed).
	"GET /api/plugins", "GET /api/plugins/updates", "GET /api/plugins/updates/known",
	"GET /api/plugins/commands", "GET /api/plugins/ui-host", "GET /api/plugin-themes",
	"GET /api/plugin-sign-in/prompts", "GET /api/tools/list",
	// Cron, heartbeat, personal.
	"GET /api/cron/jobs", "GET /api/heartbeat/config", "GET /api/heartbeat/status",
	"GET /api/personal", "GET /api/personal/runs", "GET /api/personal/approvals",
	// Reads that ask Node.
	"GET /api/agents", "GET /api/loops",
	"GET /api/local-embeddings/progress", "GET /api/refs/search?q=g22",
	"GET /api/herdr/info", "GET /api/herdr/setup", "GET /api/tts/local-status",
	"GET /api/tts/speech/engines", "GET /api/tts/speech/model-status", "GET /api/whisper/models",
	"GET /api/chrome-relay/status", "GET /api/computer-use/status",
	"GET /api/activity-recorder/config", "GET /api/team/status", "GET /api/team/members",
	"GET /api/team/policy", "GET /api/team/drafts", "GET /api/team/channels",
}

func TestCtG22LazySurface(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" || logPath == "" {
		t.Skip("lazy Node: go mode with ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1, on a fresh server, only")
	}
	g21NoNode(t, logPath, "boot")
	skip := map[string]bool{}
	for _, s := range g22StillWake {
		skip[s] = true
	}
	for _, s := range strings.Split(os.Getenv("ALMA_CT_G22_SKIP"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			skip[s] = true
		}
	}
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	g21NoNode(t, logPath, "provider + thread")

	type step struct {
		name string
		do   func()
	}
	get := func(p string) step { return step{"GET " + p, func() { c.get(p) }} }
	steps := []step{
		// Start-up and the settings pages.
		get("/api/health"), get("/api/settings"), get("/api/providers"), get("/api/models"),
		get("/api/threads"), get("/api/workspaces"), get("/api/thread-labels"), get("/api/themes"),
		get("/api/custom-themes"), get("/api/update/status"), get("/api/alma/vitals"),
		{"PATCH settings", func() {
			ctPatchSettings(t, c, map[string]any{"chat": map[string]any{"defaultModel": model}})
		}},
		get("/api/tool-model"), get("/api/tool-model/memory"), get("/api/tool-cookies"),
		get("/api/secrets"), get("/api/hooks"), get("/api/hooks/path"), get("/api/prompts"),
		get("/api/prompt-apps"), get("/api/people"), get("/api/thread-briefs/config"),
		get("/api/usage/stats"), get("/api/usage/migration-status"), get("/api/rtk/stats"),
		get("/api/ptc/stats"), get("/api/data/storage"), get("/api/system/fonts"),
		get("/api/image/models"), get("/api/copilot/accounts"), get("/api/cloud-sync/state"),
		get("/api/handoff/tool-approvals"), get("/api/handoff/user-questions"), get("/api/plan-mode"),
		get("/api/project-suggestions"), get("/api/remote-hosts"), get("/api/remote-hosts/ssh-config"),
		get("/api/bun/status"), get("/api/terminal/sessions"), get("/api/worktrunk/status"),
		// Providers and models.
		{"GET provider models", func() { c.get("/api/providers/" + esc(strings.SplitN(model, ":", 2)[0]) + "/models") }},
		// Threads.
		get("/api/threads/" + esc(tid)),
		get("/api/threads/" + esc(tid) + "/messages"),
		{"PUT thread", func() { c.put("/api/threads/"+esc(tid), map[string]any{"title": "g22 audit"}) }},
		{"POST+DELETE thread", func() {
			o := ctThread(t, c, map[string]any{"model": model})
			c.del("/api/threads/" + esc(str(o["id"])))
		}},
		{"DELETE thread with its chat folder", func() { ctG22DeleteChatFolder(t, c, model) }},
		// Skills and plugins.
		get("/api/skills"), get("/api/skills-path"),
		get("/api/plugins"), get("/api/plugins-path"), get("/api/plugins/updates"),
		get("/api/plugins/updates/known"), get("/api/plugins/commands"), get("/api/plugins/ui-host"),
		get("/api/plugin-themes"), get("/api/plugin-sign-in/prompts"), get("/api/tools/list"),
		// MCP.
		get("/api/mcp-servers"), get("/api/mcp-client/status"), get("/api/mcp-client/tools"),
		get("/api/mcp-client/resources"), get("/api/mcp-client/resource-templates"),
		// Cron, heartbeat, tasks.
		get("/api/cron/jobs"), get("/api/heartbeat/config"), get("/api/heartbeat/status"),
		get("/api/loops"), get("/api/todos"), get("/api/agents"),
		get("/api/personal"), get("/api/personal/runs"), get("/api/personal/approvals"),
		// Memory.
		get("/api/memories"), get("/api/memories/archive"), get("/api/memories/stats"),
		get("/api/memories/status"), get("/api/memories/embedding-model"),
		get("/api/memories/rebuild-progress"), get("/api/memories/sleep/status"),
		get("/api/memories/sleep/runs"), get("/api/local-embeddings/models"),
		get("/api/local-embeddings/progress"),
		// Artifacts, search, references.
		get("/api/gallery/images"), get("/api/search/threads?q=g22"), get("/api/refs/kinds"),
		get("/api/refs/recent"), get("/api/refs/recipes"), get("/api/refs/scratch"),
		get("/api/refs/snippets"), get("/api/refs/search?q=g22"), get("/api/refs/time-clues"),
		get("/api/refs/graph"),
		// An upload.
		{"POST attachment", func() { mcRaw(t, "POST", "/api/attachments/file", "text/plain", []byte("g22"), nil) }},
		// Workspaces.
		{"POST+DELETE workspace", func() {
			dir := t.TempDir()
			o := c.post("/api/workspaces", map[string]any{"name": "g22", "path": dir}).Obj()
			if id := str(o["id"]); id != "" {
				c.get("/api/workspaces/" + esc(id) + "/files")
				c.del("/api/workspaces/" + esc(id))
			}
		}},
		// herdr.
		get("/api/herdr/info"), get("/api/herdr/mutes"), get("/api/herdr/pins"),
		get("/api/herdr/setup"), get("/api/herdr/computers"),
		// Speech.
		get("/api/tts/local-status"), get("/api/tts/speech/engines"),
		get("/api/tts/speech/model-status"), get("/api/whisper/models"),
		// Status pages of the services (none configured).
		get("/api/mobile/push-devices"), get("/api/mobile-relay/status"), get("/api/chrome-relay/status"),
		get("/api/browser-relay/config"), get("/api/computer-use/status"),
		get("/api/activity-recorder/status"), get("/api/activity-recorder/config"),
		get("/api/rearview/status"), get("/api/team/status"), get("/api/team/members"),
		get("/api/team/policy"), get("/api/team/drafts"), get("/api/team/channels"),
		get("/api/feishu/status"), get("/api/weixin/status"), get("/api/email/accounts"),
		get("/api/crystal/config"), get("/api/crystal/overview"), get("/api/iab/status"),
		get("/api/iab/envs"), get("/api/iab/profiles"), get("/api/pip/state"),
	}
	for _, s := range steps {
		if skip[s.name] {
			continue
		}
		s.do()
		time.Sleep(150 * time.Millisecond) // a late bridge notification lands by now
		b, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		if i := strings.Index(string(b), "[GoLazy] wake"); i >= 0 {
			line := string(b[i:])
			if j := strings.IndexByte(line, '\n'); j >= 0 {
				line = line[:j]
			}
			t.Fatalf("G22-WAKE %s => %s", s.name, line)
		}
	}
}
