// Command activity-helpers builds the Activity Recorder's Swift helpers
// (alma-ocr, alma-input-monitor, alma-browser-tab) ahead of time, for the
// packager: each binary beside the exact source it was built from, so a
// recorder (Node's or Go's) uses it only while its own source is the same.
// A Mac without the Command Line Tools has no /usr/bin/swiftc, and there
// the recorder took screenshots but never read them (Discord: zevin_zh).
//
//	go run ./cmd/activity-helpers -out DIR [-arch arm64] [-macos 12.0]
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"

	"github.com/yetone/alma/server-go/internal/activity/recorder"
)

func main() {
	out := flag.String("out", "", "folder to write NAME.swift and NAME into")
	arch := flag.String("arch", runtime.GOARCH, "Go arch to build for (arm64, amd64)")
	minOS := flag.String("macos", "12.0", "minimum macOS version")
	flag.Parse()
	if *out == "" {
		fail(2, "-out is required")
	}
	target := map[string]string{"arm64": "arm64", "amd64": "x86_64"}[*arch]
	if target == "" {
		fail(2, "unknown arch %q", *arch)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail(1, "%v", err)
	}
	srcs := recorder.SwiftSources()
	names := make([]string, 0, len(srcs))
	for n := range srcs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		src := filepath.Join(*out, name+".swift")
		bin := filepath.Join(*out, name)
		if err := os.WriteFile(src, []byte(srcs[name]), 0o644); err != nil {
			fail(1, "%v", err)
		}
		cmd := exec.Command("xcrun", "swiftc", "-O", "-target", target+"-apple-macos"+*minOS,
			"-o", bin, src, "-framework", "Cocoa", "-framework", "Vision")
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			// A source without its binary is never used; leave none.
			os.Remove(src)
			fail(1, "%s: %v", name, err)
		}
		fmt.Println(bin)
	}
}

func fail(code int, format string, args ...any) {
	fmt.Fprintf(os.Stderr, "activity-helpers: "+format+"\n", args...)
	os.Exit(code)
}
