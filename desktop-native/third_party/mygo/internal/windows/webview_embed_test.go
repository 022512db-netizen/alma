//go:build windows && (amd64 || arm64)

package windows

import "testing"

func TestPlanEmbeddedPlacement(t *testing.T) {
	r1 := rect{Left: 100, Top: 50, Right: 900, Bottom: 700}
	r2 := rect{Left: 100, Top: 50, Right: 1100, Bottom: 700}

	// Steady-state visible frame with unchanged bounds skips cross-process COM calls.
	if got := planEmbeddedPlacement(true, true, true, true, r1, r1, true, false); got != (embeddedPlacementPlan{}) {
		t.Fatalf("steady state = %+v, want all false", got)
	}

	// Steady-state bounds change only updates bounds.
	wantBoundsOnly := embeddedPlacementPlan{putBounds: true}
	if got := planEmbeddedPlacement(true, true, true, true, r2, r1, true, false); got != wantBoundsOnly {
		t.Fatalf("bounds change = %+v, want %+v", got, wantBoundsOnly)
	}

	// Transitioning hidden -> visible with identical cached bounds MUST reconcile
	// visual target, bounds, visibility, and parent window position.
	wantReconcile := embeddedPlacementPlan{rebindVisual: true, putBounds: true, putVisible: true, notifyPosition: true}
	if got := planEmbeddedPlacement(true, true, false, true, r1, r1, true, false); got != wantReconcile {
		t.Fatalf("hidden->visible same bounds = %+v, want %+v", got, wantReconcile)
	}

	// Forced reconcile (window show/resize/maximize/restore/DPI/activate) re-syncs
	// even when cached bounds and visibility match.
	if got := planEmbeddedPlacement(true, true, true, true, r1, r1, true, true); got != wantReconcile {
		t.Fatalf("forced reconcile = %+v, want %+v", got, wantReconcile)
	}

	// Transitioning visible -> hidden hides controller without rebinding or notifying.
	wantHide := embeddedPlacementPlan{putVisible: true}
	if got := planEmbeddedPlacement(false, false, true, true, r1, r1, true, false); got != wantHide {
		t.Fatalf("visible->hidden = %+v, want %+v", got, wantHide)
	}

	// Minimized host hides an otherwise shown tab without issuing notifyPosition.
	if got := planEmbeddedPlacement(true, false, true, true, r1, r1, true, true); got != (embeddedPlacementPlan{putBounds: true, putVisible: true}) {
		t.Fatalf("minimized host force = %+v", got)
	}

	// Zero-size bounds never call putBounds.
	empty := rect{Left: 10, Top: 10, Right: 10, Bottom: 10}
	if got := planEmbeddedPlacement(true, true, false, true, empty, r1, true, true); got.putBounds {
		t.Fatalf("zero bounds should not putBounds: %+v", got)
	}
}
