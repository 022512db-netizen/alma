package threadshttp

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yetone/alma/server-go/internal/dbrow"
	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

// PromptAppsGroup is promptapps.Group: POST /api/prompt-apps/:id/execute
// (B96) is that group's route, served here because it creates a thread
// and broadcasts thread_created.
const PromptAppsGroup = "prompt-apps"

// RegisterPromptAppExecute adds POST /api/prompt-apps/:id/execute
// (executePromptApp). It needs DataDir (the default workspace's path).
func RegisterPromptAppExecute(r *router.Registry, s *Service) {
	r.Handle(http.MethodPost, "/api/prompt-apps/:id/execute", PromptAppsGroup, true, s.executePromptApp)
}

// promptAppTable is the prompt_apps row as getPromptAppById selects it
// (every column, so a value Drizzle would fail to map defers here too).
var promptAppTable = &dbrow.Table{Name: "prompt_apps", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "name", Name: "name", Kind: dbrow.Text, NotNull: true},
	{Key: "description", Name: "description", Kind: dbrow.Text},
	{Key: "icon", Name: "icon", Kind: dbrow.Text},
	{Key: "promptTemplate", Name: "prompt_template", Kind: dbrow.Text, NotNull: true},
	{Key: "placeholders", Name: "placeholders", Kind: dbrow.JSON, NotNull: true},
	{Key: "model", Name: "model", Kind: dbrow.Text},
	{Key: "tools", Name: "tools", Kind: dbrow.JSON},
	{Key: "reasoningEffort", Name: "reasoning_effort", Kind: dbrow.Text},
	{Key: "expectsImageResult", Name: "expects_image_result", Kind: dbrow.Bool, NotNull: true},
	{Key: "isIncognito", Name: "is_incognito", Kind: dbrow.Bool, NotNull: true},
	{Key: "enabled", Name: "enabled", Kind: dbrow.Bool, NotNull: true},
	{Key: "shortcut", Name: "shortcut", Kind: dbrow.Text},
	{Key: "windowWidth", Name: "window_width", Kind: dbrow.Int},
	{Key: "windowHeight", Name: "window_height", Kind: dbrow.Int},
	{Key: "fontSize", Name: "font_size", Kind: dbrow.Int},
	{Key: "sortOrder", Name: "sort_order", Kind: dbrow.Int, NotNull: true},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
	{Key: "updatedAt", Name: "updated_at", Kind: dbrow.Text, NotNull: true},
}}

// promptAppExecTable is the prompt_app_executions row Drizzle returns.
var promptAppExecTable = &dbrow.Table{Name: "prompt_app_executions", Cols: []dbrow.Col{
	{Key: "id", Name: "id", Kind: dbrow.Text, NotNull: true},
	{Key: "promptAppId", Name: "prompt_app_id", Kind: dbrow.Text, NotNull: true},
	{Key: "threadId", Name: "thread_id", Kind: dbrow.Text},
	{Key: "inputValues", Name: "input_values", Kind: dbrow.JSON, NotNull: true},
	{Key: "generatedPrompt", Name: "generated_prompt", Kind: dbrow.Text, NotNull: true},
	{Key: "attachmentCount", Name: "attachment_count", Kind: dbrow.Int},
	{Key: "createdAt", Name: "created_at", Kind: dbrow.Text, NotNull: true},
}}

