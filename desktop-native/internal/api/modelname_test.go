package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// GET /api/models from a server that lists Magpie's nameless routing
// groups as their stored label, " · routing group" (X: @Orz_C): every
// picker reads its names through Models or CmpModels, and each group
// comes out named by its own id.
func TestModelsNameNamelessRoutingGroupsByID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[
			{"providerId":"magpie","providerName":"Magpie","id":"group/fast","name":" · routing group"},
			{"providerId":"magpie","providerName":"Magpie","id":"group/cheap","name":"· routing group"},
			{"providerId":"magpie","providerName":"Magpie","id":"auto/deepseek-flash","name":" · routing group"},
			{"providerId":"magpie","providerName":"Magpie","id":"opencode-go/deepseek-v4-pro","name":"DeepSeek V4 Pro · OpenCode Go"},
			{"providerId":"magpie","providerName":"Magpie","id":"blank","name":""}]}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL)
	want := []string{"fast · routing group", "cheap · routing group", "deepseek-flash · routing group", "DeepSeek V4 Pro · OpenCode Go", "blank"}

	ms, err := c.Models(context.Background())
	if err != nil || len(ms) != len(want) {
		t.Fatalf("Models %+v %v", ms, err)
	}
	for i, m := range ms {
		if m.Name != want[i] {
			t.Errorf("Models[%d] (%s) name %q, want %q", i, m.ID, m.Name, want[i])
		}
	}
	cms, err := c.CmpModels(context.Background())
	if err != nil || len(cms) != len(want) {
		t.Fatalf("CmpModels %+v %v", cms, err)
	}
	for i, m := range cms {
		if m.Name != want[i] {
			t.Errorf("CmpModels[%d] (%s) name %q, want %q", i, m.ID, m.Name, want[i])
		}
	}
}

func TestModelDisplayName(t *testing.T) {
	for _, c := range []struct{ name, id, want string }{
		{"Fast · routing group", "group/fast", "Fast · routing group"},
		{"GPT-6 Sol", "gpt-6-sol", "GPT-6 Sol"},
		{"   ", "m", "m"},
		{" · ", "group/fast", "group/fast"},
		{" · OpenCode Go", "opencode-go/x", "opencode-go/x · OpenCode Go"},
	} {
		if got := ModelDisplayName(c.name, c.id); got != c.want {
			t.Errorf("ModelDisplayName(%q, %q) = %q, want %q", c.name, c.id, got, c.want)
		}
	}
}
