package discordbridge

import (
	"database/sql"
	"reflect"
	"testing"
)

func TestPickerParseIntJS(t *testing.T) {
	for _, c := range []struct {
		in    string
		n     int
		isNum bool
	}{
		{"0", 0, true}, {"12", 12, true}, {" 3x", 3, true}, {"-1", -1, true}, {"+2", 2, true},
		{"x", 0, false}, {"", 0, false}, {"-", 0, false}, {" 7", 7, true},
	} {
		n, ok := parseIntJS(c.in)
		if n != c.n || ok != c.isNum {
			t.Errorf("parseInt(%q) = %d %v, want %d %v", c.in, n, ok, c.n, c.isNum)
		}
	}
}

func TestPickerModels(t *testing.T) {
	for _, c := range []struct {
		in   sql.NullString
		want []string
		ok   bool
	}{
		{sql.NullString{}, []string{}, true},
		{sql.NullString{Valid: true, String: `["a","b"]`}, []string{"a", "b"}, true},
		{sql.NullString{Valid: true, String: `"[\"a\"]"`}, []string{"a"}, true},
		{sql.NullString{Valid: true, String: `"nope"`}, []string{}, true},
		{sql.NullString{Valid: true, String: `"5"`}, nil, false},
		{sql.NullString{Valid: true, String: `{}`}, []string{}, true},
		{sql.NullString{Valid: true, String: `[1]`}, nil, false},
		{sql.NullString{Valid: true, String: `{`}, nil, false},
	} {
		got, ok := pickerModels(c.in)
		if ok != c.ok || (ok && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("pickerModels(%q) = %v %v, want %v %v", c.in.String, got, ok, c.want, c.ok)
		}
	}
}

func TestPickerFits(t *testing.T) {
	long := ""
	for i := 0; i < 50; i++ {
		long += "😀" // two UTF-16 units each: 100
	}
	if !fits(long) || fits(long+"a") || fits("") {
		t.Error("fits: the 1..100 UTF-16 units of discord.js's validators")
	}
}
