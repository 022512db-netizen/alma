package app

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

// herdr odds and ends:
//   - the agent composer's paste takes any image on the clipboard, not
//     only PNG (JPEG, GIF, WebP, HEIC… as the OS advertises them; macOS
//     TIFF already arrives as PNG);
//   - the popped-out simulator window is transparent on macOS only and
//     #171717 elsewhere (simulator-window.ts backgroundColor).

var (
	c3HdtSimTransparent = runtime.GOOS == "darwin"
	c3HdtSimBackground  = c3HdtSimBg(runtime.GOOS)
)

func c3HdtSimBg(goos string) string {
	if goos == "darwin" {
		return ""
	}
	return "#171717"
}

// c3ClipFormats and c3ClipRead are the clipboard; tests replace them.
var (
	c3ClipFormats = func() []transfer.Format { return mygo.Clipboard.Formats() }
	c3ClipRead    = func(f transfer.Format) ([]byte, error) { return mygo.Clipboard.ReadFormat(f) }
)

// c3HdcClipImage is the clipboard's image as a pasted (unnamed) file:
// PNG first, then the first other image/* format.
func c3HdcClipImage() (hdcFile, bool) {
	if data, err := c3ClipRead(transfer.PNG); err == nil && len(data) > 0 {
		return hdcFile{name: "image.png", data: data, mime: "image/png", size: int64(len(data))}, true
	}
	for _, f := range c3ClipFormats() {
		mime := string(f)
		if f == transfer.PNG || !strings.HasPrefix(mime, "image/") {
			continue
		}
		if data, err := c3ClipRead(f); err == nil && len(data) > 0 {
			return hdcFile{data: data, mime: mime, size: int64(len(data))}, true
		}
	}
	return hdcFile{}, false
}
