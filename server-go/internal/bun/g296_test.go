package bun

import (
	"strings"
	"testing"
)

// G296: Node's spawn on win32 adds libuv's required variables the env
// lacks, from its own environment.
func TestG296LibuvEnv(t *testing.T) {
	parent := map[string]string{"PATH": "parent", "SYSTEMROOT": `C:\Windows`, "USERNAME": "u", "WINDIR": `C:\Windows`}
	lookup := func(k string) (string, bool) { v, ok := parent[k]; return v, ok }
	got := libuvEnv([]string{"Path=mine", "TEMP=t", "LANG=en_US.UTF-8"}, lookup)
	want := []string{"Path=mine", "TEMP=t", "LANG=en_US.UTF-8", `SYSTEMROOT=C:\Windows`, "USERNAME=u", `WINDIR=C:\Windows`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("env %q", got)
	}
}
