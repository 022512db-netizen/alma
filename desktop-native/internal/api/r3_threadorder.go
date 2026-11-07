package api

import (
	"sort"
	"strings"
	"time"
)

// r3SortThreads orders the sidebar list the way origin's
// newChatThreadManager.getThreads does: favorites, pinned favorites (manual
// order desc), then recency, with the id as the tie-break. The server's own
// order leaves equal updatedAt values in row order.
func r3SortThreads(ts []Thread) {
	at := func(s string) int64 {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return 0
		}
		return t.UnixMilli()
	}
	b2i := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	ord := func(f *float64) float64 {
		if f == nil {
			return 0
		}
		return *f
	}
	sort.SliceStable(ts, func(i, j int) bool {
		a, b := &ts[i], &ts[j]
		if a.IsFavorited != b.IsFavorited {
			return b2i(a.IsFavorited) > b2i(b.IsFavorited)
		}
		if a.IsFavoritePinned != b.IsFavoritePinned {
			return b2i(a.IsFavoritePinned) > b2i(b.IsFavoritePinned)
		}
		if a.IsFavoritePinned && b.IsFavoritePinned && ord(a.FavoritePinnedOrder) != ord(b.FavoritePinnedOrder) {
			return ord(a.FavoritePinnedOrder) > ord(b.FavoritePinnedOrder)
		}
		if ta, tb := at(a.UpdatedAt), at(b.UpdatedAt); ta != tb {
			return ta > tb
		}
		return strings.Compare(a.ID, b.ID) < 0
	})
}
