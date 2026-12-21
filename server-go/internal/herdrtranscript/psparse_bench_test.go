package herdrtranscript

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// psEnv is a `ps -E` environment as long as a herdr pane's (HQ: 2.6 KB),
// the pane's ids near its end.
func psEnv(i int) string {
	var b strings.Builder
	b.WriteString("TERM_PROGRAM=herdr SHELL=/bin/zsh TMPDIR=/var/folders/p5/bpgvyk7d63xgmrj1d3kg3lm00000gn/T/ HOME=/Users/u LOGNAME=u USER=u ")
	b.WriteString("PATH=/Users/u/.local/bin:/Users/u/sdk/go/bin:/Users/u/sdk/node/bin:/Users/u/.bun/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin ")
	for k := 0; b.Len() < 2400; k++ {
		fmt.Fprintf(&b, "VAR_%02d=/Users/u/some/fairly/long/value/number/%d ", k, k)
	}
	fmt.Fprintf(&b, "HERDR_PANE_ID=w%d-p1 HC_TERMINAL_ID=t-%04d COLORTERM=truecolor", i, i)
	return b.String()
}

// BenchmarkParseCodexPs is the Codex scan's reading of `ps -E` for 23
// codex processes (HQ's count), resumed and new ones.
func BenchmarkParseCodexPs(b *testing.B) {
	var lines []string
	for i := range 23 {
		cmd := "/Users/u/.local/bin/codex"
		if i%3 == 0 {
			cmd += " resume 0199aaaa-0000-7000-8000-00000000000" + fmt.Sprint(i%10)
		}
		lines = append(lines, fmt.Sprintf("%5d Sun Dec 20 10:%02d:00 2026     %s %s", 1000+i, i, cmd, psEnv(i)))
	}
	text := strings.Join(lines, "\n") + "\n"
	if n := len(ParseCodexPs(text, nil, time.UTC)); n != 23 {
		b.Fatalf("parsed %d", n)
	}
	b.ReportAllocs()
	for b.Loop() {
		ParseCodexPs(text, nil, time.UTC)
	}
}

// BenchmarkParseAgyPs is the agy scan's reading of `ps -E` for 13 agys.
func BenchmarkParseAgyPs(b *testing.B) {
	var lines []string
	for i := range 13 {
		lines = append(lines, fmt.Sprintf("%5d /Users/u/.local/bin/agy %s", 2000+i, psEnv(i)))
	}
	text := strings.Join(lines, "\n") + "\n"
	if n := len(ParseAgyPs(text)); n != 13 {
		b.Fatalf("parsed %d", n)
	}
	b.ReportAllocs()
	for b.Loop() {
		ParseAgyPs(text)
	}
}
