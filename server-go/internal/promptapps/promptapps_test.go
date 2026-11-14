package promptapps

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

const schema = `
CREATE TABLE chat_threads (id TEXT PRIMARY KEY, prompt_app_id TEXT REFERENCES prompt_apps(id) ON DELETE SET NULL);
CREATE TABLE prompt_apps (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, description TEXT, icon TEXT, prompt_template TEXT NOT NULL,
	placeholders TEXT NOT NULL DEFAULT '[]', model TEXT, enabled INTEGER NOT NULL DEFAULT 1, shortcut TEXT,
	sort_order INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
	tools TEXT, reasoning_effort TEXT, expects_image_result INTEGER NOT NULL DEFAULT 0,
	is_incognito INTEGER NOT NULL DEFAULT 0, window_width INTEGER, window_height INTEGER, font_size INTEGER);
CREATE TABLE prompt_app_executions (
	id TEXT PRIMARY KEY, prompt_app_id TEXT NOT NULL, thread_id TEXT, input_values TEXT NOT NULL,
	generated_prompt TEXT NOT NULL, attachment_count INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL,
	FOREIGN KEY (prompt_app_id) REFERENCES prompt_apps(id) ON DELETE CASCADE,
	FOREIGN KEY (thread_id) REFERENCES chat_threads(id) ON DELETE SET NULL);`

func setup(t *testing.T) (*router.Registry, *sql.DB) {
	db := routetest.DB(t, schema)
	reg := router.New("")
	(&Service{DB: func() *sql.DB { return db }}).Register(reg)
	return reg, db
}

func TestCreateDefaultsAndKeyOrder(t *testing.T) {
	reg, _ := setup(t)
	w, err := routetest.Do(t, reg, "POST", "/api/prompt-apps", `{"name":"A","promptTemplate":"hi {{x}}","tools":"__auto__","description":"","enabled":false}`)
	if err != nil || w.Code != 201 {
		t.Fatalf("create: %v %d %s", err, w.Code, w.Body)
	}
	o, _ := jsonx.AsObject(mustParse(t, w.Body.String()))
	want := "id,name,description,icon,promptTemplate,placeholders,model,tools,reasoningEffort,expectsImageResult,isIncognito,enabled,shortcut,windowWidth,windowHeight,fontSize,sortOrder,createdAt,updatedAt"
	if got := strings.Join(o.Keys(), ","); got != want {
		t.Fatalf("keys %s", got)
	}
	if o.Val("tools") != "__auto__" || o.Val("description") != nil || o.Val("enabled") != false ||
		o.Val("expectsImageResult") != false || o.Val("sortOrder") != 0.0 || jsonx.MarshalString(o.Val("placeholders")) != "[]" {
		t.Fatalf("row %s", jsonx.MarshalString(o))
	}
	o2 := routetest.Obj(t, reg, "POST", "/api/prompt-apps", `{"name":"B","promptTemplate":"t"}`, 201)
	if o2.Val("sortOrder") != 1.0 || o2.Val("enabled") != true {
		t.Fatalf("second %s", jsonx.MarshalString(o2))
	}
	e := routetest.Obj(t, reg, "POST", "/api/prompt-apps", `{"name":"","promptTemplate":"t"}`, 400)
	if e.Val("error") != "Missing required fields: name and promptTemplate" {
		t.Fatal(e)
	}
	if _, err := routetest.Do(t, reg, "POST", "/api/prompt-apps", `{"name":"C","promptTemplate":"t","icon":5}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatalf("numeric icon: %v", err)
	}
}

func TestUpdateDeleteCascade(t *testing.T) {
	reg, db := setup(t)
	o := routetest.Obj(t, reg, "POST", "/api/prompt-apps", `{"name":"A","promptTemplate":"t"}`, 201)
	id := o.Val("id").(string)
	u := routetest.Obj(t, reg, "PUT", "/api/prompt-apps/"+id, `{"isIncognito":1,"windowWidth":640,"bogus":true}`, 200)
	if u.Val("isIncognito") != true || u.Val("windowWidth") != 640.0 {
		t.Fatalf("update %s", jsonx.MarshalString(u))
	}
	if _, err := routetest.Do(t, reg, "PUT", "/api/prompt-apps/"+id, `{"id":"x"}`); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("id in body must defer")
	}
	routetest.Obj(t, reg, "PUT", "/api/prompt-apps/nope", `{"name":"x"}`, 404)

	db.Exec(`INSERT INTO chat_threads (id, prompt_app_id) VALUES ('t1', ?)`, id)
	db.Exec(`INSERT INTO prompt_app_executions VALUES ('e1', ?, 't1', '{"a":1}', 'p', 0, '2024-01-01'), ('e2', ?, NULL, '{}', 'p', 2, '2024-01-02')`, id, id)
	list := routetest.Want(t, reg, "GET", "/api/prompt-apps/"+id+"/executions?limit=1", "", 200).([]any)
	if len(list) != 1 || list[0].(*jsonx.Object).Val("id") != "e2" {
		t.Fatalf("executions %s", jsonx.MarshalString(list))
	}
	if all := routetest.Want(t, reg, "GET", "/api/prompt-apps/"+id+"/executions?limit=0", "", 200).([]any); len(all) != 2 {
		t.Fatal("limit=0 is no limit")
	}
	if _, err := routetest.Do(t, reg, "GET", "/api/prompt-apps/"+id+"/executions?limit=1x", ""); !errors.Is(err, httpx.ErrDefer) {
		t.Fatal("parseInt junk must defer")
	}
	ex := routetest.Obj(t, reg, "GET", "/api/prompt-app-executions/e1", "", 200)
	if jsonx.MarshalString(ex.Val("inputValues")) != `{"a":1}` {
		t.Fatal(ex)
	}
	if w, _ := routetest.Do(t, reg, "DELETE", "/api/prompt-app-executions/e1", ""); w.Code != 204 {
		t.Fatal(w.Code)
	}
	routetest.Obj(t, reg, "DELETE", "/api/prompt-app-executions/e1", "", 404)

	if w, _ := routetest.Do(t, reg, "DELETE", "/api/prompt-apps/"+id, ""); w.Code != 204 {
		t.Fatal(w.Code)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM prompt_app_executions`).Scan(&n)
	var pa sql.NullString
	db.QueryRow(`SELECT prompt_app_id FROM chat_threads WHERE id='t1'`).Scan(&pa)
	if n != 0 || pa.Valid {
		t.Fatalf("cascade: %d executions, thread prompt_app_id %v", n, pa)
	}
	routetest.Obj(t, reg, "DELETE", "/api/prompt-apps/"+id, "", 404)
}

func TestReorder(t *testing.T) {
	reg, _ := setup(t)
	a := routetest.Obj(t, reg, "POST", "/api/prompt-apps", `{"name":"A","promptTemplate":"t"}`, 201).Val("id").(string)
	b := routetest.Obj(t, reg, "POST", "/api/prompt-apps", `{"name":"B","promptTemplate":"t"}`, 201).Val("id").(string)
	routetest.Obj(t, reg, "PUT", "/api/prompt-apps/reorder", `{"orderedIds":["`+b+`","`+a+`"]}`, 200)
	list := routetest.Want(t, reg, "GET", "/api/prompt-apps", "", 200).([]any)
	if list[0].(*jsonx.Object).Val("id") != b {
		t.Fatal("order")
	}
	routetest.Obj(t, reg, "PUT", "/api/prompt-apps/reorder", `{"orderedIds":"x"}`, 400)
}

func mustParse(t *testing.T, s string) any {
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}
