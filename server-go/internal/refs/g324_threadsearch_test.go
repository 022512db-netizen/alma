package refs

import (
	"strings"
	"testing"
	"time"
)

// g324Env fakes the process locale on a non-Windows OS.
func g324Env(t *testing.T, env map[string]string) { G324Env(t, env, "darwin") }

// G324Env fakes the process locale and OS for refs_test; on Windows the
// user's locale is env["(user)"], none when absent.
func G324Env(t *testing.T, env map[string]string, goos string) {
	t.Helper()
	oldEnv, oldOS, oldWin := nodeLocaleEnv, nodeLocaleOS, nodeWinLocale
	nodeLocaleEnv = func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	nodeLocaleOS = goos
	nodeWinLocale = func() (string, bool) { v, ok := env["(user)"]; return v, ok }
	t.Cleanup(func() { nodeLocaleEnv, nodeLocaleOS, nodeWinLocale = oldEnv, oldOS, oldWin })
}

// TestG462WindowsLocale: on Windows the user's locale and the system zone,
// whatever LANG says; a TZ that is set, or a locale Go does not format,
// is Node's.
func TestG462WindowsLocale(t *testing.T) {
	prev := nodeWinZone
	nodeWinZone = func() *time.Location { return time.UTC }
	t.Cleanup(func() { nodeWinZone = prev })
	for _, c := range []struct {
		env  map[string]string
		want string // "" = Node's
	}{
		{map[string]string{"(user)": "en-US", "LANG": "de_DE.UTF-8"}, "1/5/2026, 7:04:05 AM"},
		{map[string]string{"(user)": "zh-CN"}, "2026/1/5 07:04:05"},
		{map[string]string{"(user)": "en-GB"}, "05/01/2026, 07:04:05"},
		{map[string]string{"(user)": "ko-KR"}, ""},
		{map[string]string{"(user)": ""}, ""},
		{map[string]string{"(user)": "en-US", "TZ": "UTC"}, ""},
		{map[string]string{}, ""},
	} {
		G324Env(t, c.env, "windows")
		got, ok := localeDate("2026-01-05T07:04:05.123Z")
		if !ok {
			got = ""
		}
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.env, got, c.want)
		}
	}
}

func TestG324Locale(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string // "" = Node's
	}{
		{map[string]string{}, "1/5/2026, 7:04:05 AM"},
		{map[string]string{"LANG": "en_SG.UTF-8"}, "05/01/2026, 7:04:05 am"},
		{map[string]string{"LC_ALL": "de_DE.UTF-8", "LANG": "en_US.UTF-8"}, "5.1.2026, 07:04:05"},
		{map[string]string{"LC_MESSAGES": "ja_JP.UTF-8", "LANG": "en_US.UTF-8"}, "2026/1/5 7:04:05"},
		{map[string]string{"LC_TIME": "de_DE.UTF-8", "LANG": "C"}, "1/5/2026, 7:04:05 AM"},
		{map[string]string{"LANG": "en_US.UTF-8", "TZ": ""}, "1/5/2026, 7:04:05 AM"},
		{map[string]string{"LANG": "zh_CN.UTF-8", "TZ": ":Asia/Shanghai"}, "2026/1/5 15:04:05"},
		{map[string]string{"LANG": ""}, ""},
		{map[string]string{"LANG": "en_US.UTF-8@euro"}, ""},
		{map[string]string{"LANG": "zh_TW.UTF-8"}, ""},
		{map[string]string{"LANG": "en_US.UTF-8", "TZ": "No/Such_Zone"}, ""},
	} {
		env := map[string]string{"TZ": "UTC"}
		for k, v := range c.env {
			env[k] = v
		}
		g324Env(t, env)
		got, ok := localeDate("2026-01-05T07:04:05.123Z")
		if !ok {
			got = ""
		}
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.env, got, c.want)
		}
	}
	g324Env(t, map[string]string{"TZ": "UTC"})
	for _, bad := range []string{"2026-01-05T07:04:05Z", "2026-01-05 07:04:05.123Z", "x"} {
		if _, ok := localeDate(bad); ok {
			t.Errorf("%q: want Node's", bad)
		}
	}
}

func TestG324ParseArtifacts(t *testing.T) {
	fence := "```"
	for _, c := range []struct {
		text string
		want string // id:type:title:lang, comma-joined; "!" = Node's
	}{
		{"<artifact type=\"HTML\"><html><title>Hi</title></html></artifact>", "artifact-m-0:html:Hi:"},
		{"<artifact" + string(rune(0xa0)) + "type='code' title='T'>x</artifact>", "artifact-m-0:code:Code (unknown):"}, // one space: no title group
		{"<artifact type=\"video\">x</artifact>", ""},
		{fence + "artifact:SCRIPT\nBun.serve()\n" + fence, "artifact-m-0:script:Bun Script:typescript"},
		{fence + "artifact:code: My code \nx\n" + fence, "artifact-m-0:code:My code:code"},
		{fence + "tsx\nexport const Card = () => <div/>\n" + fence, "artifact-m-0:react:Card:tsx"},
		{fence + "jsx\nfunction App() {\n  return (\n    <div/>)\n}\n" + fence, "artifact-m-0:react:App:jsx"},
		{fence + "ts\nimport { serve } from \"bun\"\n" + fence, "artifact-m-0:script:Bun Script:ts"},
		{fence + "ts\nconst x = 1\n" + fence, ""},
		{fence + "\ngraph TD; A-->B\n" + fence, ""},
		{fence + "xml\n<svg/>\n" + fence + "\n" + fence + "html\n\n" + fence, "artifact-m-0:svg:SVG Image:xml"},
		{"a " + fence + "html\n<p/>\n" + fence + " <artifact type=\"svg\">s</artifact>", "artifact-m-0:html:HTML Preview:html,artifact-m-1:svg:SVG Image:"},
		{"<artifact type=\"html\">" + fence + "html\n<p/>\n" + fence + "</artifact>", "artifact-m-0:html:HTML Preview:"},
		{fence + "html\n<p>" + string(rune(0x212a)) + "</p>\n" + fence, "!"},
	} {
		arts, ok := parseArtifacts(c.text, "m")
		got := "!"
		if ok {
			var l []string
			for _, a := range arts {
				l = append(l, a.id+":"+a.typ+":"+a.title+":"+a.lang)
			}
			got = strings.Join(l, ",")
		}
		if got != c.want {
			t.Errorf("%q:\n got %s\nwant %s", c.text, got, c.want)
		}
	}
}

func TestG324Dirname(t *testing.T) {
	for in, want := range map[string]string{"": ".", "a": ".", "a/b": "a", "a/b/": "a", "/a": "/", "//a": "//", "/a/b//c": "/a/b/", "a//": "."} {
		if got := posixDirname(in); got != want {
			t.Errorf("dirname(%q) = %q, want %q", in, got, want)
		}
	}
}
