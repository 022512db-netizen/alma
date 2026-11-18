package app

import "testing"

func TestUpdatesDownloadUnlessTurnedOff(t *testing.T) {
	for _, c := range []struct {
		v    any
		want bool
	}{{nil, true}, {true, true}, {false, false}} {
		if got := uxAutoDownload(c.v); got != c.want {
			t.Errorf("uxAutoDownload(%v) = %v, want %v", c.v, got, c.want)
		}
	}
	if settingsDefaults["general.autoDownloadUpdates"] != true {
		t.Error("Settings → About shows the switch off when unset")
	}
	for _, c := range []struct {
		row  string
		want bool
	}{
		{`{"general":{}}`, true},
		{`{"general":{"autoDownloadUpdates":false}}`, false},
		{`{"general":{"autoDownloadUpdates":true}}`, true},
	} {
		old := gd1ReadDirect
		gd1ReadDirect = func() string { return c.row }
		got := gd1AutoDownload()
		gd1ReadDirect = old
		if got != c.want {
			t.Errorf("gd1AutoDownload(%s) = %v, want %v", c.row, got, c.want)
		}
	}
}
