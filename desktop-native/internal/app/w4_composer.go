package app

// w4_composer.go: composer gaps.
//   - remote_host_status (WorkspaceSelectorAction): live host connect /
//     disconnect transitions update the host badge, the amber strip and
//     the locked chip.

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// w4RemoteHostStatus applies a remote_host_status broadcast.
func (a *App) w4RemoteHostStatus(ev api.Event) {
	var d struct {
		HostID string `json:"hostId"`
		Status *struct {
			State string `json:"state"`
			Error string `json:"error"`
		} `json:"status"`
	}
	if json.Unmarshal(ev.Data, &d) != nil || d.HostID == "" || d.Status == nil {
		return
	}
	w := a.cmpWs()
	w.hostState[d.HostID], w.hostErr[d.HostID] = d.Status.State, d.Status.Error
}

// w4PasteImage is handlePaste's first `image/*` item: jpeg, gif, webp…
// attach as pasted, not only PNG. PNG keeps the existing path's naming.
func (a *App) w4PasteImage(svc ui.Services, key string) bool {
	for _, f := range svc.ClipboardFormats() {
		mt := string(f)
		if !strings.HasPrefix(mt, "image/") {
			continue
		}
		if f == transfer.PNG {
			return false // the first image is a PNG: the existing PNG path
		}
		data, err := svc.ReadClipboardData(f).Read(f)
		if err != nil || len(data) == 0 {
			continue
		}
		ext := strings.TrimPrefix(mt, "image/")
		if i := strings.IndexAny(ext, "+;"); i >= 0 {
			ext = ext[:i]
		}
		a.cmpAddImage(key, "image."+ext, data, mt, int64(len(data)))
		return true
	}
	return false
}
