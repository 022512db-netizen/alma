package authbase

import (
	"math"
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestURL(t *testing.T) {
	t.Setenv(Env, "")
	if got := URL("https://api.github.com/user"); got != "https://api.github.com/user" || Testing() {
		t.Fatalf("off: %s", got)
	}
	t.Setenv(Env, "http://127.0.0.1:9/")
	if got := URL("https://api.github.com/user?x=1"); got != "http://127.0.0.1:9/api.github.com/user?x=1" || !Testing() {
		t.Fatalf("on: %s", got)
	}
	if got := URL("http://plain/x"); got != "http://plain/x" {
		t.Fatalf("http: %s", got)
	}
}

func TestJS(t *testing.T) {
	obj, _ := jsonx.Parse([]byte(`{"a":{"b":0},"s":"xy","n":null}`))
	if _, err := Get(nil, "k"); err == nil || err.Error() != "Cannot read properties of null (reading 'k')" {
		t.Fatalf("null: %v", err)
	}
	if _, err := Get(Undefined, "k"); err == nil || err.Error() != "Cannot read properties of undefined (reading 'k')" {
		t.Fatalf("undefined: %v", err)
	}
	if v, _ := Get(Opt(obj, "s"), "length"); v != 2.0 {
		t.Fatalf("length %v", v)
	}
	if !IsUndef(Opt(Opt(obj, "missing"), "x")) || Opt(Opt(obj, "a"), "b") != 0.0 {
		t.Fatal("Opt")
	}
	if Truthy(Opt(Opt(obj, "a"), "b")) || Truthy("") || !Truthy(Opt(obj, "a")) || Truthy(Undefined) {
		t.Fatal("Truthy")
	}
	if Or(Opt(obj, "n"), "d") != "d" || Or("x", "d") != "x" {
		t.Fatal("Or")
	}
	if !math.IsNaN(Number(Undefined)) || String(Undefined) != "undefined" || String(nil) != "null" {
		t.Fatal("Number/String")
	}
	if Round(2.5) != 3 || Round(-2.5) != -2 || Round(40.49) != 40 {
		t.Fatal("Round")
	}
	o := jsonx.NewObject()
	Set(o, "u", Undefined)
	Set(o, "n", nil)
	if string(jsonx.Marshal(o)) != `{"n":null}` {
		t.Fatalf("Set %s", jsonx.Marshal(o))
	}
}
