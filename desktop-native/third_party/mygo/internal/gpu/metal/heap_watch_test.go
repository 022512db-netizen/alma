//go:build darwin

package metal

import "testing"

func TestShouldReleaseHeap(t *testing.T) {
	const mb = 1 << 20
	for _, tc := range []struct {
		name             string
		free, objs, live uint64
		want             bool
	}{
		{"small heap", 4 * mb, 20 * mb, 16 * mb, false},
		{"free spans above 32 MiB", 33 * mb, 40 * mb, 30 * mb, true},
		{"uncollected slack above threshold", 4 * mb, 140 * mb, 50 * mb, true},
		{"large mostly live heap", 4 * mb, 140 * mb, 100 * mb, false},
		{"below 96 MiB objects threshold", 4 * mb, 90 * mb, 10 * mb, false},
	} {
		if got := shouldReleaseHeap(tc.free, tc.objs, tc.live); got != tc.want {
			t.Errorf("%s: shouldReleaseHeap(%d, %d, %d) = %v, want %v", tc.name, tc.free, tc.objs, tc.live, got, tc.want)
		}
	}
}