// jsSpaceClass is JS `\s` (no /u flag: the same set).
const jsSpaceClass = `[\t\n\v\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

// placeholderRe is executePromptApp's
// /(?:\{\{|｛｛)\s*KEY\s*(?:\}\}|｝｝)/g for one input key.
func placeholderRe(key string) *regexp.Regexp {
	return regexp.MustCompile(`(?:\{\{|｛｛)` + jsSpaceClass + `*` + regexp.QuoteMeta(key) + jsSpaceClass + `*(?:\}\}|｝｝)`)
}

// fillPromptTemplate is executePromptApp's loop over Object.entries(
// inputValues): each key's placeholders, in key order, become the value
// (booleans Yes/No, the rest String(value)). ok=false when a value holds
// a `$` (String.prototype.replace's patterns).
func fillPromptTemplate(template string, inputs *jsonx.Object) (string, bool) {
	out := template
	if inputs == nil {
		return out, true
	}
	for _, k := range inputs.Keys() {
		var with string
		switch v := inputs.Val(k).(type) {
		case bool:
			with = "No"
			if v {
				with = "Yes"
			}
		default:
			with = jsonx.ToString(v)
		}
		if strings.Contains(with, "$") {
			return "", false
		}
		out = placeholderRe(k).ReplaceAllLiteralString(out, with)
	}
	return out, true
}

// attachmentCountArg is `attachmentCount || 0` as better-sqlite3 binds it;
// ok=false for a truthy value that is not a safe integer (a REAL or TEXT
// in an integer column).
func attachmentCountArg(v any) (int64, bool) {
	if !jsonx.Truthy(v) {
		return 0, true
	}
	n, err := dbrow.ToDriver(dbrow.Col{Kind: dbrow.Int}, v)
	if err != nil {
		return 0, false
	}
	return n.(int64), true
}

func (s *Service) executePromptApp(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	in, ok := jsonBody(r, body, over)
	if !ok || s.DataDir == "" {
		return httpx.ErrDefer
	}
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	id := router.Param(r, "id")
	app, err := promptAppTable.One(db, `WHERE "id" = ?`, id)
	if err != nil {
		return httpx.ErrDefer
	}
	if app == nil {
		httpx.Error(w, r, http.StatusNotFound, "Prompt app not found")
		return nil
	}

	// inputValues || {}: anything truthy but a plain object (a string's
	// characters, an array's indices) is Node's.
	var inputs *jsonx.Object
	if raw := in.Val("inputValues"); jsonx.Truthy(raw) {
		if inputs, ok = jsonx.AsObject(raw); !ok {
			return httpx.ErrDefer
		}
	}
	template, _ := app.Val("promptTemplate").(string)
	prompt, ok := fillPromptTemplate(template, inputs)
	if !ok {
		return httpx.ErrDefer
	}
	attachments, ok := attachmentCountArg(in.Val("attachmentCount"))
	if !ok {
		return httpx.ErrDefer
	}
	stored := inputs
	if stored == nil {
		stored = jsonx.NewObject()
	}

	// createThreadWithPromptApp's options, each `x || undefined`, then the
	// insert's `|| null` / `|| 'medium'` / `|| false`.
	var modelArg, toolsArg any
	if m := app.Val("model"); jsonx.Truthy(m) {
		if _, ok := m.(string); !ok {
			return httpx.ErrDefer // a number in a text column: better-sqlite3's coercion
		}
		modelArg = m
	}
	if t := app.Val("tools"); jsonx.Truthy(t) {
		toolsArg = jsonx.MarshalString(t)
	}
	effort := "medium"
	if e := app.Val("reasoningEffort"); jsonx.Truthy(e) {
		if effort, ok = e.(string); !ok {
			return httpx.ErrDefer
		}
	}
	if _, ok := app.Val("name").(string); !ok {
		return httpx.ErrDefer
	}
	incognito := int64(0)
	if app.Val("isIncognito") == true {
		incognito = 1
	}

	var thread, execution *jsonx.Object
	if err := writeTx(r.Context(), db, func(tx *sql.Tx) error {
		// getOrCreateDefaultWorkspace: the row at userData/workspaces/default.
		// Creating it (a directory and a row) is Node's.
		var wsID string
		err := tx.QueryRow(`SELECT "id" FROM "workspaces" WHERE "path" = ? LIMIT 1`,
			filepath.Join(s.DataDir, "workspaces", "default")).Scan(&wsID)
		if err != nil {
			return errDefer
		}
		tid := dbrow.NewID()
		now := dbrow.Now()
		if _, err := tx.Exec(`INSERT INTO "chat_threads" ("id", "title", "model", "tools", "tools_compact_view", "prompt_app_id", "workspace_id", "artifact_workspace_id", "is_generating", "is_favorited", "is_favorite_pinned", "favorite_pinned_order", "sidebar_pin_slot", "is_incognito", "enable_artifacts", "parent_thread_id", "reasoning_effort", "fast_mode", "skill_ids", "metadata", "created_at", "updated_at")
			VALUES (?, ?, ?, ?, NULL, ?, ?, NULL, 0, 0, 0, NULL, NULL, ?, 0, NULL, ?, NULL, NULL, '{}', ?, ?)`,
			tid, app.Val("name"), modelArg, toolsArg, id, wsID, incognito, effort, now, now); err != nil {
			return err
		}
		if thread, err = threadsTable.One(tx, `WHERE "id" = ?`, tid); err != nil || thread == nil {
			return errDefer
		}
		eid := dbrow.NewID()
		if _, err := tx.Exec(`INSERT INTO "prompt_app_executions" ("id", "prompt_app_id", "thread_id", "input_values", "generated_prompt", "attachment_count", "created_at") VALUES (?, ?, ?, ?, ?, ?, ?)`,
			eid, id, tid, jsonx.MarshalString(stored), prompt, attachments, dbrow.Now()); err != nil {
			return err
		}
		if execution, err = promptAppExecTable.One(tx, `WHERE "id" = ?`, eid); err != nil || execution == nil {
			return errDefer
		}
		return nil
	}); err != nil {
		return err
	}
	s.broadcast(r.Context(), "thread_created", thread)
	out := jsonx.NewObject()
	out.Set("execution", execution)
	out.Set("thread", thread)
	out.Set("generatedPrompt", prompt)
	httpx.JSON(w, r, http.StatusCreated, out)
	return nil
}
