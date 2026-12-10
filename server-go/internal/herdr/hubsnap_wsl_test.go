package herdr

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// A WSL distro's workspace stays this computer's, though hc runs it as a
// machine; another hc machine's is still named (Discord: Ray).
func TestCoreSnapshotWslIsHere(t *testing.T) {
	terms, _ := jsonx.Parse([]byte(`[
		{"address":"t1","state":"live","cwd":"/home/me/a","labels":{"herdr.space":"sp1"}},
		{"address":"wsl-ubuntu/t4","state":"live","cwd":"/home/me/app","labels":{"herdr.space":"sp2"}},
		{"address":"mac2/t5","state":"live","cwd":"/home/me/web","labels":{"herdr.space":"sp3"}}
	]`))
	layout, _ := jsonx.Parse([]byte(`{"spaces":[
		{"id":"sp1","folder":"/home/me/a","name":"a","tabs":[]},
		{"id":"sp2","folder":"/home/me/app","name":"app","tabs":[]},
		{"id":"sp3","folder":"/home/me/web","name":"web","tabs":[]}
	]}`))
	none := func(*jsonx.Object, string) any { return nil }
	machineOf := func(snap CoreSnap) map[string]any {
		out := map[string]any{}
		for _, v := range snap.Workspaces {
			w := objOf(v)
			id, _ := strAt(w, "workspace_id")
			out[id] = w.Val("machine")
		}
		return out
	}
	got := machineOf(CoreSnapshot(terms.([]any), layout, none, "/home/me", nil, nil, map[string]bool{"wsl-ubuntu": true}))
	if len(got) != 3 || got["hc:sp1"] != nil || got["hc:sp2"] != nil || got["hc:sp3"] != "mac2" {
		t.Fatalf("with wsl-ubuntu known: %v", got)
	}
	// Not known as WSL, it is another machine, as before.
	got = machineOf(CoreSnapshot(terms.([]any), layout, none, "/home/me", nil, nil))
	if got["hc:sp2"] != "wsl-ubuntu" {
		t.Fatalf("without: %v", got)
	}
}
