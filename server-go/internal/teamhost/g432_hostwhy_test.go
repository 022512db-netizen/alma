package teamhost

import (
	"testing"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// G432: the host settings read says which step it left to Node.
func TestG432HostSettingsWhy(t *testing.T) {
	for in, want := range map[string]string{
		`{"team":{"host":{"name":"n","email":"a@example.invalid"}}}`:                 "",
		`{"team":{"host":{"port":"80","name":"n"}}}`:                                 "port",
		`{"team":{"host":{"name":"n�"}}}`:                                            "name",
		`{"team":{"host":{"name":"n","email":"é@example.invalid"}}}`:                 "email not ASCII",
		`{"mobileRelay":5,"team":{"host":{"name":"n"}}}`:                             "relay account",
		`{"mobileRelay":{"registrationKey":"a.b*c.d"},"team":{"host":{"name":"n"}}}`: "relay account",
	} {
		v, err := jsonx.Parse([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		st, _ := jsonx.AsObject(v)
		o, why := HostSettingsWhy(st)
		if why != want || (why == "") != (o != nil) {
			t.Errorf("%s: why %q, want %q", in, why, want)
		}
		if _, ok := HostSettings(st); ok != (want == "") {
			t.Errorf("%s: HostSettings ok %v", in, ok)
		}
	}
}
