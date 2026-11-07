package app

import (
	"path/filepath"
	"testing"
)

func c3OnbSetup(t *testing.T, onboarding map[string]any) *App {
	oldPath, oldAuto, oldPerm, oldGOOS := cvLocalPath, cvOnboardingAuto, pjPermAuto, pjPermGOOS
	local := filepath.Join(t.TempDir(), "local.json")
	cvLocalPath = func() string { return local }
	cvOnboardingAuto = func() bool { return true }
	pjPermAuto = func() bool { return true }
	pjPermGOOS = "darwin"
	cvLocal.mu.Lock()
	cvLocal.loaded, cvLocal.m = false, nil
	cvLocal.mu.Unlock()
	t.Cleanup(func() {
		cvLocalPath, cvOnboardingAuto, pjPermAuto, pjPermGOOS = oldPath, oldAuto, oldPerm, oldGOOS
		cvLocal.mu.Lock()
		cvLocal.loaded, cvLocal.m = false, nil
		cvLocal.mu.Unlock()
	})
	return &App{settingsTree: map[string]any{"onboarding": onboarding}}
}

func c3Launched() bool {
	v, _ := cvLocalGet(cvLaunchedKey)
	return v == "true"
}

// After the cinematic, the Permissions step comes up with no reveal in
// between, and only its Continue marks the launch.
func TestC3OnboardingThenPermissions(t *testing.T) {
	a := c3OnbSetup(t, map[string]any{})
	a.cvShowOnboarding()
	a.cvOnbComplete()
	if !a.pj().perm.shown {
		t.Fatal("permissions step not shown after the cinematic")
	}
	if r := a.cgReveal(); r.pending || !r.start.IsZero() {
		t.Fatal("main window reveal started under the permissions step")
	}
	if c3Launched() {
		t.Fatal("marked launched before permissions were done")
	}
	a.pjPermissionsDone()
	if !c3Launched() || !a.cgReveal().pending {
		t.Fatal("permissions done: not launched / no reveal")
	}
}

// A returning user who hasn't seen Permissions gets the step alone and is
// not marked launched yet.
func TestC3OnboardingReturningUser(t *testing.T) {
	a := c3OnbSetup(t, map[string]any{"dismissed": true})
	a.cvOnboardingGate()
	if a.cvApp().onb.visible {
		t.Fatal("cinematic replayed for a returning user")
	}
	if !a.pj().perm.shown || c3Launched() || a.cgReveal().pending {
		t.Fatalf("shown %v launched %v pending %v", a.pj().perm.shown, c3Launched(), a.cgReveal().pending)
	}
}

// Permissions already dismissed: straight to the reveal, launched.
func TestC3OnboardingNoPermissionsStep(t *testing.T) {
	a := c3OnbSetup(t, map[string]any{"permissionsDismissed": true})
	a.cvShowOnboarding()
	a.cvOnbComplete()
	if a.pj().perm.shown || !c3Launched() || !a.cgReveal().pending {
		t.Fatal("no permissions step: expected launched and a reveal")
	}
	b := c3OnbSetup(t, map[string]any{"dismissed": true, "permissionsDismissed": true})
	b.cvOnboardingGate()
	if b.pj().perm.shown || !c3Launched() || !b.cgReveal().pending {
		t.Fatal("returning user: expected launched and a fast reveal")
	}
}
