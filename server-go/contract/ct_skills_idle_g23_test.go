//go:build contract

package contract

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// G23: the skill writes of a lazy launch. POST /api/skills/refresh (which
// `alma skill create` ends with) and DELETE /api/skills/:id used to wake
// Node for the reference-index half of their effect: reindexSkillBodies
// after the refresh, indexBodyReferences(skill URI, ”) for the deleted
// skill. While Node is idle Go writes those reference_links rows itself.
// The rows are pinned in every mode, so node mode shows they are Node's:
// the distinct references in order, each with its first label, the
// skill's own URI left out, thread_id NULL; a refresh after an edit
// replaces them; a delete removes them. Once Node is woken, the same
// writes go through it again.
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtSkillsIdleG23$' sh server-go/scripts/contract.sh go
func TestCtSkillsIdleG23(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	ctSkillsCleanup(t, c)
	root := ctPersonalSkillsPath(t, c)
	u := uniq("g23k")
	name := u + "-skill"
	from := "alma://skill/" + name
	t.Cleanup(func() { ctExec(t, db, `DELETE FROM reference_links WHERE from_uri IN (?, ?)`, from, from+"-2") })

	rows := func(uri string) []string {
		r, err := db.Query(`SELECT to_uri, to_kind, label, IFNULL(thread_id, '<null>'), IFNULL(message_id, '<null>'), role, source FROM reference_links WHERE from_uri = ? ORDER BY rowid`, uri)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		var out []string
		for r.Next() {
			v := make([]string, 7)
			p := make([]any, 7)
			for i := range v {
				p[i] = &v[i]
			}
			if err := r.Scan(p...); err != nil {
				t.Fatal(err)
			}
			out = append(out, strings.Join(v, "|"))
		}
		return out
	}
	want := func(what, uri string, w ...string) {
		t.Helper()
		var got []string
		ok := false
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if got = rows(uri); slices.Equal(got, w) {
				ok = true
				break
			}
		}
		if !ok {
			t.Fatalf("%s: reference_links from %s\n got %q\nwant %q", what, uri, got, w)
		}
	}
	ta, tb := "alma://thread/"+u+"-a", "alma://thread/"+u+"-b"
	row := func(to, label string) string { return to + "|thread|" + label + "|<null>|<null>|body|body" }

	dir := ctWriteSkill(t, root, u, ctSkillMD(name, "G23 idle skill", "",
		"Use @[Notes]("+ta+") then @[Again]("+ta+"), @[B]("+tb+") and @[Me]("+from+").\n"))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	want("refresh", from, row(ta, "Notes"), row(tb, "B"))

	// An edit, then a refresh: the rows are replaced.
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(ctSkillMD(name, "G23 idle skill", "", "Now only @[B2]("+tb+").\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	want("refresh after an edit", from, row(tb, "B2"))

	// The delete takes the body links with it.
	c.del("/api/skills/" + esc(ctSkillID(dir))).Want(204)
	want("delete", from, []string(nil)...)

	if fresh && logPath != "" {
		g21NoNode(t, logPath, "skill writes")
	}

	// Node up: a refresh indexes through it.
	ctG22WakeNode(c)
	ctWriteSkill(t, root, u+"-2", ctSkillMD(name+"-2", "G23 idle skill 2", "", "See @[A]("+ta+").\n"))
	c.post("/api/skills/refresh", map[string]any{}).Want(200)
	want("refresh with Node up", from+"-2", row(ta, "A"))
	want("the deleted skill after Node's start", from, []string(nil)...)
}
