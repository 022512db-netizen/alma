package app

import (
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

func TestUx4Lost(t *testing.T) {
	a, _ := liveApp()
	a.client = nil
	now := time.Now()
	a.connected = false
	if a.ux4Lost(now) {
		t.Fatal("never connected yet: the start-up says so, not the pill")
	}
	a.connected = true
	a.ux4Lost(now)
	a.connected = false
	a.client = api.NewClient("http://127.0.0.1:1")
	if a.ux4Lost(now.Add(time.Second)) {
		t.Fatal("a blip inside the grace showed the pill")
	}
	if !a.ux4Lost(now.Add(time.Second + ux4ConnGrace)) {
		t.Fatal("no pill after the grace")
	}
	a.connected = true
	if a.ux4Lost(now.Add(5 * time.Second)) {
		t.Fatal("pill stayed after reconnecting")
	}
}
