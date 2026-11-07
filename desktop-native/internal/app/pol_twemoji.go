package app

// Twemoji, as TwemojiIcon.tsx: twemoji.parse turns an emoji into the
// Twemoji 14.0.2 SVG of its code points (img.twemoji, 1em square). It shows
// where Electron uses TwemojiIcon: the proxy test's country flag in
// Settings > Network and the prompt apps' icons (the More menu, the
// manager, the runner window, the editor's icon button). Message text
// keeps the system emoji, as Electron's does.
//
// The SVGs are bundled (pol_twemoji/svg.tar.gz, all 3689 of
// twemoji 14.0.2's assets/svg, read once on first use) instead of the
// CDN Electron loads them from. Twemoji's code is MIT
// (pol_twemoji/LICENSE); its graphics are CC-BY 4.0
// (pol_twemoji/LICENSE-GRAPHICS), Copyright 2020 Twitter, Inc and other
// contributors, which the About page's notices must credit.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed pol_twemoji/svg.tar.gz
var polTwArchive []byte

var (
	polTwOnce  sync.Once
	polTwFiles map[string][]byte // "1f1fa-1f1f8" → SVG source
	polTwMu    sync.Mutex
	polTwSVGs  = map[string]*ui.SVG{} // parsed, nil when missing
)

func polTwLoad() {
	polTwFiles = map[string][]byte{}
	zr, err := gzip.NewReader(bytes.NewReader(polTwArchive))
	if err != nil {
		return
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			return
		}
		name := h.Name
		if i := strings.LastIndexByte(name, '/'); i >= 0 {
			name = name[i+1:]
		}
		if h.Typeflag != tar.TypeReg || !strings.HasSuffix(name, ".svg") || strings.HasPrefix(name, "._") {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			return
		}
		polTwFiles[strings.TrimSuffix(name, ".svg")] = b
	}
}

// polTwCode is twemoji's grabTheRightIcon: the code points in lower hex
// joined by '-', without U+FE0F unless a ZWJ sequence needs it.
func polTwCode(emoji string) string {
	keepFE0F := strings.ContainsRune(emoji, 0x200d)
	var b strings.Builder
	for _, r := range emoji {
		if r == 0xfe0f && !keepFE0F {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('-')
		}
		b.WriteString(strconv.FormatInt(int64(r), 16))
	}
	return b.String()
}

// polTwSVG returns the Twemoji SVG of emoji, or nil when Twemoji has none.
func polTwSVG(emoji string) *ui.SVG {
	if emoji == "" {
		return nil
	}
	code := polTwCode(emoji)
	polTwMu.Lock()
	defer polTwMu.Unlock()
	if s, ok := polTwSVGs[code]; ok {
		return s
	}
	polTwOnce.Do(polTwLoad)
	var s *ui.SVG
	src := polTwFiles[code]
	if src == nil && strings.Contains(code, "-fe0f") {
		src = polTwFiles[strings.ReplaceAll(code, "-fe0f", "")]
	}
	if src != nil {
		s, _ = ui.ParseSVG(src)
	}
	polTwSVGs[code] = s
	return s
}

// polTwemoji shows emoji as a size×size Twemoji (img.twemoji: 1em
// square), or as text in the system's emoji font when Twemoji lacks it.
func polTwemoji(c *ui.Context, emoji string, size float32) ui.Element {
	if s := polTwSVG(emoji); s != nil {
		return ui.Image(c, s).Size(size, size).Shrink(0)
	}
	return ui.Text(c, emoji).FontSize(size).LineHeight(1).MaxLines(1)
}
