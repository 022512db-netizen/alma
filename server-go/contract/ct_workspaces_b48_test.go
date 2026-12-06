//go:build contract

package contract

import (
	"testing"
	"time"
)

// TestCtWorkspacesB48 drives the project card and config routes (B48) with
// named resume pointers, the paths Go serves: the cleaning of every field,
// a proposal's presence rules, accept and dismiss, the config's lists and
// templates, the stored columns and workspace_updated. Node, Go, go-proxy
// and TURNS share one golden.
func TestCtWorkspacesB48(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	ws := wsDial(t, "/ws/threads")
	id := str(ctWorkspace(t, c, ctTempDir(t))["id"])
	n := newB22Norm()
	n.add(id, "<ws>")
	p := "/api/workspaces/" + esc(id)
	var lines []string
	step := func(name string, r *ctResp) {
		lines = append(lines, name+" "+itoa(r.Status)+" "+n.str(string(r.Body)))
	}
	stored := func(name string) {
		var card, cfg *string
		if err := db.QueryRow(`SELECT project_card, project_config FROM workspaces WHERE id = ?`, id).Scan(&card, &cfg); err != nil {
			t.Fatal(err)
		}
		v := func(s *string) string {
			if s == nil {
				return "null"
			}
			return n.str(*s)
		}
		lines = append(lines, name+" stored "+v(card)+" | "+v(cfg))
	}
	updated := func(name string, mark int) {
		ws.waitFor(mark, 10*time.Second, name+" workspace_updated", wsEvent("workspace_updated", id))
	}
	self := "alma://project/" + id

	// route: GET /api/workspaces/:id/project-card
	step("empty", c.get(p+"/project-card"))
	step("missing", c.get("/api/workspaces/ct-b48-none/project-card"))

	// route: PUT /api/workspaces/:id/project-card
	mark := ws.mark()
	step("put", c.put(p+"/project-card", map[string]any{
		"brief": "  ct brief  ", "focus": 5,
		"resume": []any{
			map[string]any{"uri": "  " + self + "  ", "label": "  Self  ", "note": " a note "},
			map[string]any{"uri": "not a uri", "label": "x"},
			"str", nil,
			map[string]any{"uri": "ALMA://thread/ct-b48-t/", "label": "T", "note": "   "},
		},
	}))
	updated("put", mark)
	stored("put")
	step("get", c.get(p+"/project-card"))
	step("put missing", c.put("/api/workspaces/ct-b48-none/project-card", map[string]any{"brief": "x"}))
	step("put no body", c.put(p+"/project-card", nil))
	step("put again", c.put(p+"/project-card", map[string]any{"brief": "ct brief", "focus": "ct focus",
		"resume": []any{map[string]any{"uri": self, "label": "Self"}}}))

	// route: POST /api/workspaces/:id/project-card/propose
	step("propose empty", c.post(p+"/project-card/propose", map[string]any{"brief": "  ", "reason": "r"}))
	step("propose missing", c.post("/api/workspaces/ct-b48-none/project-card/propose", map[string]any{"brief": "x"}))
	mark = ws.mark()
	step("propose null resume", c.post(p+"/project-card/propose", map[string]any{"resume": nil}))
	updated("propose", mark)
	stored("propose")
	step("propose", c.post(p+"/project-card/propose", map[string]any{
		"focus": "next focus", "reason": "  ct reason ", "source": "cli",
		"resume": []any{map[string]any{"uri": "alma://thread/ct-b48-n", "label": "Next"}},
	}))
	step("get proposal", c.get(p+"/project-card"))

	// route: POST /api/workspaces/:id/project-card/resolve-proposal
	step("resolve truthy", c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": "true"}))
	stored("dismissed")
	step("resolve none", c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": true}))
	step("resolve missing", c.post("/api/workspaces/ct-b48-none/project-card/resolve-proposal", map[string]any{"accept": true}))
	c.post(p+"/project-card/propose", map[string]any{"focus": "next focus",
		"resume": []any{map[string]any{"uri": "alma://thread/ct-b48-n", "label": "Next"}}}).Want(200)
	step("accept", c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": true}))
	stored("accepted")
	c.post(p+"/project-card/propose", map[string]any{"brief": "only brief"}).Want(200)
	step("accept brief", c.post(p+"/project-card/resolve-proposal", map[string]any{"accept": true}))

	// route: PUT /api/workspaces/:id/project-config
	mark = ws.mark()
	step("config", c.put(p+"/project-config", map[string]any{
		"preferredAgents": []any{" ct-a ", "", 3, "ct-b"}, "preferredSkills": "s",
		"defaultModel": " ct-p:ct-m ", "defaultReasoningEffort": "an effort far too long to keep", "defaultFastMode": true,
		"restricted": map[string]any{"tools": []any{"Bash"}, "models": nil, "skills": []any{}},
		"completionTemplates": []any{
			map[string]any{"name": " done ", "condition": " tests pass "},
			map[string]any{"name": "", "condition": "c"}, "x", nil,
		},
		"updatedAt": "old", "extra": true,
	}))
	updated("config", mark)
	stored("config")
	step("config null restricted", c.put(p+"/project-config", map[string]any{"restricted": nil, "completionTemplates": "x", "defaultFastMode": "yes"}))
	step("config no body", c.put(p+"/project-config", nil))
	step("config missing", c.put("/api/workspaces/ct-b48-none/project-config", map[string]any{}))
	step("get all", c.get(p+"/project-card"))

	if ctServer() == "go" && b24HasLog(t) {
		needle := "[workspaces-b48] PUT project_config on " + id + " in Go"
		eventually(t, 10*time.Second, needle, func() bool { return b27Count(t, 0, needle) >= 1 })
	}
	goldenCompare(t, "workspaces_b48.golden", lines)
}
