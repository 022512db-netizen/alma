package turns

import (
	"strings"
	"testing"
)

// webSearch.http.test.ts's "summarizes a page with the passages that match the query".
func TestWebSearchExcerptPicksMatchingPassages(t *testing.T) {
	md := "Welcome to our site. Subscribe to the newsletter for weekly updates and offers.\n\n" +
		strings.Repeat("Unrelated paragraph about gardening, tomatoes and the weather this spring.\n\n", 8) +
		"The Raft protocol elects a leader with randomized election timeouts between 150 and 300 ms.\n\n" +
		"北京今天的天气预报：晴转多云，气温零下三度到五度，北风二三级。"

	got, ok := buildExcerpt(md, "raft leader election timeout")
	if !ok || got == nil || *got != "The Raft protocol elects a leader with randomized election timeouts between 150 and 300 ms." {
		t.Fatalf("en excerpt = %v, %v", got, ok)
	}
	got, ok = buildExcerpt(md, "北京天气")
	if !ok || got == nil || !strings.Contains(*got, "晴转多云") || strings.Contains(*got, "newsletter") {
		t.Fatalf("zh excerpt = %v, %v", got, ok)
	}
	got, ok = buildExcerpt(md, "quantum chromodynamics")
	if !ok || got != nil {
		t.Fatalf("no match = %v, %v", got, ok)
	}

	// The budget: passages past 1200 UTF-16 units are cut, the best first, kept in page order.
	long := strings.Repeat("raft ", 300)
	got, ok = buildExcerpt("raft leader intro line here, long enough\n"+long, "raft leader")
	if !ok || got == nil || !strings.HasPrefix(*got, "raft leader intro") || !strings.HasSuffix(*got, "…") {
		t.Fatalf("budget excerpt = %v, %v", got, ok)
	}
}
