package app

// w4_composer.go: composer gaps.
//   - remote_host_status (WorkspaceSelectorAction): live host connect /
//     disconnect transitions update the host badge, the amber strip and
//     the locked chip.

import (
	"bytes"
	"encoding/json"
	"image"
	"strings"

	"github.com/egoist/mygo/transfer"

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

// w4ImageName is the name a pasted image of type mt attaches as.
func w4ImageName(mt string) string {
	ext := strings.TrimPrefix(mt, "image/")
	if i := strings.IndexAny(ext, "+;"); i >= 0 {
		ext = ext[:i]
	}
	return "image." + ext
}

// w4ClipImage picks the clipboard's first readable non-PNG image; it
// reports false when a PNG comes first (or nothing else is readable), so
// the PNG path takes the paste. A type the compressor cannot decode is
// passed over, as the browser's <img> would refuse it: GTK apps on Linux
// offer image/xpm, image/x-icon… ahead of image/png, and taking the XPM
// failed every such paste with "Failed to attach image.xpm".
func w4ClipImage(formats []transfer.Format, read func(transfer.Format) ([]byte, error)) (string, []byte, bool) {
	for _, f := range formats {
		mt := string(f)
		if !strings.HasPrefix(mt, "image/") {
			continue
		}
		if f == transfer.PNG {
			return "", nil, false
		}
		data, err := read(f)
		if err != nil || len(data) == 0 {
			continue
		}
		if _, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil {
			continue
		}
		return mt, data, true
	}
	return "", nil, false
}
