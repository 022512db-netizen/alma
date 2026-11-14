package terminal

import (
	"math"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestUTF8StreamSplitsAcrossReads(t *testing.T) {
	var d utf8Stream
	b := []byte("a中b😀")
	var got string
	for i := range b {
		got += d.Decode(b[i : i+1])
	}
	got += d.End()
	if got != "a中b😀" {
		t.Fatalf("got %q", got)
	}
	// A truncated sequence at the end is U+FFFD, as StringDecoder.end().
	d = utf8Stream{}
	got = d.Decode([]byte{'x', 0xE4, 0xB8}) + d.End()
	if got != "x�" {
		t.Fatalf("truncated: %q", got)
	}
}

func TestScrollbackKeepsLast100kUnits(t *testing.T) {
	var sb scrollback
	sb.append(strings.Repeat("a", 60_000))
	sb.append(strings.Repeat("b", 60_000))
	if sb.units != scrollbackMax || len(sb.s) != scrollbackMax || !strings.HasPrefix(sb.s, strings.Repeat("a", 40_000)+"b") {
		t.Fatalf("units=%d len=%d", sb.units, len(sb.s))
	}
	// A cut through a surrogate pair keeps the lone low half, written as
	// JSON.stringify writes it.
	sb = scrollback{}
	sb.append("😀" + strings.Repeat("c", scrollbackMax-1))
	if sb.units != scrollbackMax {
		t.Fatalf("units=%d", sb.units)
	}
	jb, _ := wtf8String(sb.s).MarshalJSON()
	if j := string(jb); !strings.HasPrefix(j, `"\ude00ccc`) {
		t.Fatalf("json %.30s", j)
	}
	if got := jsUTF8(sb.s[:3]); string(got) != "�" {
		t.Fatalf("jsUTF8 lone surrogate: %q", got)
	}
}

func TestStripANSIAndReadableOutput(t *testing.T) {
	in := "\x1b]0;title\x07\x1b[1;32mgreen\x1b[0m\x1b=\x01ok\r\n" +
		"printf '%s\\n' __ALMA_S_x__; ls; printf '%s:%s\\n' __ALMA_E_x__ \"$?\"\r\n__ALMA_S_x__\r\nfile\r\n__ALMA_E_x__:0\r\n"
	if got := readableOutput(in); got != "greenok\nfile\n" {
		t.Fatalf("readable %q", got)
	}
	if got := StripANSI("a\tb\x1b[2Kc\u009b31md"); got != "a\tbcd" {
		t.Fatalf("strip %q", got)
	}
}

func TestExecParse(t *testing.T) {
	start, end := "__ALMA_S_n__", "__ALMA_E_n__"
	re := regexp.MustCompile(regexp.QuoteMeta(end) + `:(-?[0-9]+)`)
	buf := "$ printf '%s\\n' __ALMA_S_n__; printf 'a\\n\\n\\n\\nb\\n'; false; printf '%s:%s\\n' __ALMA_E_n__ \"$?\"\r\n" +
		"__ALMA_S_n__\r\na\r\n\r\n\r\n\r\nb\r\n__ALMA_E_n__:1\r\n$ "
	if _, _, ok := execParse(buf[:len(buf)-20], start, end, re); ok {
		t.Fatal("finished before the end marker")
	}
	out, code, ok := execParse(buf, start, end, re)
	if !ok || out != "a\nb" || code != 1 {
		t.Fatalf("out=%q code=%v ok=%v", out, code, ok)
	}
	if _, code, _ := execParse(start+"\n"+end+":-2\n", start, end, re); code != -2 {
		t.Fatalf("negative code %v", code)
	}
}

func TestWriteData(t *testing.T) {
	if b, ok := writeData("é", true); !ok || string(b) != "é" {
		t.Fatalf("string: %q %v", b, ok)
	}
	if _, ok := writeData(nil, false); ok {
		t.Fatal("absent data must throw")
	}
	arr := []any{float64(104), float64(361), float64(-1), "7", nil, true}
	b, ok := writeData(arr, true)
	if runtime.GOOS == "windows" {
		if ok {
			t.Fatal("node-pty on Windows takes strings only")
		}
		return
	}
	if !ok || string(b) != "h\x69\xff\x07\x00\x01" {
		t.Fatalf("array: %v %v", b, ok)
	}
	o := jsonx.NewObject()
	o.Set("type", "Buffer")
	o.Set("data", []any{float64(65)})
	if b, ok := writeData(o, true); !ok || string(b) != "A" {
		t.Fatalf("Buffer json: %q %v", b, ok)
	}
	o = jsonx.NewObject()
	o.Set("length", float64(2))
	o.Set("0", float64(66))
	if b, ok := writeData(o, true); !ok || string(b) != "B\x00" {
		t.Fatalf("array-like: %q %v", b, ok)
	}
	if _, ok := writeData(float64(3), true); ok {
		t.Fatal("number must throw")
	}
}

func TestPathname(t *testing.T) {
	for in, want := range map[string]string{
		"/ws/terminal/abc?x=1":        "/ws/terminal/abc",
		`/ws\terminal\abc`:            "/ws/terminal/abc",
		"/x/../ws/terminal/a b":       "/ws/terminal/a%20b",
		"/ws/./terminal/%2e%2E/t/":    "/ws/t/",
		"/ws/terminal/id#frag":        "/ws/terminal/id",
		"/ws/terminal/{x}":            "/ws/terminal/%7Bx%7D",
		"/ws/terminal/é":              "/ws/terminal/%C3%A9",
		"/../../ws/terminal/term_1_a": "/ws/terminal/term_1_a",
	} {
		if got := Pathname(in); got != want {
			t.Errorf("Pathname(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGridAndInt32(t *testing.T) {
	if _, ok := normalizeGrid(1, 10); ok {
		t.Fatal("1 col accepted")
	}
	if _, ok := normalizeGrid(nan, 10); ok {
		t.Fatal("NaN accepted")
	}
	if g, ok := normalizeGrid(100.9, 30.2); !ok || g != (grid{100, 30}) {
		t.Fatalf("grid %v", g)
	}
	if toInt32(4294967296+5) != 5 || toInt32(2147483648) != math.MinInt32 || toInt32(math.Inf(1)) != 0 {
		t.Fatal("toInt32")
	}
}

func TestStrictEq(t *testing.T) {
	if !strictEq(nil, nil) || strictEq(nil, "") || !strictEq("a", "a") || strictEq(float64(1), "1") || strictEq([]any{}, []any{}) {
		t.Fatal("strictEq")
	}
}

func TestGenerateID(t *testing.T) {
	if !regexp.MustCompile(`^term_\d{13}_[0-9a-z]{7}$`).MatchString(generateID()) {
		t.Fatal(generateID())
	}
}

func TestReqQuery(t *testing.T) {
	q, ok := parseQuery("threadId=a&threadId=b&raw=1")
	if !ok {
		t.Fatal("defer")
	}
	if a, ok := q["threadId"].([]any); !ok || len(a) != 2 || q["raw"] != "1" {
		t.Fatalf("%v", q)
	}
}
