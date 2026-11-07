//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EZ2TtsToast: the TTS download toast is 320 wide (its style
// width), left-aligned in the 356 toaster, and keeps that width when the
// same id turns into the ready toast; other toasts stay 356.
func TestE2EZ2TtsToast(t *testing.T) {
	base, _, _ := spE2ESetup(t, false, nil)
	a, tt, _ := spE2EApp(t, base)
	a.w4TtsHandle(api.TTSEvent{Type: "download-progress", Lang: "en", Downloaded: 40 << 20, Total: 100 << 20, BytesPerSec: 2 << 20})
	tt.Advance(time.Second)
	shot(t, tt, "z2-tts-toast-progress")
	var dl *toastItem
	for _, it := range a.toasts {
		if it.c2Key == "tts-model-download-en" {
			dl = it
		}
	}
	if dl == nil || z2ToastW(dl) != 320 {
		t.Fatalf("download toast width = %v", z2ToastW(dl))
	}
	if _, ok := findContaining(tt, "Downloading English voice"); !ok {
		t.Fatalf("no download toast: %v", tt.Texts())
	}
	a.w4TtsHandle(api.TTSEvent{Type: "model-ready", Lang: "en"})
	tt.Advance(500 * time.Millisecond)
	shot(t, tt, "z2-tts-toast-ready")
	if z2ToastW(dl) != 320 {
		t.Errorf("ready toast width = %v, want 320 kept", z2ToastW(dl))
	}
	a.pushToast(toastSuccess, "Saved", "")
	for _, it := range a.toasts {
		if it.title == "Saved" && z2ToastW(it) != toastWidth {
			t.Errorf("plain toast width = %v", z2ToastW(it))
		}
	}
}
