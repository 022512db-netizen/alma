//go:build e2e

package app

import (
	"context"
	"image/png"
	"os"
	"testing"
	"time"
)

// The run configuration's Fast switch is saved with the project, and a chat
// started in the project begins in Fast mode (Discord: Lifesign).
func TestE2EPjDefaultFast(t *testing.T) {
	a, tt, p, ws := pjE2ESetup(t)
	a.pjOpenProjectCard(ws)
	p.until(t, "card", 10*time.Second, tt, func() bool { return a.pj().card.data != nil })
	pjSettle(p, t, tt, 300*time.Millisecond)
	st := &a.pj().card
	a.pjBeginCfgEdit()
	pjSettle(p, t, tt, 600*time.Millisecond)
	if st.cfgFast {
		t.Fatal("Fast is on before it was switched")
	}
	if err := tt.Click("Fast"); err != nil {
		t.Fatalf("Fast: %v; texts: %v", err, tt.Texts())
	}
	pjSettle(p, t, tt, 300*time.Millisecond)
	if !st.cfgFast {
		t.Fatal("the click left Fast off")
	}
	if dir := os.Getenv("PJ_FAST_SHOTS"); dir != "" {
		f, _ := os.Create(dir + "/pj-fast-editor.png")
		_ = png.Encode(f, tt.Image())
		f.Close()
	}
	a.pjCfgSave()
	p.until(t, "saved", 10*time.Second, tt, func() bool { return !st.cfgEditing })
	ctx := context.Background()
	res, err := a.client.PjProjectCard(ctx, ws)
	if err != nil || res.Config == nil || !res.Config.DefaultFastMode {
		t.Fatalf("stored config: %+v %v", res.Config, err)
	}
	th, err := a.client.CreateThread(ctx, map[string]any{"title": "Fast default", "workspaceId": ws})
	if err != nil {
		t.Fatal(err)
	}
	if th.FastMode == nil || !*th.FastMode {
		t.Errorf("a chat started in the project is not in Fast mode: %+v", th)
	}
	// The home composer picks the project's default up as well.
	a.cmpWs().defaultsFor = ""
	a.current = ""
	a.cmpWsHomeDefaults(ws)
	p.until(t, "composer fast", 10*time.Second, tt, func() bool { v := a.cmp.fast[""]; return v != nil && *v })
}
