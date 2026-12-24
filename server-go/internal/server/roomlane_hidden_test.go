package server

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/alma/server-go/internal/bots"
	"github.com/yetone/alma/server-go/internal/genreg"
	"github.com/yetone/alma/server-go/internal/threads"
	"github.com/yetone/alma/server-go/internal/threadshttp"
)

// Lanes made at once by a room's members are known as lanes before the
// first frame about each: the server's own observers hear it, with the id
// already hidden from clients. A restart knows them from the database.
func TestRoomLanesAreHiddenFromTheirFirstFrame(t *testing.T) {
	ctx := context.Background()
	db, dir := openBotsServerTestDB(t)
	t.Setenv("ALMA_USER_DATA_DIR", dir)
	s := &Server{cfg: Config{DataDir: dir}, db: db, Bots: bots.NewOrchestrator(bots.NewRegistry(func() *sql.DB { return db }, dir))}
	s.Threads = threads.New(func() string { return "" }, "", nil, nil, nil)
	s.Threads.EnableControls(&threads.Controls{Gen: &genreg.Registry{}, DB: s.DB})
	s.Threads.LocalHub = func() bool { return true }
	s.Threads.HiddenThread = s.lanes.Has
	var mu sync.Mutex
	var heard []string
	s.Threads.OnBroadcast = func(frame []byte) {
		mu.Lock()
		heard = append(heard, string(frame))
		mu.Unlock()
	}
	h := &serverBotHost{s: s, ths: &threadshttp.Service{DB: s.DB}}
	room, err := h.CreateRoomThread(ctx, "All", "openai:gpt", "")
	if err != nil {
		t.Fatal(err)
	}
	lanes := make([]string, 6)
	var wg sync.WaitGroup
	for i := range lanes {
		wg.Go(func() {
			id, err := h.CreateRoomLane(ctx, room, string(rune('a'+i)), "Room lane", "openai:gpt")
			if err != nil {
				t.Error(err)
			}
			lanes[i] = id
		})
	}
	wg.Wait()
	if s.lanes.Has(room) {
		t.Fatal("the room itself is hidden")
	}
	if got := s.shownThread(room); got != room {
		t.Fatalf("the room's cards show under %s", got)
	}
	mu.Lock()
	all := strings.Join(heard, "\n")
	mu.Unlock()
	restarted := &Server{}
	if err := restarted.lanes.Load(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, id := range lanes {
		if !s.lanes.Has(id) || !restarted.lanes.Has(id) {
			t.Errorf("lane %s is not known (after a restart: %v)", id, restarted.lanes.Has(id))
		}
		if !strings.Contains(all, `"id":"`+id+`"`) {
			t.Errorf("the server's observers missed lane %s", id)
		}
		if got := s.shownThread(id); got != room {
			t.Errorf("lane %s asks under %s, want its room", id, got)
		}
	}
	if restarted.lanes.Has(room) {
		t.Error("the room is a lane after a restart")
	}
}
