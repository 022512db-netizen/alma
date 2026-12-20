package herdr

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// The panes' first times come in one POST /api/herdr/chat/last; a pane
// it leaves out, and every pane on a host without the route, is read
// with GET /api/herdr/chat as before.
func TestActivityReadsTimesInOneBatch(t *testing.T) {
	for _, batch := range []bool{true, false} {
		name := "batch"
		if !batch {
			name = "old host"
		}
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var posts, gets []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/api/herdr/chat/last":
					if !batch {
						http.NotFound(w, r)
						return
					}
					var in struct{ Panes []string }
					_ = json.NewDecoder(r.Body).Decode(&in)
					mu.Lock()
					posts = append(posts, strings.Join(in.Panes, ","))
					mu.Unlock()
					// p3 left to the chat route; p2 has no item.
					_, _ = w.Write([]byte(`{"last":{"p1":{"id":"i1","time":"2026-12-20T10:00:01Z"},"p2":null}}`))
				case r.Method == http.MethodGet && r.URL.Path == "/api/herdr/chat":
					p := r.URL.Query().Get("pane")
					mu.Lock()
					gets = append(gets, p)
					mu.Unlock()
					items := `[{"id":"` + p + `-1","time":"2026-12-20T10:00:0` + p[1:] + `Z"}]`
					if p == "p2" {
						items = `[]`
					}
					_, _ = w.Write([]byte(`{"page":{"items":` + items + `}}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			s := NewStore(&Backend{HostID: "h", Base: srv.URL, HTTP: srv.Client()})
			a := NewActivity(s, nil)
			s.update(func(x *State) {
				x.Live = true
				x.Seq++
				for _, id := range []string{"p1", "p2", "p3"} {
					x.Snapshot.Panes = append(x.Snapshot.Panes, Pane{ID: id, Agent: "claude", AgentStatus: StatusDone, SessionAgent: "claude", SessionKind: "id", SessionID: "s-" + id})
				}
			})
			want := map[string]string{"p1": "2026-12-20T10:00:01Z", "p3": "2026-12-20T10:00:03Z"}
			deadline := time.Now().Add(5 * time.Second)
			for {
				times := a.State().Times
				ok := len(times) == len(want)
				for id, ts := range want {
					tm, _ := time.Parse(time.RFC3339, ts)
					if times[id] != tm.UnixMilli() {
						ok = false
					}
				}
				if ok {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("times %v, want %v", times, want)
				}
				time.Sleep(5 * time.Millisecond)
			}
			time.Sleep(50 * time.Millisecond) // any stray request in flight
			mu.Lock()
			defer mu.Unlock()
			sort.Strings(gets)
			if batch {
				if len(posts) != 1 || posts[0] != "p1,p2,p3" {
					t.Fatalf("posts %q, want one for p1,p2,p3", posts)
				}
				if strings.Join(gets, ",") != "p3" {
					t.Fatalf("gets %q, want p3 alone", gets)
				}
			} else if strings.Join(gets, ",") != "p1,p2,p3" {
				t.Fatalf("gets %q, want every pane", gets)
			}
		})
	}
}
