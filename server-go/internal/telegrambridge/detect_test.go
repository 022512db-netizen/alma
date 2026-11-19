package telegrambridge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestDetectJSCaseMappings(t *testing.T) {
	if got := jsLower("İSTANBUL @CT_Bot ΟΔΟΣ"); got != "i̇stanbul @ct_bot οδος" {
		t.Fatalf("jsLower = %q", got)
	}
	if got := jsUpper(" yes, straße ﬁne"); got != " YES, STRASSE FINE" {
		t.Fatalf("jsUpper = %q", got)
	}
}

func TestDetectStrictEqAndUTF16(t *testing.T) {
	if !strictEq(float64(9), true, float64(9)) || strictEq(nil, false, nil) || !strictEq(nil, true, nil) || strictEq("9", true, float64(9)) {
		t.Fatal("strictEq")
	}
	if u16cut("😀abc", 3) != "😀a" || u16len("😀a") != 3 {
		t.Fatal("utf16")
	}
}

func TestDetectGroupBoostRate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if r := groupBoostRate(-1); r != 0.2 {
		t.Fatalf("no file: %v", r)
	}
	p := filepath.Join(home, ".config", "alma", "group-settings.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	for _, c := range []struct {
		json string
		want float64
	}{
		{`{"defaults":{"randomBoostRate":0}}`, 0},
		{`{"defaults":{"randomBoostRate":0.5},"groups":{"-1":{"randomBoostRate":null}}}`, 0.2},
		{`{"defaults":{"randomBoostRate":0.5},"groups":{"-1":{"randomBoostRate":"0.7"}}}`, 0.7},
		{`{"defaults":{"randomBoostRate":0.5},"groups":{"-2":{"randomBoostRate":0.9}}}`, 0.5},
		{`{"defaults":{"randomBoostRate":{}}}`, 0},
		{`null`, 0.2},
		{`{bad`, 0.2},
	} {
		_ = os.WriteFile(p, []byte(c.json), 0o644)
		if r := groupBoostRate(-1); r != c.want {
			t.Errorf("%s: %v, want %v", c.json, r, c.want)
		}
	}
}

func TestDetectReadMood(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mood, e, v, ok := readMood(-5)
	if !ok || mood != "neutral" || e != 7 || v != 7 {
		t.Fatalf("defaults: %q %v %v %v", mood, e, v, ok)
	}
	dir := filepath.Join(home, ".config", "alma", "emotions")
	_ = os.MkdirAll(filepath.Join(dir, "context"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "base.md"), []byte("---\nmood: calm\nenergy: 2\nvalence: 8\n---\nbody"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "context", "-5.md"), []byte("---\n mood : tense \nvalence: x\n---\n"), 0o644)
	mood, e, v, ok = readMood(-5)
	if !ok || mood != "tense" || e != 2 || v == v {
		t.Fatalf("files: %q %v %v %v", mood, e, v, ok)
	}
	if parseMood("x\n---\na: 1\n---") != nil {
		t.Fatal("front matter must start the file")
	}
}

func TestDetectSkippedKeepsTwentyInMapOrder(t *testing.T) {
	b := &Bot{}
	add := func(id int64, n int) {
		items := make([]detectItem, n)
		for i := range items {
			items[i] = detectItem{senderName: "u", text: jsonx.FormatNumber(float64(i))}
		}
		b.addSkippedLocked(id, items, 7)
	}
	add(-2, 25)
	add(-1, 1)
	v := jsonx.MarshalString(b.skippedView())
	if want := `[[-2,[`; v[:len(want)] != want {
		t.Fatalf("view = %s", v)
	}
	if n := len(b.det.skipped[-2]); n != 20 || b.det.skipped[-2][0].Val("text") != "5" {
		t.Fatalf("kept %d from %v", n, b.det.skipped[-2][0])
	}
	b.clearSkipped(-2)
	b.clearSkipped(-9)
	if v := jsonx.MarshalString(b.skippedView()); v != `[[-1,[{"from":"u","text":"0","isBot":false,"timestamp":7}]]]` {
		t.Fatalf("after clear = %s", v)
	}
}
