package teamhost

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func TestG22HostSettings(t *testing.T) {
	parse := func(s string) *jsonx.Object {
		v, err := jsonx.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		o, _ := jsonx.AsObject(v)
		return o
	}
	o, ok := HostSettings(parse(`{"team":{"host":{"enabled":true,"port":24000,"name":"  Ann ","teamName":" T ","email":" a@b.c ","relay":false,"relayCode":"abcdefghijklmnop"}}}`))
	if !ok {
		t.Fatal("not ok")
	}
	want := map[string]any{"enabled": true, "port": 24000.0, "name": "Ann", "teamName": "T", "email": "a@b.c", "relay": false, "relayCode": "abcdefghijklmnop"}
	for k, v := range want {
		if o.Val(k) != v {
			t.Errorf("%s = %#v, want %#v", k, o.Val(k), v)
		}
	}
	if a, _ := o.Val("avatar").(string); len(a) == 0 {
		t.Errorf("avatar %#v", o.Val("avatar"))
	}
	o, ok = HostSettings(parse(`{"team":{"host":{"name":"x","port":0,"relayCode":"short"}}}`))
	if !ok || o.Val("port") != float64(DefaultPort) || o.Val("relayCode") != "" || o.Val("relay") != true || o.Val("enabled") != false {
		t.Fatalf("defaults: %v %v", ok, o)
	}
	if _, ok := HostSettings(parse(`{"team":{"host":{"name":"x","port":"24000"}}}`)); ok {
		t.Fatal("a string port should defer")
	}
}
