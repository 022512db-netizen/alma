package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// msgRawField through the index reads what a full decode reads.
func TestICRawFieldMatchesDecode(t *testing.T) {
	raws := []string{
		`{"type":"tool-Read","toolCallId":"c1","parentToolCallId":"task1","output":"a\nb\t\"c\"","durationMs":40}`,
		` { "parentToolCallId" : "t2" , "x" : [1, {"y": "}"}], "asyncAgentLaunched": true } `,
		`{"parentToolCallId":"first","parentToolCallId":"last"}`,
		`{"reasoningDurationMs":1200.5,"providerMetadata":{"anthropic":{"signature":"s"}}}`,
		`{"parentToolCallId":null}`,
		`[1,2]`, `"str"`, `{"broken":`, ``,
	}
	for _, r := range raws {
		pt := &api.Part{Raw: json.RawMessage(r)}
		for _, key := range []string{"parentToolCallId", "asyncAgentLaunched", "reasoningDurationMs", "providerMetadata", "x", "missing"} {
			var got, want any
			gok := msgRawField(pt, key, &got)
			var mm map[string]json.RawMessage
			wok := json.Unmarshal([]byte(r), &mm) == nil
			if wok {
				v, ok := mm[key]
				wok = ok && json.Unmarshal(v, &want) == nil
			}
			if gok != wok || (gok && !jsonEq(got, want)) {
				t.Errorf("%s / %s: got %v %v, want %v %v", r, key, gok, got, wok, want)
			}
		}
	}
}

func jsonEq(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// Drawing a big chat's Task cards asks each part's parentToolCallId every
// frame; past the first pass that must not decode the parts again.
func TestICAcpChildrenRepeatIsCheap(t *testing.T) {
	s := icSloanThread("t0", false)
	scan := func() (d time.Duration, n int) {
		start := time.Now()
		for i := range s.Messages {
			n += len(msgAcpChildren(&s.Messages[i], "task0"))
		}
		return time.Since(start), n
	}
	first, n := scan()
	again, n2 := scan()
	if n == 0 || n != n2 {
		t.Fatalf("children: %d then %d", n, n2)
	}
	t.Logf("first %v, again %v", first, again)
	if again > 2*time.Millisecond && again*5 > first {
		t.Errorf("a repeat scan took %v (first %v): the parts are decoded again", again, first)
	}
}
