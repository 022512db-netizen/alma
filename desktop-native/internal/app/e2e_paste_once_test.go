//go:build e2e

package app

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// An image pasted into a new chat attaches once, though the paste reaches
// the composer as the Edit menu's command and as Cmd+V (Lifesign); a
// second press later attaches it again.
func TestE2EPasteOnceNewChat(t *testing.T) {
	seed := `{"threads": [` + msgSeedThreads(strings.ReplaceAll(msgEditSeed, "{S}", "light")) + `]}`
	a, p, tt, _ := msgE2EStart(t, seed)
	defer a.Close()
	a.newChat()
	tt.Advance(time.Second)
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, b.Bytes()))))
	settled := func(n int) func() bool {
		return func() bool {
			l := a.cmp.atts[""]
			return len(l) >= n && !l[len(l)-1].uploading
		}
	}
	tt.Command("paste")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Command("paste")
	p.until(t, "attached", 10*time.Second, tt, settled(1))
	tt.Advance(time.Second)
	if n := len(a.cmp.atts[""]); n != 1 {
		t.Fatalf("one paste attached %d images", n)
	}
	time.Sleep(cmpPasteWindow + 100*time.Millisecond)
	tt.Command("paste")
	p.until(t, "attached again", 10*time.Second, tt, settled(2))
	if n := len(a.cmp.atts[""]); n != 2 {
		t.Fatalf("a second paste left %d images", n)
	}
}
