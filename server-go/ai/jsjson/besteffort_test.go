package jsjson

import "testing"

func TestBestEffortParse(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":1}`:                  `{"a":1}`,
		`{"command":"ls -la`:       `{"command":"ls -la"}`,
		`{"a":[1,2,{"b":tr`:        `{"a":[1,2,{"b":true}]}`,
		`{"a":"x\`:                 `{"a":"x"}`,
		`{"file_path":"/a","n":-`:  `{"file_path":"/a","n":-0}`,
		`{"a":"line1` + "\n" + `b`: `{"a":"line1\nb"}`,
		`[1, 2, abc`:               `[1,2,"abc"]`,
		`{'k': 'v'`:                `{"k":"v"}`,
		`{"a":nu`:                  `{"a":null}`,
		`{"a": 1.5e`:               `{"a":1.5}`,
		`{"v":1.2.3}`:              `{"v":"1.2.3"}`,
		`hello world`:              `"hello"`,
	} {
		v, ok := BestEffortParse(in)
		if !ok {
			t.Fatalf("%q failed", in)
		}
		if got := MarshalString(v); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
	// A key with no value yet is undefined (dropped on stringify).
	if v, _ := BestEffortParse(`{"a":1,"b"`); MarshalString(v) != `{"a":1}` {
		t.Fatal(MarshalString(v))
	}
	if _, ok := BestEffortParse(`{"a":x`); ok {
		t.Fatal("unknown token should fail")
	}
}
