package refs

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func clueStrings(cs []*timeClue) []string {
	var out []string
	for _, c := range cs {
		out = append(out, string(jsonx.Marshal(c.object())))
	}
	return out
}

func TestExtractTimeCluesGrammar(t *testing.T) {
	anchor := time.Date(2031, 7, 2, 4, 0, 0, 0, time.UTC) // Wed 12:00 in Shanghai
	got, more, err := extractTimeClues("本周期不算，下周五 3点见。2031-07-03 至 2031-07-05 出差，后天、下个月、明年", anchor, true, "Asia/Shanghai")
	if err != nil || more {
		t.Fatal(err, more)
	}
	want := []string{
		`{"expression":"下周五 3点","date":"2031-07-11","endDate":null,"time":"03:00","offset":6,"quote":"本周期不算，下周五 3点见。"}`,
		`{"expression":"2031-07-03 至 2031-07-05","date":"2031-07-03","endDate":"2031-07-05","time":null,"offset":14,"quote":"2031-07-03 至 2031-07-05 出差，后天、下个月、明年"}`,
		`{"expression":"后天","date":"2031-07-04","endDate":null,"time":null,"offset":41,"quote":"2031-07-03 至 2031-07-05 出差，后天、下个月、明年"}`,
		`{"expression":"下个月","date":"2031-08-01","endDate":null,"time":null,"offset":44,"quote":"2031-07-03 至 2031-07-05 出差，后天、下个月、明年"}`,
		`{"expression":"明年","date":"2032-01-01","endDate":null,"time":null,"offset":48,"quote":"2031-07-03 至 2031-07-05 出差，后天、下个月、明年"}`,
	}
	gs := clueStrings(got)
	if len(gs) != len(want) {
		t.Fatalf("got %d clues: %v", len(gs), gs)
	}
	for i := range want {
		if gs[i] != want[i] {
			t.Errorf("clue %d:\n got %s\nwant %s", i, gs[i], want[i])
		}
	}
}

func TestClueNumberQuirks(t *testing.T) {
	cases := map[string]float64{"十": 10, "十二": 12, "二十": 20, "两": 2, "07": 7, "二三十": 20}
	for in, want := range cases {
		if got := clueNumber(in); got != want {
			t.Errorf("number(%q) = %v, want %v", in, got, want)
		}
	}
	if !math.IsNaN(clueNumber("二三")) {
		t.Errorf("number(二三) is not NaN")
	}
	if c := clueClock("下午十二点半"); c == nil || *c != "12:30" {
		t.Errorf("clock(下午十二点半) = %v", c)
	}
	if c := clueClock("凌晨十二点"); c == nil || *c != "00:00" {
		t.Errorf("clock(凌晨十二点) = %v", c)
	}
}

func TestParseModelAnswer(t *testing.T) {
	if parseModelAnswer("```json\n[{\"expression\":\" x \",\"date\":null}]\n```") == nil {
		t.Error("fenced answer rejected")
	}
	for _, bad := range []string{`[{"expression":"x"}]`, `[{"expression":"x","date":"2031-02-30"}]`, `[{"expression":"x","date":null,"time":"24:00"}]`, `nope`} {
		if parseModelAnswer(bad) != nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestParseWithModelDefersPluginModel(t *testing.T) {
	small := func(context.Context, string, string) (string, bool, bool) { return "", false, false }
	_, _, _, err := parseWithModel(context.Background(), small, "明天", time.Now(), true, "Asia/Shanghai")
	if !errors.Is(err, ErrTimeCluesNode) {
		t.Fatalf("err %v", err)
	}
}
