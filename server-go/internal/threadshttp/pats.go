package threadshttp

// POST /api/threads/:id/pat: "你拍了拍 Alma" on every device (Discord: Alex,
// "拍了拍alma的小字提醒也要实现多端同步"). A phone's double tap on her face
// leaves a small centered line in the conversation; the line used to live
// in that phone's own storage only. The pat goes into metadata.pats (epoch
// ms, sorted, taps a moment apart one pat, the newest few kept), written
// with skipUpdatedAt so a pat never moves the thread in the list, and
// pats_updated {threadId, pats} tells the other devices.
//
// Body {at?: ms}; left out, now. Answers {pats}.

import (
	"context"
	"database/sql"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/yetone/alma/server-go/internal/httpx"
	"github.com/yetone/alma/server-go/internal/jsonx"
	"github.com/yetone/alma/server-go/internal/router"
)

const (
	patsCap = 40    // older ones scroll out of reach long before this
	patsGap = 3_000 // taps closer than this are one pat (PersonalPats.add)
)

func registerPats(r *router.Registry, s *Service) {
	r.Handle(http.MethodPost, "/api/threads/:id/pat", Group, true, s.pat)
}

// patList reads metadata.pats: the numbers in it, sorted.
func patList(v any) []float64 {
	arr, _ := v.([]any)
	out := make([]float64, 0, len(arr))
	for _, x := range arr {
		if n, ok := x.(float64); ok && n > 0 && !math.IsInf(n, 0) && !math.IsNaN(n) {
			out = append(out, math.Floor(n))
		}
	}
	sort.Float64s(out)
	return out
}

// addPat is pats with at added, unless a pat already sits within patsGap of
// it; the newest patsCap are kept.
func addPat(pats []float64, at float64) ([]float64, bool) {
	for _, p := range pats {
		if math.Abs(p-at) < patsGap {
			return pats, false
		}
	}
	next := append(append([]float64{}, pats...), at)
	sort.Float64s(next)
	if len(next) > patsCap {
		next = next[len(next)-patsCap:]
	}
	return next, true
}

func patsJSON(pats []float64) []any {
	out := make([]any, len(pats))
	for i, p := range pats {
		out[i] = p
	}
	return out
}

func (s *Service) pat(w http.ResponseWriter, r *http.Request, body []byte, over bool) error {
	db, err := s.writeDB()
	if err != nil {
		return err
	}
	threadID := router.Param(r, "id")
	at := float64(time.Now().UnixMilli())
	if len(body) > 0 {
		in, ok := jsonBody(r, body, over)
		if !ok {
			httpx.JSON(w, r, http.StatusBadRequest, patObj("error", "invalid body"))
			return nil
		}
		if n, ok := in.Val("at").(float64); ok && n > 0 && !math.IsInf(n, 0) {
			at = math.Floor(n)
		}
	}
	ctx := r.Context()
	var pats []float64
	found, written := false, false
	err = writeTx(ctx, db, func(tx *sql.Tx) error {
		existing, err := threadsTable.One(tx, `WHERE "id" = ?`, threadID)
		if err != nil || existing == nil {
			return err
		}
		found = true
		var cur *jsonx.Object
		switch m := existing.Val("metadata").(type) {
		case nil:
			cur = jsonx.NewObject()
		case *jsonx.Object:
			cur = m
		default:
			return errDefer // metadata that isn't an object stays as it is
		}
		pats, written = addPat(patList(cur.Val("pats")), at)
		if !written {
			return nil
		}
		patch := jsonx.NewObject()
		patch.Set("pats", patsJSON(pats))
		upd := jsonx.NewObject()
		upd.Set("metadata", patch)
		_, err = updateRow(tx, threadID, upd, true)
		return err
	})
	if err != nil {
		httpx.JSON(w, r, http.StatusConflict, patObj("error", "pat not saved"))
		return nil
	}
	if !found {
		httpx.JSON(w, r, http.StatusNotFound, patObj("error", "Thread not found"))
		return nil
	}
	if written {
		s.broadcastPats(ctx, threadID, pats)
	}
	httpx.JSON(w, r, http.StatusOK, patObj("pats", patsJSON(pats)))
	return nil
}

func (s *Service) broadcastPats(ctx context.Context, threadID string, pats []float64) {
	ev := jsonx.NewObject()
	ev.Set("threadId", threadID)
	ev.Set("pats", patsJSON(pats))
	s.broadcast(ctx, "pats_updated", ev)
}

func patObj(k string, v any) *jsonx.Object {
	o := jsonx.NewObject()
	o.Set(k, v)
	return o
}
