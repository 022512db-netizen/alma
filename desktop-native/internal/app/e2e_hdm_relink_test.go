//go:build e2e

package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// A computer that moved to another relay is added again with its new link:
// the same entry, under the name it has here, reached over the new relay at
// once (Discord: ianjoyce_).
func TestE2EHdmAddedAgainOnAnotherRelay(t *testing.T) {
	s := &hoStore{path: filepath.Join(t.TempDir(), hoHostsFile), sealer: hoE2ESealer{}, now: time.Now}
	prev := hoStoreFn
	hoStoreFn = func() *hoStore { return s }
	defer func() { hoStoreFn = prev }()
	h := hdsFakeHerdr(t)
	first, stopFirst := herdr.RemoteFakeHost(hoE2ECode, h)
	second, stopSecond := herdr.RemoteFakeHost(hoE2ECode, h)
	defer stopSecond()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	a, err := hdmAdd(ctx, hoE2ELink(first, hoE2ECode), "Studio")
	if err != nil {
		t.Fatal(err)
	}
	defer hdmForget(a.ID)
	ready := func(why string) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			st, err := hdmRemote().Status(a.ID)
			if err == nil && st.State == herdr.TunnelReady {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%s: %+v %v", why, st, err)
			}
		}
	}
	if err := hdmRemote().Connect(a.ID); err != nil {
		t.Fatal(err)
	}
	ready("on the first relay")
	stopFirst()

	b, err := hdmAdd(ctx, hoE2ELink(second, hoE2ECode), "")
	if err != nil {
		t.Fatal(err)
	}
	if hosts := s.list(); b.ID != a.ID || len(hosts) != 1 || hosts[0].Label != "Studio" {
		t.Fatalf("not the same entry: %+v, %+v", b, hosts)
	}
	ready("on the second relay")
}
