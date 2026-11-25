package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Recently Deleted: the list decodes, Restore answers the thread, Delete
// Now purges, and the server's 404/409 come back as *Error.
func TestTrashRequests(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.EscapedPath()+" "+string(b))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/trash/threads":
			_, _ = w.Write([]byte(`{"threads":[
				{"id":"t2","title":"Trip plan","deletedAt":"2026-11-24T10:00:00.000Z","expiresAt":"2026-12-24T10:00:00.000Z","messageCount":12},
				{"id":"t1","title":"","deletedAt":"2026-11-01T08:30:00.000Z","expiresAt":"2026-12-01T08:30:00.000Z","messageCount":0}]}`))
		case r.URL.Path == "/api/trash/threads/t2/restore":
			_, _ = w.Write([]byte(`{"thread":{"id":"t2","title":"Trip plan","isGenerating":false,"createdAt":"2026-11-20T10:00:00.000Z","updatedAt":"2026-11-24T09:00:00.000Z"}}`))
		case r.URL.Path == "/api/trash/threads/gone/restore":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"Thread not found in trash"}`))
		case r.URL.Path == "/api/trash/threads/dup/restore":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"A thread with this id already exists"}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL)
	ctx := context.Background()

	list, err := c.TrashedThreads(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "t2" || list[0].Title != "Trip plan" || list[0].MessageCount != 12 {
		t.Fatalf("list: %+v", list)
	}
	if want := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC); !list[0].ExpiresAt.Equal(want) {
		t.Fatalf("expiresAt %v, want %v", list[0].ExpiresAt, want)
	}
	if want := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC); !list[0].DeletedAt.Equal(want) {
		t.Fatalf("deletedAt %v, want %v", list[0].DeletedAt, want)
	}

	th, err := c.RestoreThread(ctx, "t2")
	if err != nil || th.ID != "t2" || th.Title != "Trip plan" || th.UpdatedAt == "" {
		t.Fatalf("restore: %+v %v", th, err)
	}
	for id, status := range map[string]int{"gone": http.StatusNotFound, "dup": http.StatusConflict} {
		_, err := c.RestoreThread(ctx, id)
		var e *Error
		if !errors.As(err, &e) || e.Status != status || e.Message == "" {
			t.Fatalf("restore %s: %v, want %d", id, err, status)
		}
	}
	if err := c.PurgeTrashedThread(ctx, "a/b"); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"GET /api/trash/threads ",
		"POST /api/trash/threads/t2/restore {}",
		"POST /api/trash/threads/gone/restore {}",
		"POST /api/trash/threads/dup/restore {}",
		"DELETE /api/trash/threads/a%2Fb ",
	}
	// The map's two restores come in either order.
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[4] != want[4] ||
		!(got[2] == want[2] && got[3] == want[3] || got[2] == want[3] && got[3] == want[2]) {
		t.Fatalf("requests:\n%q\nwant\n%q", got, want)
	}
}

func TestTrashedThreadDaysLeft(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		expires time.Time
		want    int
	}{
		{now.Add(30 * 24 * time.Hour), 30},
		{now.Add(29*24*time.Hour + time.Minute), 30}, // part of a day counts
		{now.Add(24 * time.Hour), 1},
		{now.Add(time.Hour), 1},
		{now, 0},
		{now.Add(-time.Hour), 0},
		{time.Time{}, 0},
	} {
		if got := (TrashedThread{ExpiresAt: tc.expires}).DaysLeft(now); got != tc.want {
			t.Errorf("DaysLeft(%v) = %d, want %d", tc.expires.Sub(now), got, tc.want)
		}
	}
}
