package turnprep

import (
	"slices"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// G223: goNativeRemoteConfig built in Go.
func TestG223NativeRemote(t *testing.T) {
	bash := &nodebridge.TurnNativeRemoteBash{ScratchDir: "/s", Env: map[string]string{"PATH": "/usr/bin"}}
	r := NativeRemote(envOf(nil), "/srv/app", "h1", bash)
	if r == nil || r.Root != "/srv/app" || r.HostID != "h1" || r.Bash != bash ||
		!slices.Equal(r.Kinds, []string{"Read", "Write", "Edit", "EditHashline", "Grep", "Glob", "Bash", "BashOutput", "KillShell"}) {
		t.Fatalf("%+v", r)
	}
	r = NativeRemote(envOf(map[string]string{"ALMA_NODE_REMOTE_EDIT": "1", "ALMA_NODE_REMOTE_GLOB": "1"}), "/srv/app", "h1", nil)
	if r == nil || r.Bash != nil || !slices.Equal(r.Kinds, []string{"Read", "Write", "Grep"}) {
		t.Fatalf("switches %+v", r)
	}
	for _, c := range []struct {
		env        map[string]string
		root, host string
	}{
		{nil, "", "h1"},
		{nil, "/srv/app", ""},
		{nil, "~/app", "h1"},
		{map[string]string{"ALMA_NODE_REMOTE_TOOLS": "1"}, "/srv/app", "h1"},
		{map[string]string{"ALMA_NODE_REMOTE_READ": "1", "ALMA_NODE_REMOTE_WRITE": "1", "ALMA_NODE_REMOTE_EDIT": "1", "ALMA_NODE_REMOTE_GREP": "1", "ALMA_NODE_REMOTE_GLOB": "1"}, "/srv/app", "h1"},
	} {
		if r := NativeRemote(envOf(c.env), c.root, c.host, nil); r != nil {
			t.Fatalf("%v %q %q: %+v", c.env, c.root, c.host, r)
		}
	}
}

// BuildNative takes Go's remote block instead of borrowing Node's; a
// RemoteBlock that cannot tell leaves it borrowed.
func TestG223BuildNativeRemoteBlock(t *testing.T) {
	goR := &nodebridge.TurnNativeRemote{Root: "/r", HostID: "h", Kinds: []string{"Read"}}
	nodeR := &nodebridge.TurnNativeRemote{Root: "/r", HostID: "h", Kinds: []string{"Grep"}}
	var asked []string
	in := NativeInputs{Getenv: envOf(nil), Allowed: true, Root: "/r", HostID: "h", RemoteBlock: func(root, host string) (*nodebridge.TurnNativeRemote, string) {
		asked = append(asked, root+"|"+host)
		return goR, ""
	}}
	c, b := BuildNative(in, &nodebridge.TurnNativeTools{Remote: nodeR})
	if c.Remote != goR || len(b) != 0 || c.Root != "" || !slices.Equal(asked, []string{"/r|h"}) {
		t.Fatalf("go block %+v %v %v", c, b, asked)
	}
	// None in Go: none borrowed either.
	in.RemoteBlock = func(string, string) (*nodebridge.TurnNativeRemote, string) { return nil, "" }
	if c, b := BuildNative(in, nativeSentinel); c.Remote != nil || slices.Contains(b, "remote") {
		t.Fatalf("none %+v %v", c, b)
	}
	in.RemoteBlock = func(string, string) (*nodebridge.TurnNativeRemote, string) { return nil, "unknown" }
	if c, b := BuildNative(in, &nodebridge.TurnNativeTools{Remote: nodeR}); c.Remote != nodeR || !slices.Equal(b, []string{"remote"}) {
		t.Fatalf("borrowed %+v %v", c, b)
	}
	// A local turn never asks.
	asked = nil
	in.HostID = ""
	in.RemoteBlock = func(string, string) (*nodebridge.TurnNativeRemote, string) {
		asked = append(asked, "x")
		return goR, ""
	}
	if c, _ := BuildNative(in, nil); c.Remote != nil || c.Root != "/r" || asked != nil {
		t.Fatalf("local %+v %v", c, asked)
	}
}
