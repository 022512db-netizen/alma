package turns

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/ai"
	"github.com/yetone/alma/server-go/ai/jsjson"
)

// TestTrackerMatchesOld: the tracker that skips an unchanged tool input
// sends the deltas the one that re-read every input each chunk sent, over
// random streams (inputs growing, replaced, retyped, numbers changing, tools
// finishing, parts dropped, snapshots sharing strings or not).
func TestTrackerMatchesOld(t *testing.T) {
	words := []string{"a", "héllo ", "世界", "😀x", " ", "\n", "{\"k\":1}", "ü"}
	for seed := int64(1); seed <= 60; seed++ {
		rng := rand.New(rand.NewSource(seed))
		word := func() string {
			var b strings.Builder
			for n := 1 + rng.Intn(3); n > 0; n-- {
				b.WriteString(words[rng.Intn(len(words))])
			}
			return b.String()
		}
		live := ai.UIMessage{ID: "m", Role: "assistant"}
		newT, oldT := &tracker{epoch: "e"}, &oldTracker{epoch: "e"}
		newT.init(nil)
		oldT.init(nil)
		for step := 0; step < 300; step++ {
			n := len(live.Parts)
			switch r := rng.Intn(20); {
			case n == 0 || r == 0:
				if rng.Intn(2) == 0 {
					live.Parts = append(live.Parts, ai.UIMessagePart{Type: "text", State: "streaming"})
				} else {
					live.Parts = append(live.Parts, ai.UIMessagePart{Type: "tool-Write", ToolCallID: fmt.Sprintf("c%d", step), State: "input-streaming",
						Input: jsjson.Obj("path", word(), "content", "", "n", float64(1))})
				}
			case r == 1 && n > 1:
				live.Parts = live.Parts[:n-1]
			default:
				p := &live.Parts[rng.Intn(n)]
				if p.Type == "text" {
					if rng.Intn(10) == 0 {
						p.State = "done"
					} else {
						p.Text += word()
					}
					break
				}
				in, _ := p.Input.(*jsjson.Object)
				switch rng.Intn(9) {
				case 0, 1, 2, 3:
					v, _ := in.Get("content")
					s, _ := v.(string)
					in.Set("content", s+word())
				case 4:
					in.Set("n", float64(rng.Intn(3)))
				case 5:
					in.Set("content", word()) // not a prefix
				case 6:
					if rng.Intn(2) == 0 {
						in.Set("path", []any{word(), float64(2)})
					} else {
						in.Set("path", word())
					}
				case 7:
					p.State = "output-available"
					p.Output = word()
				case 8:
					in.Set(fmt.Sprintf("k%d", rng.Intn(3)), jsjson.Obj("x", word()))
				}
			}
			snap := live.Clone()
			if rng.Intn(4) == 0 { // fresh strings: every identity changes
				for i := range snap.Parts {
					snap.Parts[i].Text = strings.Clone(snap.Parts[i].Text)
					if in, ok := snap.Parts[i].Input.(*jsjson.Object); ok {
						for _, k := range in.Keys() {
							if v, _ := in.Get(k); v != nil {
								if s, ok := v.(string); ok {
									in.Set(k, strings.Clone(s))
								}
							}
						}
					}
				}
			}
			old := live.Clone()
			got := bytes.Join(asBytes(newT.deltas("m", "t", snap.Parts)), []byte("\n"))
			want := bytes.Join(asBytes(oldT.deltas("m", "t", old.Parts)), []byte("\n"))
			if !bytes.Equal(got, want) {
				t.Fatalf("seed %d step %d:\n got %s\nwant %s", seed, step, got, want)
			}
		}
	}
}

func asBytes[T ~[]byte](in []T) [][]byte {
	out := make([][]byte, len(in))
	for i, b := range in {
		out[i] = b
	}
	return out
}
