package plugins

import (
	"context"
	"testing"
)

// G406 (yetone/alma-releases#964): a registry that fails is fetched again
// from its mirror; ALMA_NODE_PLUGIN_REGISTRY_NO_MIRROR=1 is Node's empty
// registry.
func TestG406RegistryMirror(t *testing.T) {
	g := withGitHub(t)
	e := newEnv(t)
	old := RegistryMirrors
	t.Cleanup(func() { RegistryMirrors = old })
	RegistryMirrors = map[string]string{RegistryURL: RawBase + "/registry.json"}
	g.zips["/raw/registry.json"] = []byte(`{"plugins":[{"id":"a","version":"3.0.0","repository":"https://github.com/o/p","path":"a"}]}`)

	reg, err := e.svc.registry(context.Background())
	if err != nil || reg["a"].url != "https://github.com/o/p/tree/main/a" {
		t.Fatalf("mirror: %+v %v hits %v", reg, err, g.hits)
	}
	if len(g.hits) != 2 || g.hits[0] != "/registry.json" || g.hits[1] != "/raw/registry.json" {
		t.Fatalf("hits %v", g.hits)
	}

	// The registry answers: no mirror fetch.
	g.registry = `{"plugins":[{"id":"b","version":"1.0.0","repository":"https://github.com/o/p","path":"b"}]}`
	g.hits = nil
	if reg, _ := e.svc.registry(context.Background()); len(reg) != 1 || len(g.hits) != 1 {
		t.Fatalf("primary: %+v hits %v", reg, g.hits)
	}

	g.registry = ""
	g.hits = nil
	t.Setenv("ALMA_NODE_PLUGIN_REGISTRY_NO_MIRROR", "1")
	if reg, err := e.svc.registry(context.Background()); err != nil || len(reg) != 0 || len(g.hits) != 1 {
		t.Fatalf("kill switch: %+v %v hits %v", reg, err, g.hits)
	}
}
