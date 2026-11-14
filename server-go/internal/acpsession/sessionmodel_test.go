package acpsession

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func claudeOptions(current string) []ConfigOption {
	return []ConfigOption{
		{ID: "mode", Name: "Mode", Category: "mode", Type: "select", CurrentValue: "default", Options: []SelectValue{{Value: "default"}, {Value: "plan"}}},
		{ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: current,
			Options: []SelectValue{{Value: "default"}, {Value: "opus[1m]"}, {Value: "sonnet"}, {Value: "haiku"}}},
	}
}

type setCall struct{ sid, cfg, value string }

type fakeModel struct {
	sid      string
	resp     *SessionResponse
	current  string
	counter  int
	sets     []setCall
	setModel []string
	legacyOK bool
}

func (f *fakeModel) SessionID() string                 { return f.sid }
func (f *fakeModel) SessionResponse() *SessionResponse { return f.resp }
func (f *fakeModel) CurrentModelID() string            { return f.current }
func (f *fakeModel) SetCurrentModelID(s string)        { f.current = s }
func (f *fakeModel) SetSessionConfigOption(_ context.Context, sid, cfg, v string) ([]ConfigOption, error) {
	f.sets = append(f.sets, setCall{sid, cfg, v})
	return claudeOptions(v), nil
}
func (f *fakeModel) SetModel(_ context.Context, id string) error {
	if !f.legacyOK {
		return errors.New("Method not found: session/set_model")
	}
	f.setModel = append(f.setModel, id)
	return nil
}
func (f *fakeModel) start(toolsAdded bool, pin *ModelPin) {
	if f.sid == "" || toolsAdded {
		f.counter++
		f.sid = fmt.Sprintf("s%d", f.counter)
		f.resp = &SessionResponse{SessionID: f.sid, ConfigOptions: claudeOptions("default")}
	}
	if pin != nil {
		pin.AfterStartSession(context.Background(), f)
	}
}

func (f *fakeModel) lastSet(t *testing.T, want setCall) {
	t.Helper()
	if len(f.sets) == 0 || f.sets[len(f.sets)-1] != want {
		t.Fatalf("sets %v, want last %v", f.sets, want)
	}
}

func TestFindModelConfigOption(t *testing.T) {
	if o := FindModelConfigOption(&SessionResponse{ConfigOptions: claudeOptions("default")}); o == nil || o.ID != "model" {
		t.Fatal("by category")
	}
	if FindModelConfigOption(&SessionResponse{Models: &LegacyModels{}}) != nil {
		t.Fatal("legacy")
	}
	if o := FindModelConfigOption(&SessionResponse{ConfigOptions: []ConfigOption{{ID: "model"}}}); o == nil {
		t.Fatal("by id")
	}
}

func TestApplyConfigOption(t *testing.T) {
	ctx := context.Background()
	f := &fakeModel{}
	f.start(false, nil)
	if m, err := ApplySessionModel(ctx, f, "opus[1m]"); m != AppliedConfigOption || err != nil {
		t.Fatal(m, err)
	}
	f.lastSet(t, setCall{"s1", "model", "opus[1m]"})
	if len(f.setModel) != 0 || CurrentModel(f) != "opus[1m]" {
		t.Fatal("current")
	}
	ApplySessionModel(ctx, f, "haiku")
	f.lastSet(t, setCall{"s1", "model", "haiku"})
	if CurrentModel(f) != "haiku" {
		t.Fatal("haiku")
	}
	ApplySessionModel(ctx, f, "sonnet")
	if m, _ := ApplySessionModel(ctx, f, "default"); m != AppliedConfigOption {
		t.Fatal(m)
	}
	f.lastSet(t, setCall{"s1", "model", "default"})
}

func TestApplyLegacy(t *testing.T) {
	ctx := context.Background()
	f := &fakeModel{sid: "c1", legacyOK: true, resp: &SessionResponse{SessionID: "c1", Models: &LegacyModels{CurrentModelID: "gpt-5"}}}
	f.resp.Models.AvailableModels = append(f.resp.Models.AvailableModels, struct {
		ModelID string `json:"modelId,omitempty"`
	}{"gpt-5"})
	if m, err := ApplySessionModel(ctx, f, "gpt-5-codex"); m != AppliedSetModel || err != nil || f.setModel[0] != "gpt-5-codex" {
		t.Fatal(m, err)
	}
	if m, _ := ApplySessionModel(ctx, f, "default"); m != ApplySkipped || len(f.setModel) != 1 {
		t.Fatal(m)
	}
}

func TestPinReapplies(t *testing.T) {
	ctx := context.Background()
	pin := &ModelPin{}
	f := &fakeModel{}
	f.start(false, pin)
	pin.Sync(ctx, f, "opus[1m]")
	if len(f.sets) != 1 {
		t.Fatal(f.sets)
	}
	f.start(false, pin)
	if len(f.sets) != 1 {
		t.Fatal("re-sent on the same session")
	}
	f.start(true, pin)
	if f.sid != "s2" {
		t.Fatal(f.sid)
	}
	f.lastSet(t, setCall{"s2", "model", "opus[1m]"})
	if CurrentModel(f) != "opus[1m]" {
		t.Fatal("current")
	}
	pin.Sync(ctx, f, "sonnet")
	f.start(true, pin)
	f.lastSet(t, setCall{"s3", "model", "sonnet"})
}

func TestPinBeforeConnect(t *testing.T) {
	pin := &ModelPin{}
	f := &fakeModel{resp: &SessionResponse{ConfigOptions: claudeOptions("default")}}
	if _, err := pin.Sync(context.Background(), f, "haiku"); err == nil {
		t.Fatal("no error before connecting")
	}
	f.resp = nil
	f.start(false, pin)
	f.lastSet(t, setCall{"s1", "model", "haiku"})
}
