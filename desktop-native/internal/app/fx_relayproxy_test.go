package app

import (
	"encoding/json"
	"testing"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

func TestFxNormProxy(t *testing.T) {
	for in, want := range map[string]herdr.RemoteProxySettings{
		`{}`: {Type: "http", Port: 8080},
		`{"proxy":{"enabled":true,"type":"socks5","host":"h","port":"1080","username":"u","password":"p"}}`: {Enabled: true, Type: "socks5", Host: "h", Port: 1080, Username: "u", Password: "p"},
		`{"proxy":{"enabled":true,"type":"bogus","host":"h","port":99999}}`:                                 {Enabled: true, Type: "http", Host: "h", Port: 65535},
		`{"proxy":{"enabled":true,"type":"system","port":"x"}}`:                                             {Enabled: true, Type: "system", Port: 8080},
	} {
		fxNetSetProxy(json.RawMessage(in))
		if got := fxNetProxyGet(); got != want {
			t.Errorf("%s: %+v, want %+v", in, got, want)
		}
	}
}
