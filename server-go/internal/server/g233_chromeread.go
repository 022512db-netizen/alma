package server

// G233: the Chrome Relay's read (POST /api/chrome-relay/read and the turn's
// read) no longer needs Node. Its two JavaScript pieces were Node's
// (B71): htmlToMarkdown (Turndown with gfm) and the @mozilla/readability
// source it injects into the tab. A read while Node was idle woke Node for
// them; a running Node was asked once per read. The markdown is now
// htmlmd.ToMarkdown, the Go copy htmlToMarkdown.go.test.ts pins to Node's,
// and the source is read from the node_modules Node's require.resolve
// finds (beside the server bundle, then each folder above it). A non-string
// html (Turndown's TypeError) and a source Go cannot find stay Node's.
// Kill switch ALMA_NODE_CHROME_READ=1.

import (
	"context"
	"os"
	"path/filepath"

	"github.com/yetone/alma/server-go/internal/chromerelay"
	"github.com/yetone/alma/server-go/internal/htmlmd"
)

// readabilityRel is require.resolve('@mozilla/readability/Readability.js')
// below a node_modules folder.
var readabilityRel = filepath.Join("node_modules", "@mozilla", "readability", "Readability.js")

// readabilityFrom reads Readability.js the way Node's require.resolve
// from script finds it: node_modules beside the script, then in each
// folder above. ok=false: none there (Node's resolution has more places).
func readabilityFrom(script string) (string, bool) {
	if script == "" {
		return "", false
	}
	abs, err := filepath.Abs(script)
	if err != nil {
		return "", false
	}
	for dir := filepath.Dir(abs); ; {
		if filepath.Base(dir) != "node_modules" {
			if b, err := os.ReadFile(filepath.Join(dir, readabilityRel)); err == nil {
				return string(b), true
			}
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

// chromeReadMarkdown is the read's Markdown: Go's, with node for what Go
// leaves (kill switch, a non-string html, no source found).
func chromeReadMarkdown(script func() string, node chromerelay.Markdown) *chromerelay.Markdown {
	inGo := func() bool { return os.Getenv("ALMA_NODE_CHROME_READ") != "1" }
	return &chromerelay.Markdown{
		Convert: func(ctx context.Context, html any) (string, error) {
			if s, ok := html.(string); ok && inGo() {
				return htmlmd.ToMarkdown(s)
			}
			return node.Convert(ctx, html)
		},
		Readability: func(ctx context.Context) (string, error) {
			if inGo() {
				if src, ok := readabilityFrom(script()); ok {
					return src, nil
				}
			}
			return node.Readability(ctx)
		},
	}
}
