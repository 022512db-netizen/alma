package browserenv

import (
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func parse(t *testing.T, s string) any {
	t.Helper()
	v, err := jsonx.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestNormalize(t *testing.T) {
	long := strings.Repeat("é", 39) + "😀x"
	envs := Normalize(parse(t, `[
		{"id":"work","name":"  Work ","color":"red"},
		{"id":"default","name":"D"},
		{"id":"work","name":"Again"},
		{"id":"Up","name":"Upper"},
		{"id":"two","name":"WORK"},
		{"id":"three","name":"   "},
		{"id":"four","name":"Four","color":"toString"},
		{"id":"five","name":"Five","color":"mauve"},
		{"id":"long","name":"`+long+`"},
		5, null, {"name":"no id"}
	]`))
	got := []string{}
	for _, e := range envs {
		got = append(got, e.ID+"|"+e.Name+"|"+e.Color)
	}
	want := []string{"work|Work|red", "four|Four|toString", "five|Five|blue", "long|" + strings.Repeat("é", 39) + "�|blue"}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if AnyLossy(envs[:3]) || !envs[3].Lossy {
		t.Fatal("lossy")
	}
	if Normalize(parse(t, `{"id":"x"}`)) != nil {
		t.Fatal("not an array")
	}
}

func TestFindAndError(t *testing.T) {
	st, _ := jsonx.AsObject(parse(t, `{"browser":{"environments":[{"id":"work","name":"Büro"}]}}`))
	envs := FromSettings(st)
	for _, k := range []string{"", "default", " DEFAULT ", "work", "WORK", "büro", "BÜRO"} {
		if _, ok := Find(envs, k); !ok {
			t.Errorf("%q not found", k)
		}
	}
	if got := UnknownError(envs, "nope"); got != `No browser environment named "nope". Environments: "default", "Büro".` {
		t.Fatal(got)
	}
	if UnknownError(envs, "work") != "" || UnknownError(nil, "") != "" {
		t.Fatal("known env errs")
	}
	if FromSettings(nil) != nil {
		t.Fatal("nil settings")
	}
}
