package app

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// AvatarImage for the provider account rows (a plugin account's
// avatarUrl, a GitHub Copilot account's avatar): the picture loads once
// per URL; until it has loaded, or when it fails, the fallback shows, as
// Radix Avatar shows AvatarFallback.

type a2AvatarEntry struct {
	img  ui.ImageSource
	done bool
	used uint64
}

const a2AvatarsMax = 128

var (
	a2AvatarMu    sync.Mutex
	a2Avatars     = map[string]*a2AvatarEntry{}
	a2AvatarSeq   uint64
	a2AvatarFetch = a2AvatarGet // the e2e test swaps it
	a2AvatarHTTP  = &http.Client{Timeout: 15 * time.Second}
)

// a2AvatarImage returns url's picture once it has loaded, starting the
// load the first time it is asked for, and whether the load is over.
func a2AvatarImage(url string) (ui.ImageSource, bool) {
	if url == "" {
		return nil, true
	}
	a2AvatarMu.Lock()
	a2AvatarSeq++
	e := a2Avatars[url]
	if e == nil {
		for len(a2Avatars) >= a2AvatarsMax {
			var oldestKey string
			var oldestUsed uint64
			first := true
			for k, v := range a2Avatars {
				if v != nil && !v.done {
					continue
				}
				if first || v.used < oldestUsed {
					oldestKey, oldestUsed, first = k, v.used, false
				}
			}
			if first {
				break
			}
			delete(a2Avatars, oldestKey)
		}
		e = &a2AvatarEntry{used: a2AvatarSeq}
		a2Avatars[url] = e
		go func() {
			_, img, _, _ := picFetchAndDecode(
				context.Background(),
				strings.HasPrefix(url, "data:"),
				func() ([]byte, error) { return a2AvatarFetch(url) },
				func(b []byte) (ui.ImageSource, error) {
					s, derr := ui.DecodeImage(b)
					if derr == nil {
						releaseBitmapPixels(s)
					}
					return s, derr
				},
			)
			a2AvatarMu.Lock()
			e.img, e.done = img, true
			a2AvatarMu.Unlock()
		}()
	} else {
		e.used = a2AvatarSeq
	}
	img, done := e.img, e.done
	a2AvatarMu.Unlock()
	return img, done
}

// a2AvatarGet reads an http(s) or data: URL.
func a2AvatarGet(url string) ([]byte, error) {
	if rest, ok := strings.CutPrefix(url, "data:"); ok {
		meta, data, _ := strings.Cut(rest, ",")
		if strings.HasSuffix(meta, ";base64") {
			return base64.StdEncoding.DecodeString(data)
		}
		return []byte(data), nil
	}
	r, err := a2AvatarHTTP.Get(url)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode/100 != 2 {
		return nil, io.ErrUnexpectedEOF
	}
	return io.ReadAll(io.LimitReader(r.Body, 8<<20))
}

// a2Avatar draws url's picture as a size x size circle (object-cover) and
// reports whether it did; the caller draws its fallback otherwise. While
// it loads, the view looks again every 100ms.
func a2Avatar(c *ui.Context, url string, size float32) bool {
	img, done := a2AvatarImage(url)
	if !done {
		c.After(100 * time.Millisecond)
	}
	if img == nil {
		return false
	}
	ui.Box(c).Size(size, size).Radius(size / 2).Clip().Shrink(0).Children(func() {
		ui.Image(c, img).Size(size, size).Fit(ui.Cover)
	})
	return true
}
