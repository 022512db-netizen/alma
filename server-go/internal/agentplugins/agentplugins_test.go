package agentplugins

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func plugin(t *testing.T, home, dir, name string) string {
	root := filepath.Join(Dir(home), dir)
	write(t, filepath.Join(root, "plugin.json"), `{"$schema":"https://agent-plugins.org/schemas/1.0.0/plugin.schema.json","name":"`+name+`"}`)
	return root
}

func TestListAndSkillDirs(t *testing.T) {
	home := t.TempDir()
	a := plugin(t, home, "a", "acme-tools")
	write(t, filepath.Join(a, "skills", "x", "SKILL.md"), "---\nname: x\ndescription: d\n---\nbody")
	plugin(t, home, "b", "Bad--Name")
	write(t, filepath.Join(Dir(home), "c", "plugin.json"), `{"name":"no-schema"}`)
	plugin(t, home, "d", "no-skills")
	got := List(home)
	if len(got) != 2 || got[0].Name != "acme-tools" || got[1].Name != "no-skills" {
		t.Fatalf("List = %+v", got)
	}
	dirs := SkillDirs(home)
	if len(dirs) != 1 || dirs[0] != filepath.Join(a, "skills") {
		t.Fatalf("SkillDirs = %v", dirs)
	}
}

func TestValidName(t *testing.T) {
	for s, want := range map[string]bool{"a": true, "acme.tools-1": true, "-a": false, "a-": false, "a--b": false, "a..b": false, "A": false, "": false} {
		if ValidName(s) != want {
			t.Errorf("ValidName(%q) = %v", s, !want)
		}
	}
}

func TestMCPServers(t *testing.T) {
	home := t.TempDir()
	root := plugin(t, home, "acme", "acme")
	write(t, filepath.Join(root, "mcp.json"), `{
  "$schema": "https://agent-plugins.org/schemas/1.0.0/mcp.schema.json",
  "mcpServers": {
    "acme": {"type": "stdio", "command": "./bin/srv", "args": ["--root", "${PLUGIN_ROOT}/x", "--data=${PLUGIN_DATA}"], "env": {"K": "${PLUGIN_DATA}/k"}},
    "web": {"type": "streamable-http", "url": "https://example.com/mcp", "headers": {"A": "b"}},
    "bad": {"type": "stdio", "command": "x", "env": {"PLUGIN_ROOT": "/tmp"}},
    "old": {"type": "sse", "url": "https://example.com/sse"},
    "none": {"command": "x"}
  }
}`)
	got := MCPServers(home)
	if keys := got.Keys(); len(keys) != 3 || keys[0] != "acme" || keys[1] != "acme-old" || keys[2] != "acme-web" {
		t.Fatalf("keys = %v", keys)
	}
	data := DataDir(home, "acme")
	s, _ := jsonx.AsObject(got.Val("acme"))
	if s.Val("command") != filepath.Join(root, "bin", "srv") || s.Val("cwd") != root {
		t.Fatalf("stdio = %v", jsonx.MarshalString(s))
	}
	args := s.Val("args").([]any)
	if args[1] != root+"/x" || args[2] != "--data="+data {
		t.Fatalf("args = %v", args)
	}
	env, _ := jsonx.AsObject(s.Val("env"))
	if env.Val("K") != data+"/k" || env.Val("PLUGIN_ROOT") != root || env.Val("PLUGIN_DATA") != data {
		t.Fatalf("env = %v", jsonx.MarshalString(env))
	}
	if st, err := os.Stat(data); err != nil || !st.IsDir() {
		t.Fatalf("data dir not made: %v", err)
	}
	w, _ := jsonx.AsObject(got.Val("acme-web"))
	if w.Val("url") != "https://example.com/mcp" || w.Val("transport") != "streamable-http" {
		t.Fatalf("web = %v", jsonx.MarshalString(w))
	}
	o, _ := jsonx.AsObject(got.Val("acme-old"))
	if o.Val("transport") != "sse" {
		t.Fatalf("old = %v", jsonx.MarshalString(o))
	}

	user := jsonx.NewObject()
	mine := jsonx.NewObject()
	mine.Set("command", "mine")
	user.Set("acme", mine)
	merged := Merge(user, home)
	if keys := merged.Keys(); len(keys) != 3 {
		t.Fatalf("merged keys = %v", keys)
	}
	if a, _ := jsonx.AsObject(merged.Val("acme")); a.Val("command") != "mine" {
		t.Fatalf("user entry lost: %v", jsonx.MarshalString(merged))
	}
	if Merge(nil, t.TempDir()) != nil {
		t.Fatal("no plugins should leave servers as they are")
	}
}
