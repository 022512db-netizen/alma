package herdr

import (
	"encoding/binary"
	"reflect"
	"testing"
	"unicode/utf16"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

func encodeUTF16LE(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	buf := make([]byte, len(u16)*2)
	for i, u := range u16 {
		binary.LittleEndian.PutUint16(buf[i*2:], u)
	}
	return buf
}

func TestFiletimeToUnixMilli(t *testing.T) {
	// Zero / unset / pre-epoch timestamps return 0.
	if got := filetimeToUnixMilli(0, 0); got != 0 {
		t.Fatalf("zero FILETIME = %v, want 0", got)
	}
	epoch := uint64(windowsEpochDiffTicks)
	if got := filetimeToUnixMilli(uint32(epoch), uint32(epoch>>32)); got != 0 {
		t.Fatalf("exact epoch FILETIME = %v, want 0", got)
	}
	pre := uint64(windowsEpochDiffTicks - 10_000)
	if got := filetimeToUnixMilli(uint32(pre), uint32(pre>>32)); got != 0 {
		t.Fatalf("pre-epoch FILETIME = %v, want 0", got)
	}

	// 2026-12-15T00:00:00.789Z (1797292800789 ms) + sub-ms 9999 ticks (0.9999 ms truncated).
	const wantMs = uint64(1797292800789)
	ticks := windowsEpochDiffTicks + wantMs*10_000 + 9_999
	got := filetimeToUnixMilli(uint32(ticks), uint32(ticks>>32))
	if got != float64(wantMs) {
		t.Fatalf("2026 FILETIME = %.0f, want %d", got, wantMs)
	}
}

func TestProcessAgeMs(t *testing.T) {
	if got := processAgeMs(1000, 3500); got != 2500 {
		t.Fatalf("age = %d, want 2500", got)
	}
	if got := processAgeMs(5000, 4000); got != 0 {
		t.Fatalf("clock-skew age = %d, want 0", got)
	}
	if got := processAgeMs(0, 4000); got != 0 {
		t.Fatalf("unset start age = %d, want 0", got)
	}
}

func TestDecodeUTF16LE(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"empty", nil, ""},
		{"single odd byte", []byte{0x41}, ""},
		{"ascii path", encodeUTF16LE(`"C:\Program Files\nodejs\node.exe" --version`), `"C:\Program Files\nodejs\node.exe" --version`},
		{"cjk and emoji", encodeUTF16LE(`"C:\用户\项目 😀\claude.exe" --resume abc`), `"C:\用户\项目 😀\claude.exe" --resume abc`},
		{"stops at embedded NUL", append(encodeUTF16LE("pwsh.exe"), 0, 0, 'x', 0), "pwsh.exe"},
		{"ignores trailing odd byte", append(encodeUTF16LE("cmd.exe"), 0xFF), "cmd.exe"},
	}
	for _, tc := range cases {
		if got := decodeUTF16LE(tc.raw); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestQuoteWindowsExe(t *testing.T) {
	if got := quoteWindowsExe("claude.exe"); got != "claude.exe" {
		t.Fatalf("plain exe = %q", got)
	}
	path := `C:\Program Files\PowerShell\7\pwsh.exe`
	quoted := quoteWindowsExe(path)
	if quoted != `"`+path+`"` {
		t.Fatalf("spaced exe = %q", quoted)
	}
	if argv := WindowsArgv(quoted); !reflect.DeepEqual(argv, []string{path}) {
		t.Fatalf("round-trip WindowsArgv = %#v, want [%q]", argv, path)
	}
	if got := quoteWindowsExe("   "); got != "" {
		t.Fatalf("blank = %q", got)
	}
}

func TestBuildWindowsProcessesFilteringAndFallback(t *testing.T) {
	entries := []winProcSnapshotEntry{
		{PID: 0, PPID: 0, Exe: "[System Process]"},
		{PID: 4, PPID: 0, Exe: "System"},
		{PID: 99, PPID: 99, Exe: "selfloop.exe"},
		{PID: 100, PPID: 4, Exe: "chrome.exe"},
		{PID: 500, PPID: 4, Exe: "pwsh.exe"},
		{PID: 501, PPID: 500, Exe: "cmd.exe"},
		{PID: 502, PPID: 501, Exe: "node.exe"},
		{PID: 503, PPID: 500, Exe: "claude.exe"}, // simulates elevated/access-denied cmdline -> exe fallback
		{PID: 504, PPID: 500, Exe: "pwsh.exe"},   // simulates cmdline denied -> QueryFullProcessImageName fallback
	}

	details := map[int]struct {
		start   float64
		cmdLine string
		imgPath string
	}{
		100: {1000, `"C:\Program Files\Google\Chrome\chrome.exe"`, ""},
		500: {2000, `"C:\Program Files\PowerShell\7\pwsh.exe" -NoExit`, ""},
		501: {2100, `cmd.exe /c codex`, ""},
		502: {2200, `"C:\Program Files\nodejs\node.exe" "C:\npm\node_modules\@openai\codex\bin\codex.js" resume 0199aaaa-bbbb-7ccc-8ddd-eeeeffff0000`, ""},
		503: {2300, "", ""},                                       // access denied for cmdLine & imgPath -> falls back to Exe
		504: {2400, "", `C:\Program Files\PowerShell\7\pwsh.exe`}, // imgPath fallback with spaces
	}

	// Root-scoped scan: only 500 and its descendants are opened/queried;
	// unrelated PIDs (4, 99, 100) are never opened yet retain PPID.
	queried := map[int]int{}
	procs := buildWindowsProcesses(entries, map[int]bool{500: true}, func(pid int, _ string) (float64, string, string) {
		queried[pid]++
		d := details[pid]
		return d.start, d.cmdLine, d.imgPath
	})

	if _, ok := procs.By[0]; ok {
		t.Fatal("PID 0 should be skipped")
	}
	for _, skipped := range []int{4, 99, 100} {
		if queried[skipped] != 0 {
			t.Fatalf("unrelated PID %d should not be queried in root-scoped scan", skipped)
		}
		if _, ok := procs.By[skipped]; !ok {
			t.Fatalf("unrelated PID %d should still have PPID entry", skipped)
		}
	}
	if procs.By[100].PPID != 4 {
		t.Fatalf("unrelated PID 100 PPID = %d, want 4", procs.By[100].PPID)
	}
	for _, desc := range []int{500, 501, 502, 503, 504} {
		if queried[desc] != 1 {
			t.Fatalf("descendant PID %d queried %d times, want 1", desc, queried[desc])
		}
	}
	if got := procs.By[502]; got.PPID != 501 || got.Start != 2200 || len(got.Argv) != 4 || got.Argv[0] != `C:\Program Files\nodejs\node.exe` {
		t.Fatalf("PID 502 = %+v", got)
	}
	if got := procs.By[503]; got.Command != "claude.exe" || !reflect.DeepEqual(got.Argv, []string{"claude.exe"}) || !IsClaudeCommand(got.Command, got.Argv) {
		t.Fatalf("PID 503 exe fallback = %+v", got)
	}
	wantImg := `C:\Program Files\PowerShell\7\pwsh.exe`
	if got := procs.By[504]; got.Command != `"`+wantImg+`"` || !reflect.DeepEqual(got.Argv, []string{wantImg}) {
		t.Fatalf("PID 504 imgPath fallback = %+v", got)
	}

	// Full scan (roots == nil): queries every non-zero PID.
	fullQueried := map[int]int{}
	full := buildWindowsProcesses(entries, nil, func(pid int, _ string) (float64, string, string) {
		fullQueried[pid]++
		d := details[pid]
		return d.start, d.cmdLine, d.imgPath
	})
	if fullQueried[100] != 1 || full.By[100].Start != 1000 {
		t.Fatalf("full scan did not query PID 100: queried=%d info=%+v", fullQueried[100], full.By[100])
	}
}

func TestWindowsIdlePollingSkipsNoLiveLocalAndBacksOffBareShells(t *testing.T) {
	now := 1_000_000_000_000.0
	asks := 0
	dirAsks := 0
	cc := NewCoreClaude(CoreClaudeDeps{
		Home:           t.TempDir(),
		Windows:        true,
		AskProcesses:   func() { asks++ },
		AskProcessDirs: func() { dirAsks++ },
		Now:            func() float64 { return now },
	})
	sessions := NewCoreSessions(CoreSessionsDeps{
		Home:    t.TempDir(),
		Windows: true,
		Claude:  cc,
		Now:     func() float64 { return now },
	})
	status := NewCoreStatus(CoreStatusDeps{
		Home:     t.TempDir(),
		Windows:  true,
		Claude:   cc,
		Sessions: sessions,
		Now:      func() float64 { return now },
	})

	parseTerm := func(raw string) *jsonx.Object {
		t.Helper()
		v, err := jsonx.Parse([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return objOf(v)
	}

	// 1. Zero live local terminals (empty, exited, or remote/WSL): NEVER polls Windows processes.
	remote := parseTerm(`{"address":"wsl-ubuntu/t1","pid":10,"title":"bash","foreground":{"pid":10,"name":"bash","argv":["bash"]},"status":{"app":"claude","state":"done"}}`)
	exited := parseTerm(`{"address":"t0","state":"exited","pid":20,"title":"pwsh","foreground":{"pid":20,"name":"pwsh.exe","argv":["pwsh.exe"]},"status":{"app":"codex","state":"done"}}`)
	nonLocal := []*jsonx.Object{remote, exited}
	status.NoticeTitles(nonLocal)
	status.DropLeftStatus(nonLocal)
	cc.FindClaudeSessions(nonLocal)
	if asks != 0 {
		t.Fatalf("expected 0 process polls with no live local terminals, got %d", asks)
	}
	if remote.Val("status") != nil {
		t.Fatalf("remote Linux/WSL shell leftover status should be cleared without Windows process polling, got %v", remote.Val("status"))
	}
	// Remote title change also must not trigger Windows process polling.
	remote.Set("title", "vim")
	now += 6_000
	status.NoticeTitles(nonLocal)
	status.DropLeftStatus(nonLocal)
	cc.FindClaudeSessions(nonLocal)
	if asks != 0 {
		t.Fatalf("remote title change should not poll Windows processes, got %d", asks)
	}

	// 2. Bare idle Windows shell: initial discovery polls once, then backs off to 30s (no 6s spikes).
	shell1 := func(title string) *jsonx.Object {
		return parseTerm(`{"address":"t1","pid":500,"title":"` + title + `","foreground":{"pid":500,"name":"pwsh.exe","argv":["pwsh.exe"]}}`)
	}
	barePs := ParseWindowsProcesses("500\t1\t999999900000\tpwsh.exe\n")

	now = 1_000_000_010_000
	ts := []*jsonx.Object{shell1("pwsh")}
	status.NoticeTitles(ts)
	status.DropLeftStatus(ts)
	cc.FindClaudeSessions(ts)
	if asks != 1 {
		t.Fatalf("initial bare shell look should ask once, got %d", asks)
	}
	if dirAsks != 0 {
		t.Fatalf("Windows should never call AskProcessDirs, got %d", dirAsks)
	}
	cc.SetProcesses(barePs)

	// Hub polls at +2s, +4s, +6s, ..., +28s: must NOT re-poll while unchanged bare idle shell.
	for dt := 2_000.0; dt <= 28_000.0; dt += 2_000.0 {
		now = 1_000_000_010_000 + dt
		ts = []*jsonx.Object{shell1("pwsh")}
		status.NoticeTitles(ts)
		status.DropLeftStatus(ts)
		cc.FindClaudeSessions(ts)
		if asks != 1 {
			t.Fatalf("idle bare shell polled again at +%dms (asks=%d)", int(dt), asks)
		}
	}

	// At +30s, quiet idle refresh runs once.
	now = 1_000_000_040_000
	ts = []*jsonx.Object{shell1("pwsh")}
	status.NoticeTitles(ts)
	status.DropLeftStatus(ts)
	cc.FindClaudeSessions(ts)
	if asks != 2 {
		t.Fatalf("expected quiet idle refresh at +30s, got asks=%d", asks)
	}

	// 3. Title change (user starts an agent in the shell) wakes immediately (750ms throttle).
	now = 1_000_000_042_000
	ts = []*jsonx.Object{shell1("Claude Code")}
	status.NoticeTitles(ts)
	if asks != 3 {
		t.Fatalf("title change should refresh immediately, got asks=%d", asks)
	}

	// 4. Opening a new shell breaks idle backoff as soon as the normal 5s window passes.
	now = 1_000_000_048_000
	shell2 := parseTerm(`{"address":"t2","pid":600,"title":"pwsh","foreground":{"pid":600,"name":"pwsh.exe","argv":["pwsh.exe"]}}`)
	ts = []*jsonx.Object{shell1("Claude Code"), shell2}
	status.NoticeTitles(ts)
	status.DropLeftStatus(ts)
	cc.FindClaudeSessions(ts)
	if asks != 4 {
		t.Fatalf("new shell should break idle backoff, got asks=%d", asks)
	}
}
