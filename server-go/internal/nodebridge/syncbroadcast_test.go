package nodebridge

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServeSyncBroadcast(t *testing.T) {
	// The frame is sent as Node wrote it: key order, escapes and all.
	frame := `{"type":"provider_updated","data":{"z":1,"a":"é\"x"},"timestamp":"2026-11-22T01:02:03.004Z"}`
	var gotCh string
	var gotMsg []byte
	send := func(ch string, msg []byte) bool {
		gotCh, gotMsg = ch, msg
		return ch == "providers" || ch == "settings"
	}
	body := `{"channel":"providers","message":` + jsonString(frame) + `}`
	w := httptest.NewRecorder()
	ServeSyncBroadcast(w, httptest.NewRequest(http.MethodPost, SyncBroadcastPath, strings.NewReader(body)), send)
	if w.Code != 200 || w.Body.String() != `{"ok":true}` {
		t.Fatalf("answer %d %s", w.Code, w.Body)
	}
	if gotCh != "providers" || string(gotMsg) != frame {
		t.Fatalf("sent %q %s", gotCh, gotMsg)
	}
	for _, c := range []struct {
		body string
		code int
	}{
		{`{"channel":"memory","message":"{}"}`, 404},
		{`{"channel":"settings"}`, 400},
		{`[]`, 400},
		{`nope`, 400},
	} {
		w := httptest.NewRecorder()
		ServeSyncBroadcast(w, httptest.NewRequest(http.MethodPost, SyncBroadcastPath, strings.NewReader(c.body)), send)
		if w.Code != c.code {
			t.Fatalf("%s: %d, want %d", c.body, w.Code, c.code)
		}
	}
}

func TestSyncHubsOwned(t *testing.T) {
	t.Setenv("ALMA_NODE_GEN_SETTINGS_WS", "")
	t.Setenv("ALMA_NODE_GEN_OWNER", "")
	if !SyncHubsOwned() {
		t.Fatal("owned by default")
	}
	t.Setenv("ALMA_NODE_GEN_SETTINGS_WS", "1")
	if SyncHubsOwned() {
		t.Fatal("ALMA_NODE_GEN_SETTINGS_WS=1")
	}
	t.Setenv("ALMA_NODE_GEN_SETTINGS_WS", "")
	t.Setenv("ALMA_NODE_GEN_OWNER", "1")
	if SyncHubsOwned() {
		t.Fatal("ALMA_NODE_GEN_OWNER=1")
	}
}

func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
