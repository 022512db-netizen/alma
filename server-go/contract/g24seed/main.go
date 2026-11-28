// Command g24seed seeds the activity recorder's Swift compile cache for the
// G24 contract run (scripts/contract.sh, CT_G24_RECORDER=1):
//
//	g24seed <cache dir> <control dir>
//
// Each helper's source is Node's own (recorder.SwiftSources, which
// TestSwiftSourcesMatchNode pins), so both servers find a cached binary
// whose source is current and run no swiftc. The binaries are stand-ins
// that read the control dir instead of the screen and the input devices:
//
//   - alma-ocr prints <control>/ocr.txt (the frame's text, as the test set it);
//   - alma-input-monitor prints the lines appended to <control>/input (JSON
//     events, as the helper writes them) from its start on, and exits when
//     the process that started it is gone;
//   - alma-browser-tab answers nothing (the run polls no browser).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/alma/server-go/internal/activity/recorder"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: g24seed <cache dir> <control dir>")
		os.Exit(2)
	}
	cache, ctl := os.Args[1], os.Args[2]
	q := func(p string) string { return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'" }
	bins := map[string]string{
		"alma-ocr": "#!/bin/sh\ncat " + q(filepath.Join(ctl, "ocr.txt")) + " 2>/dev/null\n",
		// Lines are counted, not tailed: each recorder's monitor reads the
		// file from the line count it had at its start.
		"alma-input-monitor": `#!/bin/sh
f=` + q(filepath.Join(ctl, "input")) + `
n=$(cat "$f" 2>/dev/null | wc -l | tr -d ' ')
parent=$PPID
while kill -0 "$parent" 2>/dev/null; do
	if [ -f "$f" ]; then
		t=$(wc -l <"$f" | tr -d ' ')
		if [ "$t" -gt "$n" ]; then
			sed -n "$((n + 1)),${t}p" "$f"
			n=$t
		fi
	fi
	sleep 0.05
done
`,
		"alma-browser-tab": "#!/bin/sh\nwhile read -r _; do :; done\n",
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		fail(err)
	}
	if err := os.MkdirAll(ctl, 0o755); err != nil {
		fail(err)
	}
	for name, src := range recorder.SwiftSources() {
		if err := os.WriteFile(filepath.Join(cache, name+".swift"), []byte(src), 0o644); err != nil {
			fail(err)
		}
		if err := os.WriteFile(filepath.Join(cache, name), []byte(bins[name]), 0o755); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "g24seed:", err)
	os.Exit(1)
}
