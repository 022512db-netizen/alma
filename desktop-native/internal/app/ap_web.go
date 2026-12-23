package app

// The panel's web views: HtmlRenderer and ReactRenderer's sandboxed
// iframes, and the pages the file previews show (PDF, video, audio, DOCX,
// a Mermaid diagram the native layout cannot draw). A view shows only
// while a frame builds it; it keeps its page while hidden.

import (
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// apWeb is one web view and the worker that drives its page.
type apWeb struct {
	a       *App
	view    *mygo.WebView
	q       chan func(*mygo.WebView)
	done    chan struct{}
	once    sync.Once
	gone    bool
	loaded  bool
	src     string // the document or URL it shows
	srcAt   time.Time
	pending []func(*mygo.WebView)
	applied map[string]string // eval keys → the script last run
	onMsg   func(string)      // UI thread: what the page posts as "ap:" titles
	onTitle func()            // UI thread: any title (plp_panel.go)
	onLoad  func()            // UI thread: each page load
	failed  bool

	// the document built from content of this scheme
	docOf   string
	docDark bool
	doc     string
}

func (a *App) apWebGet(s *apState, key string) *apWeb {
	w := s.webs[key]
	if w == nil {
		w = &apWeb{a: a, q: make(chan func(*mygo.WebView), 64), done: make(chan struct{}), applied: map[string]string{}}
		s.webs[key] = w
		if a.win != nil {
			w.create()
		}
	}
	return w
}

func (w *apWeb) create() {
	a, win := w.a, w.a.win
	go func() {
		v, err := win.NewWebView(mygo.WebViewOptions{
			Page:        mygo.PageOptions{Untrusted: true},
			Transparent: true,
		})
		if err != nil {
			a.update(func() { w.failed = true })
			return
		}
		pg := v.Page()
		pg.OnDidFinishLoad(func() {
			a.update(func() {
				w.loaded = true
				clear(w.applied)
				if w.onLoad != nil && !w.gone {
					w.onLoad()
				}
			})
		})
		pg.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
			e.PreventDefault()
			if w.onTitle != nil {
				a.update(func() {
					if !w.gone {
						w.onTitle()
					}
				})
				return
			}
			if t, ok := strings.CutPrefix(e.Title, "ap:"); ok {
				a.update(func() {
					if w.onMsg != nil && !w.gone {
						w.onMsg(t)
					}
				})
			}
		})
		pg.OnWillNavigate(func(e *mygo.NavigateEvent) {
			e.PreventDefault()
			if strings.HasPrefix(e.URL, "http") && !apIsLoopback(e.URL) {
				go openExternal(e.URL)
			}
		})
		pg.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
			if strings.HasPrefix(req.URL, "http") && !apIsLoopback(req.URL) {
				go openExternal(req.URL)
			}
			return nil
		})
		a.update(func() {
			if w.gone {
				go v.Destroy()
				return
			}
			w.view = v
			for _, fn := range w.pending {
				w.send(fn)
			}
			w.pending = nil
		})
		for {
			select {
			case fn := <-w.q:
				if !v.IsDestroyed() {
					fn(v)
				}
			case <-w.done:
				return
			}
		}
	}()
}

// do runs fn on the worker, in order. UI thread.
func (w *apWeb) do(fn func(*mygo.WebView)) {
	if w.gone {
		return
	}
	if w.view == nil {
		w.pending = append(w.pending, fn)
		return
	}
	w.send(fn)
}

func (w *apWeb) send(fn func(*mygo.WebView)) {
	select {
	case w.q <- fn:
	default:
		q, done := w.q, w.done
		go func() {
			select {
			case q <- fn:
			case <-done:
			}
		}()
	}
}

// loadHTML shows doc, unless it shows it already.
func (w *apWeb) loadHTML(doc string, now time.Time) {
	if w.src == doc {
		return
	}
	w.src, w.srcAt, w.loaded = doc, now, false
	w.do(func(v *mygo.WebView) { v.Page().LoadHTML(doc, "") })
}

// loadURL opens u, unless it is open already.
func (w *apWeb) loadURL(u string, now time.Time) {
	if w.src == u {
		return
	}
	w.src, w.srcAt, w.loaded = u, now, false
	w.do(func(v *mygo.WebView) { _ = v.Page().LoadURL(u) })
}

// set runs js once the page has loaded, again only when it changes; key
// names what it sets (a page load runs every key again).
func (w *apWeb) set(key, js string) {
	if !w.loaded || w.applied[key] == js {
		return
	}
	w.applied[key] = js
	w.do(func(v *mygo.WebView) { _, _ = v.Page().Eval(js) })
}

// destroy drops the view and stops the worker. UI thread.
func (w *apWeb) destroy() {
	w.gone = true
	w.once.Do(func() { close(w.done) })
	if w.view != nil {
		v := w.view
		w.view = nil
		go v.Destroy()
	}
}

