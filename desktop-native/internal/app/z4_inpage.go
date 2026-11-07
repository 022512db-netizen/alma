package app

import (
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// z4InPageRepeat is how soon WebView2's second report of an in-page
// navigation follows its first.
const z4InPageRepeat = 500 * time.Millisecond

// z4OnInPageNav is pg.OnDidNavigateInPage as Electron's did-navigate-in-page:
// once per navigation. WebView2 tells each one twice (mygo's SourceChanged,
// then HistoryChanged once CanGoBack follows); the repeat (the same URL,
// right after) goes to settle instead, to read the back/forward state the
// history now holds. mygo keeps both reports for its other users.
func z4OnInPageNav(pg *mygo.Page, fn func(url string), settle func()) (off func()) {
	return pg.OnDidNavigateInPage(z4InPageOnce(runtime.GOOS == "windows", time.Now, fn, settle))
}

// z4InPageOnce pairs each report with the repeat that follows it when
// paired is set.
func z4InPageOnce(paired bool, now func() time.Time, fn func(string), settle func()) func(string) {
	var mu sync.Mutex
	var last string
	var at time.Time
	open := false
	return func(u string) {
		if paired {
			mu.Lock()
			t := now()
			repeat := open && u == last && t.Sub(at) < z4InPageRepeat
			open = !repeat
			last, at = u, t
			mu.Unlock()
			if repeat {
				if settle != nil {
					settle()
				}
				return
			}
		}
		fn(u)
	}
}
