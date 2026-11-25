//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// G22: reads a lazy Go server answers while Node is idle — taskManager's
// records (tasks.json under the sandbox HOME), the thread loops, the
// local-embedding progress, the whisper models (their directory made as
// Node's constructor makes it), the speech engines (a fresh speech runtime)
// and the local TTS status (the child's paths from Go), the Chrome relay's
// and Computer Use's status (the bundled extension and the helper found
// from the child's paths), the recorder's default config and the team reads
// of a server in no team, the plugin reads with no plugin installed, the
// tools list, and the cron, heartbeat and personal reads of services Node
// starts at boot (no job, the heartbeat off, no personal state). Each answer must be Node's, byte for byte, once a route only
// Node serves woke it. Run alone on a fresh lazy server the first
// answers are Go's:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG22IdleReads$' sh server-go/scripts/contract.sh go
func TestCtG22IdleReads(t *testing.T) {
	c := newClient(t)
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		t.Skip("ALMA_CT_DATA is not set")
	}
	// contract.sh seeds tasks.json with running and created tasks for
	// TestCtAgentsB35: Node's startup cleanup marks those, so their reads are
	// Node's. Run alone on a fresh lazy server, before Node loaded the file,
	// the test puts its own settled records there (and the seed back after).
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	if fresh {
		tasks := filepath.Join(filepath.Dir(data), ".config", "alma", "tasks", "tasks.json")
		rec := `[{"id":"g22-a","status":"completed","prompt":"say hi","subagentType":"general","2":"two","result":{"success":true,"result":"hi \u2603","completedAt":"2026-11-25T00:00:00.000Z"},"messages":[{"role":"user","content":"say hi"}],"createdAt":1764028800000,"updatedAt":"2026-11-25T00:00:01.000Z"},` +
			`{"id":"g22-b","status":"failed","n":1.5e300,"neg":-0,"updatedAt":1764028900000.7,"messages":[]},{"id":""},{"other":true},` +
			`{"id":"g22-a","status":"completed","prompt":"replaced","updatedAt":"2026-11-25T00:00:02.000Z","messages":[]}]`
		ctG22SwapFile(t, tasks, []byte(rec))
	}

	paths := []string{
		"/api/agents/tasks/g22-a", "/api/agents/tasks/g22-b", "/api/agents/tasks/none",
		"/api/loops", "/api/local-embeddings/progress", "/api/whisper/models",
		"/api/tts/speech/engines", "/api/tts/local-status",
		"/api/chrome-relay/status", "/api/computer-use/status", "/api/activity-recorder/config",
		"/api/team/channels", "/api/team/channels/g22/messages", "/api/team/files/g22.txt",
		"/api/team/search?q=g22", "/api/team/policy", "/api/team/members", "/api/team/drafts",
		"/api/plugin-sign-in/prompts", "/api/plugins/ui-host", "/api/plugins/commands", "/api/plugin-themes",
		"/api/plugins", "/api/plugins/updates/known", "/api/plugins/updates", "/api/tools/list",
		"/api/cron/jobs", "/api/heartbeat/config", "/api/heartbeat/status", "/api/personal", "/api/personal/approvals",
	}
	first := map[string]*ctResp{}
	for _, p := range paths {
		first[p] = c.get(p)
	}
	agents := c.get("/api/agents")
	if log := os.Getenv("ALMA_CT_SERVER_LOG"); fresh && log != "" {
		g21NoNode(t, log, "idle reads")
	}
	ctG22WakeNode(c)
	for _, p := range paths {
		second := c.get(p)
		if first[p].Status != second.Status || string(first[p].Body) != string(second.Body) {
			t.Fatalf("%s: idle %d %s, Node's %d %s", p, first[p].Status, first[p].Body, second.Status, second.Body)
		}
	}
	if !fresh {
		return // /api/agents lists live tasks: an earlier test's may settle between the reads
	}
	again := c.get("/api/agents")
	if agents.Status != again.Status || string(agents.Body) != string(again.Body) {
		t.Fatalf("/api/agents: idle %d %.600s, Node's %d %.600s", agents.Status, agents.Body, again.Status, again.Body)
	}
}

// ctG22SwapFile puts body at p for the test and the old file (or none)
// back after it.
func ctG22SwapFile(t *testing.T, p string, body []byte) {
	t.Helper()
	old, err := os.ReadFile(p)
	had := err == nil
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			os.WriteFile(p, old, 0o644)
		} else {
			os.Remove(p)
		}
	})
}

// ctG22SettledTasks drops the seed's running and created tasks from
// tasks.json for a fresh lazy run alone, so the agents reads are Go's.
func ctG22SettledTasks(t *testing.T) {
	t.Helper()
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		return
	}
	p := filepath.Join(filepath.Dir(data), ".config", "alma", "tasks", "tasks.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var all []map[string]any
	if json.Unmarshal(b, &all) != nil {
		return
	}
	kept := []map[string]any{}
	for _, r := range all {
		if st, _ := r["status"].(string); st != "running" && st != "created" {
			kept = append(kept, r)
		}
	}
	nb, _ := json.Marshal(kept)
	ctG22SwapFile(t, p, nb)
}

// ctG22WakeNode starts a lazy Node child (and waits for it): a route no
// Go handler knows goes to Node through the proxy, which wakes it.
func ctG22WakeNode(c *ctClient) {
	c.get("/api/ct-g22-wake-node")
}
