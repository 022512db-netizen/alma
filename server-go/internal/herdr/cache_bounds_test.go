package herdr

import (
	"fmt"
	"testing"

	"github.com/yetone/alma/server-go/internal/herdrtranscript"
)

func TestLandedAndPRCacheBounds(t *testing.T) {
	lc := &landedCache{cache: map[string]*landedEntry{}}
	now := int64(100_000)
	for i := range maxLandedCache + 40 {
		lc.cache[fmt.Sprintf("dir-%d", i)] = &landedEntry{at: now - int64(i*100)}
	}
	lc.trimLocked(now)
	if got := len(lc.cache); got > maxLandedCache {
		t.Fatalf("landedCache len = %d, want <= %d", got, maxLandedCache)
	}

	pc := &prCache{cache: map[string]*prEntry{}}
	for i := range maxPRCache + 40 {
		pc.cache[fmt.Sprintf("key-%d", i)] = &prEntry{at: now - int64(i*100)}
	}
	pc.trimLocked(now, "key-0")
	if got := len(pc.cache); got > maxPRCache {
		t.Fatalf("prCache len = %d, want <= %d", got, maxPRCache)
	}
	if _, ok := pc.cache["key-0"]; !ok {
		t.Fatal("kept PR cache key was evicted")
	}
}

func TestChatTextIndexBoundedLRU(t *testing.T) {
	idx := &ChatTextIndex{}
	read := func() ([]*herdrtranscript.Item, error) {
		return []*herdrtranscript.Item{{Kind: "user", Text: "hello"}}, nil
	}
	for i := range maxChatTextFiles + 25 {
		if _, err := idx.entry(fmt.Sprintf("/tmp/s-%d.jsonl", i), 1, 10, read); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(idx.files); got != maxChatTextFiles {
		t.Fatalf("ChatTextIndex len = %d, want %d", got, maxChatTextFiles)
	}
	if _, ok := idx.files["/tmp/s-0.jsonl"]; ok {
		t.Fatal("oldest chat text entry was not evicted")
	}
	if _, ok := idx.files[fmt.Sprintf("/tmp/s-%d.jsonl", maxChatTextFiles+24)]; !ok {
		t.Fatal("newest chat text entry missing")
	}
}
