package threadshttp

import (
	"fmt"
	"math/rand"
	"sort"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// searchWindowWhole is SearchThreads' window as it was read before
// searchWindow: every message of the thread parsed, then picked.
func searchWindowWhole(tx dbtx, id string, isMatched map[string]bool, contextSize, maxPerThread int) ([]any, bool, error) {
	messages, err := messagesTable.All(tx, `WHERE "thread_id" = ? ORDER BY "timestamp" ASC`, id)
	if err != nil {
		return nil, false, err
	}
	included := map[int]bool{}
outer:
	for i, m := range messages {
		mid, _ := m.(*jsonx.Object).Val("id").(string)
		if !isMatched[mid] {
			continue
		}
		for j := max(0, i-contextSize); j <= min(len(messages)-1, i+contextSize); j++ {
			included[j] = true
			if len(included) >= maxPerThread {
				break outer
			}
		}
	}
	if len(included) == 0 && len(messages) > 0 {
		for i := 0; i < min(3, len(messages)); i++ {
			included[i] = true
		}
	}
	idx := make([]int, 0, len(included))
	for i := range included {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	subset := make([]any, 0, len(idx))
	for _, i := range idx {
		subset = append(subset, messages[i])
	}
	return subset, len(messages) == 0, nil
}

// TestSearchWindowMatchesWholeRead: the windowed read gives the bytes the
// whole-thread read gave, on threads with tied timestamps, non-canonical JSON, and
// matches at the edges.
func TestSearchWindowMatchesWholeRead(t *testing.T) {
	db, _, _ := setup(t)
	rng := rand.New(rand.NewSource(7))
	var threads []string
	for ti := 0; ti < 40; ti++ {
		tid := fmt.Sprintf("t%02d", ti)
		thread(t, db, tid, tid, "{}")
		threads = append(threads, tid)
		n := []int{0, 1, 2, 3, 5, 30, 120}[ti%7]
		for i := 0; i < n; i++ {
			mid := fmt.Sprintf("%s-m%06d", tid, rng.Intn(1000000))
			stamp := fmt.Sprintf("2026-01-01T00:00:%02d.000Z", rng.Intn(10)) // many ties
			msg := fmt.Sprintf(`{"id":"u%d","role":"user","parts":[{"type":"text","text":"msg %d"}]}`, i, i)
			if i%4 == 0 {
				msg = fmt.Sprintf(`{ "role" : "assistant", "parts": [ {"type":"text","text":"x\u00e9%d"} ] }`, i) // not canonical
			}
			exec(t, db, `INSERT INTO chat_messages (id, thread_id, message, timestamp, metadata, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				mid, tid, msg, stamp, `{"k":1}`, ts, ts)
		}
	}
	check := func(plan string) {
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		checkThreads(t, tx, rng, threads, plan)
	}
	check("no index")
	exec(t, db, `CREATE INDEX idx_messages_version_info ON chat_messages(thread_id, timestamp, id, slot_id, created_at)`)
	check("version index")
}

func checkThreads(t *testing.T, tx dbtx, rng *rand.Rand, threads []string, plan string) {
	for _, tid := range threads {
		rows, err := tx.Query(`SELECT "id" FROM "chat_messages" WHERE "thread_id" = ?`, tid)
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for rows.Next() {
			var s string
			rows.Scan(&s)
			all = append(all, s)
		}
		rows.Close()
		for trial := 0; trial < 6; trial++ {
			matched := map[string]bool{}
			for _, s := range all {
				if rng.Intn(1+trial*3) == 0 {
					matched[s] = true
				}
			}
			ctxSize, maxPer := rng.Intn(4), 1+rng.Intn(25)
			want, wantEmpty, err := searchWindowWhole(tx, tid, matched, ctxSize, maxPer)
			if err != nil {
				t.Fatal(err)
			}
			for _, raw := range []bool{false, true} {
				got, gotEmpty, err := searchWindow(tx, tid, matched, ctxSize, maxPer, raw)
				if err != nil {
					t.Fatal(err)
				}
				if gotEmpty != wantEmpty || string(jsonx.Marshal(got)) != string(jsonx.Marshal(want)) {
					t.Fatalf("%s %s raw=%v ctx=%d max=%d:\n got %s\nwant %s", plan, tid, raw, ctxSize, maxPer, jsonx.Marshal(got), jsonx.Marshal(want))
				}
			}
		}
	}
}
