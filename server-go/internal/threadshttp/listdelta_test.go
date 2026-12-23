package threadshttp

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/router"
)

// getList is one GET of the list as a phone asks for it.
func getList(t *testing.T, reg *router.Registry, target, held string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, target, nil)
	if held != "" {
		r.Header.Set("If-None-Match", held)
	}
	w := httptest.NewRecorder()
	if err := reg.Lookup(r).Handler(w, r, nil, false); err != nil {
		t.Fatal(err)
	}
	return w
}

// applyDelta is what the phones do with a difference.
func applyDelta(t *testing.T, held []json.RawMessage, heldTag string, body []byte) []json.RawMessage {
	t.Helper()
	var d struct {
		Delta int                  `json:"delta"`
		Base  string               `json:"base"`
		Count int                  `json:"count"`
		Gone  []int                `json:"gone"`
		Rows  [][2]json.RawMessage `json:"rows"`
	}
	if err := json.Unmarshal(body, &d); err != nil {
		t.Fatal(err)
	}
	if d.Delta != 1 || d.Base != heldTag {
		t.Fatalf("delta %d of %q, held %q", d.Delta, d.Base, heldTag)
	}
	out := []json.RawMessage{}
	g, in := 0, 0
	kept := func() {
		for k := 0; k < len(held); k++ {
			for in < len(d.Rows) && string(d.Rows[in][0]) == fmt.Sprint(len(out)) {
				out = append(out, d.Rows[in][1])
				in++
			}
			if g < len(d.Gone) && d.Gone[g] == k {
				g++
				continue
			}
			out = append(out, held[k])
		}
	}
	kept()
	for ; in < len(d.Rows); in++ {
		if string(d.Rows[in][0]) != fmt.Sprint(len(out)) {
			t.Fatalf("row for %s lands at %d", d.Rows[in][0], len(out))
		}
		out = append(out, d.Rows[in][1])
	}
	if g != len(d.Gone) || len(out) != d.Count {
		t.Fatalf("%d of %d gone, %d rows, want %d", g, len(d.Gone), len(out), d.Count)
	}
	return out
}

// TestListDelta: whatever happens to the chats between two reads, the held
// list with the difference applied is the full list byte for byte.
func TestListDelta(t *testing.T) {
	db, reg, _ := setup(t)
	rng := rand.New(rand.NewSource(5))
	clock := 0
	now := func() string { clock++; return fmt.Sprintf("2026-02-01T00:%02d:%02d.000Z", clock/60, clock%60) }
	n := 0
	add := func() {
		n++
		exec(t, db, `INSERT INTO chat_threads (id, title, metadata, created_at, updated_at) VALUES (?, ?, '{"activePath":["a"]}', ?, ?)`, fmt.Sprintf("t%d", n), "Chat", ts, now())
	}
	for i := 0; i < 200; i++ {
		add()
	}
	const path, delta = "/api/threads?fields=list", "/api/threads?fields=list&delta=1"
	first := getList(t, reg, delta, "")
	tag := first.Header().Get("ETag")
	var held []json.RawMessage
	if err := json.Unmarshal(first.Body.Bytes(), &held); err != nil || len(held) != 200 {
		t.Fatal(err, len(held))
	}
	if w := getList(t, reg, delta, tag); w.Code != 304 || w.Body.Len() != 0 {
		t.Fatalf("unchanged: %d, %d bytes", w.Code, w.Body.Len())
	}
	pick := func() string { return fmt.Sprintf("t%d", 1+rng.Intn(n)) }
	differences := 0
	for round := 0; round < 120; round++ {
		for e := rng.Intn(5); e >= 0; e-- {
			switch rng.Intn(6) {
			case 0:
				add()
			case 1:
				exec(t, db, `DELETE FROM chat_threads WHERE id = ?`, pick())
			case 2:
				exec(t, db, `UPDATE chat_threads SET title = ? WHERE id = ?`, fmt.Sprint("Renamed ", round), pick())
			case 3:
				exec(t, db, `UPDATE chat_threads SET is_favorited = 1 - is_favorited WHERE id = ?`, pick())
			default:
				exec(t, db, `UPDATE chat_threads SET updated_at = ? WHERE id = ?`, now(), pick())
			}
		}
		full := getList(t, reg, path, "")
		if old := getList(t, reg, path, tag); old.Code == 200 && old.Body.String() != full.Body.String() {
			t.Fatal("a client that did not ask got something else than the list")
		}
		got := getList(t, reg, delta, tag)
		if got.Code == 304 {
			if full.Header().Get("ETag") != tag {
				t.Fatal("304 for a list that changed")
			}
			continue
		}
		if got.Header().Get("ETag") != full.Header().Get("ETag") {
			t.Fatalf("ETag %s, the list's is %s", got.Header().Get("ETag"), full.Header().Get("ETag"))
		}
		if got.Body.Bytes()[0] == '[' {
			t.Fatalf("round %d: the whole list for a few changes", round)
		}
		differences++
		if got.Body.Len() > full.Body.Len()/2 {
			t.Fatalf("difference of %d bytes, the list is %d", got.Body.Len(), full.Body.Len())
		}
		held = applyDelta(t, held, tag, got.Body.Bytes())
		tag = got.Header().Get("ETag")
		joined := []byte{'['}
		for i, r := range held {
			if i > 0 {
				joined = append(joined, ',')
			}
			joined = append(joined, r...)
		}
		if string(append(joined, ']')) != full.Body.String() {
			t.Fatalf("round %d: the held list with the difference is not the list", round)
		}
	}
	if differences < 100 {
		t.Fatalf("only %d differences", differences)
	}
}

// TestListDeltaWholeList: what the server can't or shouldn't answer with a
// difference is the array every client reads.
func TestListDeltaWholeList(t *testing.T) {
	db, reg, _ := setup(t)
	for i := 0; i < 40; i++ {
		thread(t, db, fmt.Sprintf("t%02d", i), "Chat", `{}`)
	}
	const delta = "/api/threads?fields=list&delta=1"
	whole := func(name string, w *httptest.ResponseRecorder) string {
		t.Helper()
		if w.Code != 200 || w.Body.Bytes()[0] != '[' || w.Header().Get("ETag") != httpx.ETag(w.Body.Bytes()) {
			t.Fatalf("%s: %d %.40s", name, w.Code, w.Body)
		}
		return w.Header().Get("ETag")
	}
	whole("nothing held", getList(t, reg, delta, ""))
	whole("a list this server never sent", getList(t, reg, delta, `W/"1-abc"`))
	first := getList(t, reg, delta, "").Header().Get("ETag")
	exec(t, db, `UPDATE chat_threads SET title = 'All of them'`)
	whole("every chat changed", getList(t, reg, delta, first))

	// The list held while more than keptLists others were sent.
	last := getList(t, reg, delta, "").Header().Get("ETag")
	for i := 0; i <= keptLists; i++ {
		exec(t, db, `UPDATE chat_threads SET title = ? WHERE id = 't00'`, fmt.Sprint(i))
		getList(t, reg, delta, "")
	}
	whole("forgotten", getList(t, reg, delta, last))

	exec(t, db, `DELETE FROM chat_threads`)
	if w := getList(t, reg, delta, last); w.Body.String() != "[]" {
		t.Fatalf("no chats: %s", w.Body)
	}
	exec(t, db, `UPDATE chat_threads SET title = 'x'`)
	if w := getList(t, reg, delta, httpx.ETag([]byte("[]"))); w.Code != 304 {
		t.Fatalf("still none: %d", w.Code)
	}
}