// build shows the view, filling the space it is given; bg is what shows
// until the page paints (and without a window, in tests).
func (w *apWeb) build(c *ui.Context, bg ui.Color) ui.Element {
	if w.view == nil {
		return ui.Box(c.Key("ap-wv-ph")).Grow(1).FillWidth().MinHeight(0).Background(bg)
	}
	return ui.WebView(c.Key("ap-wv"), w.view).Grow(1).FillWidth().MinHeight(0)
}

// apIsLoopback reports a URL of the panel's own file server.
func apIsLoopback(u string) bool {
	s := apSrvNow()
	return s != nil && strings.HasPrefix(u, s.base+"/")
}

// apThemeStyle is the srcdoc's injected theme.
func apThemeStyle(dark bool) string {
	scheme, bg, fg := "light", "#ffffff", "#1a1a1a"
	if dark {
		scheme, bg, fg = "dark", "#1a1a1a", "#e5e5e5"
	}
	return `<style>
:root { color-scheme: ` + scheme + `; }
body {
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
    margin: 0;
    padding: 16px;
    background: ` + bg + `;
    color: ` + fg + `;
}
</style>`
}

// apHTMLDoc is HtmlRenderer's srcdoc.
func apHTMLDoc(content string, dark bool) string {
	style := apThemeStyle(dark)
	low := strings.ToLower(content)
	if !strings.Contains(low, "<html") && !strings.Contains(low, "<!doctype") {
		return "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n" +
			style + "\n</head>\n<body>\n" + content + "\n</body>\n</html>"
	}
	if i := strings.Index(low, "</head>"); i >= 0 {
		return content[:i] + style + content[i:]
	}
	return content
}

// apReactDoc is ReactRenderer's srcdoc.
func apReactDoc(content string, dark bool) string {
	scheme, bg, fg := "light", "#ffffff", "#1a1a1a"
	if dark {
		scheme, bg, fg = "dark", "#1a1a1a", "#e5e5e5"
	}
	return `<!DOCTYPE html>
<html>
<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <script src="https://unpkg.com/react@18/umd/react.development.js" crossorigin></script>
    <script src="https://unpkg.com/react-dom@18/umd/react-dom.development.js" crossorigin></script>
    <script src="https://unpkg.com/@babel/standalone/babel.min.js"></script>
    <style>
        :root { color-scheme: ` + scheme + `; }
        * { box-sizing: border-box; }
        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
            margin: 0;
            padding: 16px;
            background: ` + bg + `;
            color: ` + fg + `;
        }
        .error-boundary {
            color: #ef4444;
            padding: 16px;
            border: 1px solid #ef4444;
            border-radius: 8px;
            background: rgba(239, 68, 68, 0.1);
        }
    </style>
</head>
<body>
    <div id="root"></div>
    <script type="text/babel" data-presets="react">
        try {
            ` + content + `
            const RenderComponent = typeof App !== 'undefined' ? App :
                             typeof Main !== 'undefined' ? Main :
                             typeof Default !== 'undefined' ? Default : null;
            if (RenderComponent) {
                const root = ReactDOM.createRoot(document.getElementById('root'));
                root.render(React.createElement(RenderComponent));
            } else {
                document.getElementById('root').innerHTML = '<div class="error-boundary">No component found. Export a component named App, Main, or Default.</div>';
            }
        } catch (error) {
            document.getElementById('root').innerHTML = '<div class="error-boundary">Error: ' + error.message + '</div>';
        }
    </script>
</body>
</html>`
}

// apWebRenderer is HtmlRenderer / ReactRenderer: the document in a
// sandboxed web view, loaded again when it or the scheme changes (at most
// every 300ms while it streams).
func (a *App) apWebRenderer(c *ui.Context, p *theme.Palette, s *apState, art *apArtifact) {
	w := a.apWebGet(s, art.id+"|doc")
	if w.doc == "" || w.docOf != art.content || w.docDark != p.Dark {
		if art.typ == "react" {
			w.doc = apReactDoc(art.content, p.Dark)
		} else {
			w.doc = apHTMLDoc(art.content, p.Dark)
		}
		w.docOf, w.docDark = art.content, p.Dark
	}
	doc := w.doc
	now := c.Now()
	if doc != w.src {
		if art.streaming && w.src != "" && now.Sub(w.srcAt) < apCodeThrottle {
			c.After(apCodeThrottle - now.Sub(w.srcAt))
		} else {
			w.loadHTML(doc, now)
		}
	}
	bg := ui.Hex("#ffffff")
	if p.Dark {
		bg = ui.Hex("#1a1a1a")
	}
	if w.failed {
		apErrorState(c, p, "Failed to render")
		return
	}
	w.build(c, bg)
}
