//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ctPluginMain is a fixture plugin's main.js. PID is replaced by the plugin
// id. It registers commands that exercise the plugin UI host (input box,
// progress, OAuth callback) and reports outcomes through its status bar
// item, which GET /api/plugins/ui-host shows.
const ctPluginMain = `export async function activate(context) {
  const item = context.ui.createStatusBarItem({ id: 'st', alignment: 'left', priority: 1 });
  item.text = 'ready';
  item.command = 'PID.mark';
  item.show();
  const ds = [
    context.commands.register('echo', { title: 'Echo', description: 'Echo args', handler: async (...args) => ({ args }) }),
    context.commands.register('fail', async () => { throw new Error('ct boom'); }),
    context.commands.register('mark', async () => { item.text = 'clicked'; return true; }),
    context.commands.register('ask', async () => {
      const v = await context.ui.showInputBox({ title: 'CT ask', prompt: 'p', placeholder: 'ph' });
      item.text = 'ask:' + (v === undefined ? 'cancelled' : v);
      return v === undefined ? null : v;
    }),
    context.commands.register('progress', async () => context.ui.withProgress({ title: 'CT progress', cancellable: true }, async (p, token) => {
      for (let i = 0; i < 300 && !token.isCancellationRequested; i++) await new Promise(r => setTimeout(r, 50));
      item.text = token.isCancellationRequested ? 'progress:cancelled' : 'progress:timeout';
      return item.text;
    })),
    context.commands.register('oauth', async (port) => {
      const r = await context.ui.startOAuthFlow({ authUrl: 'https://auth.invalid/authorize?state=ctstate', callbackPort: port, timeout: 30000 });
      item.text = 'oauth:' + JSON.stringify(r);
      return r;
    }),
  ];
  return { dispose() { ds.forEach(d => d.dispose()); item.dispose(); } };
}
`

// ctPluginFixture writes a plugin directory under a temp dir and returns
// its path. extra is merged into the manifest; main overrides main.js.
func ctPluginFixture(t *testing.T, id string, extra map[string]any, main string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "plugin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"id":          id,
		"name":        "CT " + id,
		"version":     "1.0.0",
		"description": "contract fixture",
		"author":      "ct",
		"main":        "main.js",
		"engines":     map[string]any{"alma": ">=0.0.1"},
		"type":        "ui",
		"permissions": []any{"notifications"},
	}
	for k, v := range extra {
		manifest[k] = v
	}
	b, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if main == "" {
		main = strings.ReplaceAll(ctPluginMain, "PID", id)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// ctInstallPlugin installs a fixture through POST /api/plugins and
// uninstalls it when the test ends.
func ctInstallPlugin(t *testing.T, c *ctClient, id string, extra map[string]any, main string) map[string]any {
	t.Helper()
	dir := ctPluginFixture(t, id, extra, main)
	p := c.post("/api/plugins", map[string]any{"sourcePath": dir}).Want(201).Obj()
	t.Cleanup(func() { c.del("/api/plugins/" + esc(id)) })
	return p
}

// ctPluginID returns a unique plugin id (lowercase, manifest-valid).
//
// The random suffix is letters only. A plugin provider's id lands in error
// text ("Provider 'plugin:<id>:mock' not found"), and the turn's retry check
// reads digits in a message as an HTTP status: a hex suffix holding "500",
// "502", "503", "504", "529" or "429" (about 1 run in 80) made that error
// retryable, so TestCtTurnPluginSet's disabled-plugin turn ended
// "Generation failed after 6 retries: …" instead of the bare error.
func ctPluginID(prefix string) string {
	return strings.ToLower(strings.ReplaceAll(prefix, "_", "-")) + "-" + strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return 'g' + (r - '0')
		}
		return r
	}, strings.TrimPrefix(uniq("x"), "x-"))
}

// ctStatusText returns the text of the fixture's status bar item, "" when
// it is not shown.
func ctStatusText(c *ctClient, pluginID string) string {
	items, _ := dig(c.get("/api/plugins/ui-host").Want(200).Obj(), "statusBar", "items").([]any)
	for _, it := range items {
		if m, ok := it.(map[string]any); ok && m["id"] == pluginID+":st" {
			return str(m["text"])
		}
	}
	return ""
}

// ctWaitStatus waits until the fixture's status bar text equals want.
func ctWaitStatus(t *testing.T, c *ctClient, pluginID, want string) {
	t.Helper()
	eventually(t, 15*time.Second, "status bar text "+want, func() bool { return ctStatusText(c, pluginID) == want })
}

// isTypeData matches {type, data} frames whose data[key] == val.
func isTypeData(typ, key string, val any) func(map[string]any) bool {
	return func(m map[string]any) bool {
		if m["type"] != typ {
			return false
		}
		d, _ := m["data"].(map[string]any)
		return d != nil && d[key] == val
	}
}
