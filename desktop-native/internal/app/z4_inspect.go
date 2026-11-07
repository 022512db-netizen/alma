package app

// Element inspect's matched rules from cross-origin stylesheets. Origin
// reads the rules through CDP's CSS domain (iabManager.ts
// resolveCssProvenance), which sees every sheet whatever its origin: a
// page's CDN stylesheet gives its rules with their file and line. The
// page's CSSOM hides such a sheet's rules (cssRules throws), so the app
// fetches the sheet's text itself, as the browser did, and the page
// parses it into a constructed CSSStyleSheet whose rules the provenance
// walk (x3ProvenanceJS) matches in place of the hidden ones: same cascade
// order, the sheet's URL as source, and the rule's line in its text.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// z4BlockedSheetsJS lists the hrefs of the sheets (and sheets they
// @import) whose rules the page can't read, in document order.
const z4BlockedSheetsJS = `(() => {
  const out = [], seen = new Set();
  const visit = (s) => {
    if (!s) return;
    let rules;
    try { rules = s.cssRules; } catch { if (s.href && !seen.has(s.href)) { seen.add(s.href); out.push(s.href); } return; }
    for (const r of Array.from(rules || [])) if (r instanceof CSSImportRule) visit(r.styleSheet);
  };
  for (const s of Array.from(document.styleSheets)) visit(s);
  return JSON.stringify(out.slice(0, 32));
})()`

// z4ProvenanceJS is x3ProvenanceJS reading a blocked sheet's rules from
// its fetched text (__Z4_TEXTS__, href → text).
var z4ProvenanceJS = sync.OnceValue(func() string {
	js := x3ProvenanceJS
	for _, r := range [][2]string{
		{"(async (index) => {\n", "(async (index) => {\n  const __z4T = __Z4_TEXTS__;\n  const __z4I = __Z4_IMPORTS__;\n  const __z4Rules = (s) => { const t = s.href ? __z4T[s.href] : null; if (t == null) return null; try { const c = new CSSStyleSheet(); c.replaceSync(t); return c.cssRules; } catch { return null; } };\n"},
		// A constructed sheet drops @import: the sheets a blocked one
		// imports are walked first, from their own fetched texts.
		{"let rules; try { rules = s.cssRules; } catch { return; }", "let rules; try { rules = s.cssRules; } catch { rules = __z4Rules(s); if (!rules) return; for (const im of (__z4I[s.href] || [])) sheet({ href: im.href, disabled: false, ownerNode: null, media: { length: im.media ? 1 : 0, mediaText: im.media }, get cssRules() { throw new Error('blocked'); } }); }"},
		{"const textOf = async (url) => { if (!url) return null;", "const textOf = async (url) => { if (!url) return null; if (__z4T[url] != null) return __z4T[url];"},
	} {
		if !strings.Contains(js, r[0]) {
			panic("z4_inspect: x3ProvenanceJS changed: " + r[0])
		}
		js = strings.Replace(js, r[0], r[1], 1)
	}
	return js
})

// z4Evaler is the page's Eval.
type z4Evaler interface {
	Eval(js string) (any, error)
}

// z4Provenance is the provenance Eval of picked element i (x3InspectSubmit)
// with the page's cross-origin sheets fetched for it.
func z4Provenance(pg z4Evaler, i int, pageURL string) (any, error) {
	texts, imports := map[string]string{}, map[string][]z4Import{}
	if r, err := pg.Eval(z4BlockedSheetsJS); err == nil {
		var hrefs []string
		if s, ok := r.(string); ok && json.Unmarshal([]byte(s), &hrefs) == nil && len(hrefs) > 0 {
			texts, imports = z4FetchSheetTree(hrefs, pageURL)
		}
	}
	raw, _ := json.Marshal(texts)
	rawI, _ := json.Marshal(imports)
	js := strings.ReplaceAll(z4ProvenanceJS(), "__Z4_TEXTS__", string(raw))
	js = strings.ReplaceAll(js, "__Z4_IMPORTS__", string(rawI))
	return pg.Eval(strings.ReplaceAll(js, "__X3_INDEX__", strconv.Itoa(i)))
}

// z4SheetClient fetches sheets through Settings → Network's proxy, as the
// page did.
var z4SheetClient = &http.Client{
	Timeout:   5 * time.Second,
	Transport: &http.Transport{Proxy: herdr.RemoteProxyFunc(fxNetProxyGet), MaxIdleConnsPerHost: 4},
}

// z4FetchSheets fetches the texts of hrefs (http and https), at most 2 MB
// each, with the page as referrer; one that fails is left out.
func z4FetchSheets(hrefs []string, pageURL string) map[string]string {
	out := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, h := range hrefs {
		u, err := url.Parse(h)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, h, nil)
			if err != nil {
				return
			}
			req.Header.Set("Accept", "text/css,*/*;q=0.1")
			if pageURL != "" {
				req.Header.Set("Referer", pageURL)
			}
			resp, err := z4SheetClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode/100 != 2 {
				return
			}
			b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			if err != nil {
				return
			}
			mu.Lock()
			out[h] = strings.TrimPrefix(string(b), "\uFEFF")
			mu.Unlock()
		}(h)
	}
	wg.Wait()
	return out
}
