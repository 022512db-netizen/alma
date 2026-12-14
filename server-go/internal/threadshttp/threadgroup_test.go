package threadshttp

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestThreadGroupCreateAndBranch(t *testing.T) {
	db, reg, _ := setupB22(t, &fakeNode{})

	// Create a thread with a valid threadGroup.
	created := routetest.Obj(t, reg, "POST", "/api/threads",
		`{"title":"Captain","noProject":true,"threadGroup":{"id":"grp_mu","name":"  Mu 编辑与文档组件\n"}}`, 201)
	threadID, _ := created.Val("id").(string)
	meta, _ := jsonx.AsObject(created.Val("metadata"))
	tg, _ := jsonx.AsObject(meta.Val("threadGroup"))
	if tg == nil || tg.Val("id") != "grp_mu" || tg.Val("name") != "Mu 编辑与文档组件" {
		t.Fatalf("unexpected threadGroup on create: %s", created.String())
	}

	// Invalid threadGroup id is ignored rather than failing creation.
	createdBad := routetest.Obj(t, reg, "POST", "/api/threads",
		`{"title":"Plain","noProject":true,"threadGroup":{"id":"bad id!","name":"Nope"}}`, 201)
	metaBad, _ := jsonx.AsObject(createdBad.Val("metadata"))
	if metaBad != nil && metaBad.Has("threadGroup") {
		t.Fatalf("expected invalid threadGroup to be ignored, got %s", metaBad.String())
	}

	// Branching a grouped thread inherits metadata.threadGroup (and PUT metadata preserves it).
	row(t, db, "m1", threadID, "", t0, userHello)
	routetest.Obj(t, reg, "PUT", "/api/threads/"+threadID,
		`{"metadata":{"activePath":["m1"],"_activePathRebuilt":true,"chronology":{"firstUserMessageAt":"2026-01-01T00:00:00.000Z","lastUserMessageAt":"2026-01-01T00:00:00.000Z","coverage":"active-path"}},"skipUpdatedAt":true}`, 200)
	brThread := routetest.Obj(t, reg, "POST", "/api/threads/"+threadID+"/branch",
		`{"targetMessageId":"m1"}`, 201)
	brMeta, _ := jsonx.AsObject(brThread.Val("metadata"))
	brTG, _ := jsonx.AsObject(brMeta.Val("threadGroup"))
	if brTG == nil || brTG.Val("id") != "grp_mu" || brTG.Val("name") != "Mu 编辑与文档组件" {
		t.Fatalf("expected branch to inherit threadGroup, got %s", brThread.String())
	}
}
