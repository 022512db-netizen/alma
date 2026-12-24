package herdr

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A computer added here moved to another relay and is added again with its
// new pairing link. Its tunnel went on dialling the old relay until Alma was
// restarted; now it moves with the link (Discord: ianjoyce_).
func TestRemoteHostMovesToAnotherRelay(t *testing.T) {
	rmtShorten(t)
	code := strings.Repeat("m", 43)
	const id = "00112233aabbccdd"
	left := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway) // no computer under the code any more
	}))
	t.Cleanup(left.Close)
	relay := newRmtFake(t, code)
	m := rmtHostsFor(t, relay, id, false, nil)
	link := "test:" + left.URL + "|" + code
	m.cfg.Link = func(string) (string, error) { return link, nil }

	if err := m.Connect(id); err != nil {
		t.Fatal(err)
	}
	st := rmtWaitStatus(t, m, id, func(s TunnelStatus) bool { return s.State == TunnelError })
	if want := strings.TrimPrefix(left.URL, "http://"); !strings.Contains(st.Error, want) || !strings.Contains(st.Error, "new pairing link") {
		t.Fatalf("the error doesn't say which relay refused: %q", st.Error)
	}
	old := m.tunnels[id]
	if err := m.Relink(id); err != nil || m.tunnels[id] != old {
		t.Fatalf("an unchanged link started the tunnel over (%v)", err)
	}

	link = "test:" + relay.srv.URL + "|" + code
	if err := m.Relink(id); err != nil {
		t.Fatal(err)
	}
	rmtWaitStatus(t, m, id, func(s TunnelStatus) bool { return s.State == TunnelReady })
	if m.tunnels[id] == old {
		t.Fatal("the tunnel to the old relay is still the computer's")
	}
	// A computer nothing dialled yet has no tunnel to move.
	if err := m.Relink("ffffffffffffffff"); err != nil {
		t.Fatal(err)
	}
}
