package jsonx

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// strRef is str without the eight-byte scan.
func strRef(s string) (bool, int) {
	i := 1
	ascii := true
	start := i
	for i < len(s) {
		b := s[i]
		switch {
		case b == '"':
			if !ascii && !utf8.ValidString(s[start:i]) {
				return false, i
			}
			return true, i + 1
		case b < 0x20:
			return false, i
		case b == '\\':
			if i+1 >= len(s) {
				return false, i
			}
			switch s[i+1] {
			case '"', '\\', 'b', 'f', 'n', 'r', 't':
				i += 2
			case 'u':
				if i+6 > len(s) || s[i+2] != '0' || s[i+3] != '0' {
					return false, i
				}
				h, l := s[i+4], s[i+5]
				if h != '0' && h != '1' {
					return false, i
				}
				v, ok := lowerHex(l)
				if !ok {
					return false, i
				}
				if h == '0' {
					switch v {
					case '\b', '\t', '\n', '\f', '\r':
						return false, i
					}
				}
				i += 6
			default:
				return false, i
			}
		default:
			if b >= utf8.RuneSelf {
				ascii = false
			}
			i++
		}
	}
	return false, i
}

func TestStrScanMatchesBytewise(t *testing.T) {
	inserts := []string{`"`, `\\`, `\"`, `\n`, `\u001f`, `\u0009`, `\/`, "\x00", "\x1f", "\t", " ", "~", "\x7f",
		"é", "中", "\xff", "\xc3", "😀", "!", "#", "[", "]", "a\\", "\\u00"}
	for n := 0; n < 24; n++ {
		for _, ins := range inserts {
			for at := 0; at <= n; at++ {
				body := strings.Repeat("a", at) + ins + strings.Repeat("b", n-at)
				for _, s := range []string{`"` + body + `"`, `"` + body + `"xyz`, `"` + body} {
					c := canon{s: s}
					got := c.str()
					want, wantI := strRef(s)
					if got != want || (got && c.i != wantI) {
						t.Fatalf("%q: str %v at %d, bytewise %v at %d", s, got, c.i, want, wantI)
					}
				}
			}
		}
	}
}

func BenchmarkStr(b *testing.B) {
	s := `"` + strings.Repeat("Kubernetes deploy rollout latency cache index migration, 中文 ", 40) + `"`
	b.SetBytes(int64(len(s)))
	for b.Loop() {
		c := canon{s: s}
		if !c.str() {
			b.Fatal("bad")
		}
	}
}

var benchStrs = func() []string {
	out := []string{}
	for _, s := range []string{"bench-0001-m12", "user", "text", "Big conversation", "2026-11-15T00:00:00.000Z", "bench:model",
		"Kubernetes deploy rollout latency cache index migration sqlite thread websocket renderer streaming token budget provider",
		"rg -n cache\nline two\tand \"quoted\" text with 中文 here"} {
		out = append(out, `"`+strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(s, `"`, `\"`), "\n", `\n`), "\t", `\t`)+`"`)
	}
	return out
}()

func BenchmarkStrMix(b *testing.B) {
	for b.Loop() {
		for _, s := range benchStrs {
			c := canon{s: s}
			c.str()
		}
	}
}

func BenchmarkStrMixRef(b *testing.B) {
	for b.Loop() {
		for _, s := range benchStrs {
			strRef(s)
		}
	}
}
