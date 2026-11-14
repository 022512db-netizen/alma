package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// A number field takes a whole integer only: "22.5" pasted into Port is
// no port, where parseInt made it 22, and the field goes back to the
// saved one; "2222" is taken.
func TestUx21NumberFieldStrict(t *testing.T) {
	s := &settingsWindow{}
	s.begin(map[string]any{"network": map[string]any{"proxy": map[string]any{"port": float64(8080)}}})
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(20).Gap(10).Children(func() {
			s.netSNumber(c, p, "network.proxy.port", "Port", "", 1, 65535, 1)
			ui.TextInputBase(c.Key("other"), new(string)).Label("Other").Width(100)
		})
	}, 400, 200)
	tt.Frame()
	for _, tc := range []struct {
		paste string
		want  float64
	}{{"22.5", 8080}, {"1e3", 8080}, {"80abc", 8080}, {"2222", 2222}} {
		if err := tt.Click("Port"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(tc.paste)
		tt.Frame()
		if err := tt.Click("Other"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if got := s.num("network.proxy.port"); got != tc.want {
			t.Errorf("%q: port %v, want %v", tc.paste, got, tc.want)
		}
		if tc.want == 8080 {
			s.set("network.proxy.port", float64(8080))
		}
	}
}
