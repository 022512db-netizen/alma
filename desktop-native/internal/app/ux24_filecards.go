package app

import (
	"os"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Files sent without text (T3Code #27324): a message that is only
// attachments draws them on their own, with no bubble around them, as a
// photo or a document is sent in a messenger; a bubble that held only a
// card read as a label inside a box. Files sent with text keep the bubble.
// Every file card also says what the file is and how big, under its name.

// ux24AttachOnly reports whether m's parts are all attachments: file
// parts, and text parts that are a sent path or empty, at least one of
// them an attachment.
func ux24AttachOnly(m *api.Message) bool {
	n := 0
	for k := range m.Message.Parts {
		pt := &m.Message.Parts[k]
		switch pt.Type {
		case "file":
			n++
		case "text":
			if _, ok := mzAttachedPath(pt.Text); ok {
				n++
			} else if strings.TrimSpace(pt.Text) != "" {
				return false
			}
		}
	}
	return n > 0
}

// ux24FileMeta is the card's second line, "PDF · 1.2 MB": the extension
// and the size where it is known ("" when neither is).
func ux24FileMeta(name string, size int64) string {
	var s []string
	if e := msgExt(name); e != "" && len(e) <= 8 {
		s = append(s, strings.ToUpper(e))
	}
	if size >= 0 {
		s = append(s, w1FormatBytes(size))
	}
	return strings.Join(s, " · ")
}

// ux24DataSize is the decoded size of a base64 data: URL, -1 otherwise.
func ux24DataSize(u string) int64 {
	if !strings.HasPrefix(u, "data:") {
		return -1
	}
	i := strings.IndexByte(u, ',')
	if i < 0 || !strings.HasSuffix(u[:i], ";base64") {
		return -1
	}
	b := u[i+1:]
	n := int64(len(b)) * 3 / 4
	n -= int64(len(b) - len(strings.TrimRight(b, "=")))
	return n
}

// ux24Sizes holds os.Stat sizes of sent paths, looked up once per path
// (-1: gone or unreadable).
var ux24Sizes sync.Map

func ux24PathSize(path string) int64 {
	if v, ok := ux24Sizes.Load(path); ok {
		return v.(int64)
	}
	n := int64(-1)
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		n = fi.Size()
	}
	ux24Sizes.Store(path, n)
	return n
}

// ux24CardText is the card's name over its meta line.
func ux24CardText(c *ui.Context, p *theme.Palette, name, meta string, grow bool) {
	col := ui.Column(c).Shrink(1).MinWidth(0)
	if grow {
		col.Grow(1)
	}
	col.Children(func() {
		ui.Text(c, name).FontSize(textSm).LineHeight(lhSm).FontWeight(500).MaxLines(1).Ellipsis("…").TextAlign(ui.Start)
		if meta != "" {
			ui.Text(c, meta).FontSize(textXs).LineHeight(lhXs).TextColor(p.MutedForeground).MaxLines(1).TextAlign(ui.Start)
		}
	})
}
