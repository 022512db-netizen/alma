package providers

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G398: an ACP provider's test runs through the ACPTest hook (the Go ACP
// host) and answers as testProvider's ACP branch.
func TestG398ACPTest(t *testing.T) {
	r, _ := testRig(t)
	r.insert(t, map[string]any{"id": "a1", "type": "acp", "apiKey": "", "acpCommand": "codex-acp"})
	r.insert(t, map[string]any{"id": "nocmd", "type": "acp", "apiKey": "", "acpCommand": ""})
	var models int
	var runErr error
	var seen []string
	prepared := true
	r.svc.ACPTest = func(_ context.Context, _ *sql.DB, row *jsonx.Object) (func() (int, error), bool) {
		seen = append(seen, row.Val("id").(string)+"|"+row.Val("acpCommand").(string))
		if !prepared {
			return nil, false
		}
		return func() (int, error) { return models, runErr }, true
	}
	post := func(id string) (int, string, error) {
		w, err := r.do(t, "POST", "/api/providers/"+id+"/test", `{}`)
		return w.Code, strings.TrimSpace(w.Body.String()), err
	}
	for _, c := range []struct {
		models int
		err    error
		want   string
	}{
		{3, nil, `{"success":true,"latencyMs":7}`},
		{0, nil, `{"success":true,"latencyMs":7,"error":"No models discovered"}`},
		{0, errors.New(`"codex-acp" failed to start: Error: no key`), `{"success":false,"error":"\"codex-acp\" failed to start: Error: no key","latencyMs":7}`},
	} {
		models, runErr = c.models, c.err
		if code, got, err := post("a1"); code != 200 || got != c.want || err != nil {
			t.Errorf("%d %v: %d %s %v", c.models, c.err, code, got, err)
		}
	}
	if code, got, _ := post("nocmd"); code != 400 || got != `{"error":"ACP command is required"}` {
		t.Errorf("no command: %d %s", code, got)
	}
	if len(seen) != 3 || seen[0] != "a1|codex-acp" {
		t.Errorf("hook saw %v", seen)
	}
	// A provider the hook does not take, no hook, the kill switch: Node's.
	prepared = false
	if _, _, err := post("a1"); httpx.DeferWhy(err) != "acp provider" {
		t.Errorf("not prepared: %v", err)
	}
	prepared = true
	t.Setenv("ALMA_NODE_ACP_TEST", "1")
	if _, _, err := post("a1"); httpx.DeferWhy(err) != "acp provider" {
		t.Errorf("kill switch: %v", err)
	}
	t.Setenv("ALMA_NODE_ACP_TEST", "")
	r.svc.ACPTest = nil
	if _, _, err := post("a1"); httpx.DeferWhy(err) != "acp provider" {
		t.Errorf("no hook: %v", err)
	}
}
