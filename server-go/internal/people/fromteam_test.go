package people

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
	"github.com/yetone/alma/server-go/internal/routetest"
)

func TestB64CleanName(t *testing.T) {
	for in, want := range map[string]string{
		"Ann":              "Ann",
		"  a/b:c  d\t ":    "a b c d",
		`x*?"<>|y`:         "x y",
		"\u00a0Bo\ufeffb ": "Bo b",
		`\/`:               "",
		"..":               "..",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestB64FromTeam(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "people")
	hash := strings.Repeat("ab", 32)
	read := `{"hosting":true,"member":false,"value":{"organizer":{"id":"organizer","name":"Crew","avatar":null},` +
		`"members":[{"id":"m1","name":"Ann / Lee","avatar":"` + hash + `","status":"active","online":false},` +
		`{"id":"m2","name":"..","avatar":"https://x/y.png"}]}}`
	var fetched []string
	s := &Service{
		Dir: func() (string, error) { return dir, nil },
		Team: func(_ context.Context, what string, _ map[string]string) (*jsonx.Object, error) {
			if what != "members" {
				t.Fatalf("read %q", what)
			}
			v, err := jsonx.Parse([]byte(read))
			o, _ := jsonx.AsObject(v)
			return o, err
		},
		Fetch: func(_ context.Context, u string) ([]byte, bool) {
			fetched = append(fetched, u)
			return []byte("JPG"), true
		},
	}
	reg := router.New("")
	s.Register(reg)
	post := func(body string, status int) *jsonx.Object {
		t.Helper()
		return routetest.Obj(t, reg, "POST", "/api/people/from-team", body, status)
	}

	if e := post(`{"memberId":1}`, 400); e.Val("error") != "memberId required" {
		t.Fatal(jsonx.MarshalString(e))
	}
	if e := post(`{"memberId":"nope"}`, 404); e.Val("error") != "No such member" {
		t.Fatal(jsonx.MarshalString(e))
	}
	if e := post(`{"memberId":"m2"}`, 400); e.Val("error") != "The member has no usable name" {
		t.Fatal(jsonx.MarshalString(e))
	}
	p := post(`{"memberId":"m1","name":"   "}`, 200)
	if got := jsonx.MarshalString(p); got != `{"person":{"name":"Ann Lee","content":"Member of the \"Crew\" team.\n","frontmatter":{"team_member_id":"m1","team":"Crew"},"hasAvatar":true},"created":true}` {
		t.Fatal(got)
	}
	if len(fetched) != 1 || fetched[0] != GravatarBase+hash+"?s=256&d=404" {
		t.Fatalf("fetched %v", fetched)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Ann Lee.avatar.team.jpg")); string(b) != "JPG" {
		t.Fatalf("avatar %q", b)
	}
	// Again: the notes and frontmatter order are kept, the avatar is not
	// fetched a second time.
	os.WriteFile(filepath.Join(dir, "Ann Lee.md"), []byte("---\nrole: \"x\"\nteam_member_id: \"old\"\n---\nNotes"), 0o644)
	p = post(`{"memberId":"m1"}`, 200)
	if got := jsonx.MarshalString(p); got != `{"person":{"name":"Ann Lee","content":"Notes","frontmatter":{"role":"x","team_member_id":"m1","team":"Crew"},"hasAvatar":true},"created":false}` {
		t.Fatal(got)
	}
	if len(fetched) != 1 {
		t.Fatalf("fetched again %v", fetched)
	}
	p = post(`{"memberId":"organizer","name":" Boss: one "}`, 200)
	if p.Val("created") != true || p.Val("person").(*jsonx.Object).Val("name") != "Boss one" {
		t.Fatal(jsonx.MarshalString(p))
	}

	// A team named apart from its organizer.
	read = `{"hosting":true,"member":false,"value":{"organizer":{"id":"organizer","name":"Org","avatar":null},` +
		`"members":[{"id":"m3","name":"Cy","avatar":null}],"teamName":"Night Shift"}}`
	p = post(`{"memberId":"m3"}`, 200)
	if got := jsonx.MarshalString(p); got != `{"person":{"name":"Cy","content":"Member of the \"Night Shift\" team.\n","frontmatter":{"team_member_id":"m3","team":"Night Shift"},"hasAvatar":false},"created":true}` {
		t.Fatal(got)
	}

	read = `{"hosting":false,"member":false}`
	if e := post(`{"memberId":"m1"}`, 409); e.Val("error") != "Not in a team" {
		t.Fatal(jsonx.MarshalString(e))
	}
	for _, rd := range []string{
		`{"hosting":false,"member":true}`,
		`{"hosting":true,"member":false,"error":{"status":500,"message":"x"}}`,
		`{"hosting":true,"member":false,"value":{"organizer":{"id":"organizer","name":3,"avatar":null},"members":[]}}`,
	} {
		read = rd
		if _, err := routetest.Do(t, reg, "POST", "/api/people/from-team", `{"memberId":"m1"}`); !errors.Is(err, httpx.ErrDefer) {
			t.Fatalf("%s: %v", rd, err)
		}
	}
}
