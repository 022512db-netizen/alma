package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unsafe"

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

// Threads fetched again and again bring new Raws each time: the index
// keeps at most two generations of them, and a chat's parts asked every
// frame stay indexed through the turnover.
func TestICRawIndexBounded(t *testing.T) {
	big := `{"type":"tool-Read","parentToolCallId":"p","output":"` + strings.Repeat("x", 30000) + `"}`
	live := make([]json.RawMessage, 50)
	for i := range live {
		live[i] = json.RawMessage(big)
	}
	for round := 0; round < 40; round++ {
		for i := 0; i < 1000; i++ { // a refetch: all new slices
			icRawFields(json.RawMessage(big))
		}
		for _, r := range live {
			icRawFields(r)
		}
	}
	n, b := icRawHeld()
	if n > 2*icRawCap || b > 2*icRawBytes+len(big) {
		t.Fatalf("index holds %d entries, %d MB of Raw", n, b>>20)
	}
	icRawMu.Lock()
	for _, r := range live {
		k := icRawKey{unsafe.SliceData(r), len(r)}
		if icRawCache[k] == nil && icRawOld[k] == nil {
			icRawMu.Unlock()
			t.Fatalf("a part read every round fell out of the index")
		}
	}
	icRawMu.Unlock()
}
