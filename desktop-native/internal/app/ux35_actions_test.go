package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUx35Detect(t *testing.T) {
	dir := t.TempDir()
	w := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("package.json", `{"scripts":{"zeta":"x","test":"x","dev":"x","predev":"x","build":"x"}}`)
	w("pnpm-lock.yaml", "")
	w("Makefile", "VAR := 1\n.PHONY: all\nall: build\n\techo\nbuild:\n\tgo build\nall: again\n")
	w("go.mod", "module x\n")
	got := ux35Detect(dir)
	var cmds []string
	for _, a := range got {
		cmds = append(cmds, a.Command)
	}
	want := []string{"pnpm run dev", "pnpm run build", "pnpm run test", "pnpm run zeta", "make all", "make build", "go test ./...", "go build ./..."}
	if !reflect.DeepEqual(cmds, want) {
		t.Fatalf("got %q\nwant %q", cmds, want)
	}
	if ux35Detect("") != nil {
		t.Fatal("no folder, no actions")
	}
	os.Remove(filepath.Join(dir, "pnpm-lock.yaml"))
	w("yarn.lock", "")
	if r := ux35PackageRunner(dir); r != "yarn" {
		t.Fatalf("runner %q", r)
	}
}

func TestUx35SaveDelete(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	const p = "/proj"
	if ux35Save(p, -1, "x", "  ") {
		t.Fatal("saved an action with no command")
	}
	ux35Save(p, -1, "", "pnpm dev")
	ux35Save(p, -1, "Tests", "pnpm test")
	pr := ux35Get(p)
	pr.Last = "pnpm test"
	ux35Put(p, pr)
	if got := ux35Get(p).Actions; len(got) != 2 || got[0].Name != "pnpm dev" || got[1].Name != "Tests" {
		t.Fatalf("saved %+v", got)
	}
	ux35Save(p, 1, "Tests", "pnpm vitest")
	if pr := ux35Get(p); pr.Last != "pnpm vitest" || pr.Actions[1].Command != "pnpm vitest" {
		t.Fatalf("edit kept the old last: %+v", pr)
	}
	ux35Delete(p, 1)
	ux35Delete(p, 0)
	if _, ok := ux35Projects()[p]; ok {
		t.Fatal("an emptied project stays stored")
	}
}
