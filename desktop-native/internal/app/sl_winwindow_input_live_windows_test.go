//go:build windows

package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// slwInputTargetPS is a window of another process that writes down what
// reaches it: presses on its top band ("down Left 1", "double") and the
// text box's contents (log + ".text"). Arguments: title, log, x, y.
const slwInputTargetPS = `
Add-Type -AssemblyName System.Windows.Forms
$title, $log, $x, $y = $args[0], $args[1], [int]$args[2], [int]$args[3]
$f = New-Object Windows.Forms.Form
$f.Text = $title
$f.StartPosition = 'Manual'
$f.Location = New-Object Drawing.Point($x, $y)
$f.Size = New-Object Drawing.Size(640, 420)
$t = New-Object Windows.Forms.RichTextBox
$t.Dock = 'Fill'
$t.Add_TextChanged({ [IO.File]::WriteAllText($log + '.text', $t.Text) })
$p = New-Object Windows.Forms.Panel
$p.Dock = 'Top'
$p.Height = 150
$p.BackColor = 'LightSteelBlue'
$p.Add_MouseDown({ param($s, $e) [IO.File]::AppendAllText($log, "down $($e.Button) $($e.Clicks)` + "`n" + `") })
$p.Add_MouseDoubleClick({ [IO.File]::AppendAllText($log, "double` + "`n" + `") })
$f.Controls.Add($t)
$f.Controls.Add($p)
$f.Add_Shown({ $t.Focus() })
[Windows.Forms.Application]::Run($f)
`

// slwInputCoverPS is a plain window of a third process, laid over the target.
const slwInputCoverPS = `
Add-Type -AssemblyName System.Windows.Forms
$f = New-Object Windows.Forms.Form
$f.Text = $args[0]
$f.StartPosition = 'Manual'
$f.Location = New-Object Drawing.Point([int]$args[1], [int]$args[2])
$f.Size = New-Object Drawing.Size(700, 480)
$f.BackColor = 'Salmon'
[Windows.Forms.Application]::Run($f)
`

// TestSlwLiveWindowInput sends the phone's real input to one window of
// another process while a window of a third covers it, in a signed-in
// session (ALMA_SLW_LIVE, as TestSlwLive): presses raise it and land on it,
// keys and text bring it forward and type into it, a scroll leaves the
// window in front where it is.
func TestSlwLiveWindowInput(t *testing.T) {
	dir := os.Getenv("ALMA_SLW_LIVE")
	if dir == "" {
		t.Skip("ALMA_SLW_LIVE not set")
	}
	if err := slwCheckDesktop(); err != nil {
		t.Fatalf("desktop: %v", err)
	}
	// As the app (its manifest): physical pixels everywhere.
	slwUser32.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(0) - 3)
	tag := strconv.Itoa(os.Getpid())
	log := filepath.Join(dir, "input-"+tag+".log")
	_ = os.Remove(log)
	_ = os.Remove(log + ".text")
	start := func(name, script string, args ...string) *exec.Cmd {
		ps := filepath.Join(dir, name+"-"+tag+".ps1")
		if err := os.WriteFile(ps, []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("powershell", append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-STA", "-File", ps}, args...)...)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
		return cmd
	}
	find := func(title string) int64 {
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
			rows, err := slwWindows(slwWindowsRequest{})
			if err != nil {
				t.Fatalf("windows: %v", err)
			}
			for _, r := range rows {
				if r.Title == title {
					return r.ID
				}
			}
		}
		t.Fatalf("%q never listed", title)
		return 0
	}
	targetTitle, coverTitle := "Alma slw input target "+tag, "Alma slw input cover "+tag
	start("target", slwInputTargetPS, targetTitle, log, "220", "180")
	target := find(targetTitle)
	start("cover", slwInputCoverPS, coverTitle, "190", "150")
	cover := find(coverTitle)
	t.Logf("target %d, cover %d", target, cover)

	readLog := func() string { b, _ := os.ReadFile(log); return string(b) }
	readText := func() string { b, _ := os.ReadFile(log + ".text"); return strings.ReplaceAll(string(b), "\r\n", "\n") }
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Errorf("%s: log %q, text %q", what, readLog(), readText())
	}
	coverInFront := func(step string) {
		t.Helper()
		if err := slwFocusWindow(cover); err != nil {
			t.Fatalf("%s: focus the cover: %v", step, err)
		}
		waitFor(step+": cover in front", func() bool { return slwForegroundIs(uintptr(cover)) })
	}
	targetInFront := func(step string) {
		t.Helper()
		waitFor(step+": target in front", func() bool { return slwForegroundIs(uintptr(target)) })
	}
	in := func(step string, args slwInputArgs) {
		t.Helper()
		args.WindowID = &target
		if err := slwInput(args); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	shot := func(name string) {
		if jpg, _, _, _, err := slwShotWindow(slwShotRequest{WindowID: &target, Quality: 0.7}); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "input-"+name+".jpg"), jpg, 0o644)
		}
	}

	// A system prompt (Windows asking something: a firewall question) dims
	// the desktop: no window takes a press until it is answered, and a press
	// tells the phone so.
	dimmed := false
	if f, ok := slwFrame(uintptr(target)); ok {
		x, y := slwFrac(f.Left, f.Right-f.Left, 0.5), slwFrac(f.Top, f.Bottom-f.Top, 0.25)
		at := slwCall(slwWindowFromPoint, uintptr(uint32(x))|uintptr(uint32(y))<<32)
		dimmed = slwWindowClass(slwCall(slwGetAncestor, at, slwGARoot)) == "Shell_SystemDim"
	}
	if dimmed {
		t.Log("a system prompt dims the desktop: presses answer errSlwSystemPrompt, keys still go to the window")
		id := target
		if err := slwInput(slwInputArgs{Kind: "pointer", Action: "click", Button: "left", X: 0.5, Y: 0.25, WindowID: &id}); !errors.Is(err, errSlwSystemPrompt) {
			t.Errorf("click under a system prompt: %v, want errSlwSystemPrompt", err)
		}
	}

	// The band is the top 150 of 420 points (y 0.25), the text box below (y 0.75).
	if !dimmed {
		coverInFront("click")
		in("click", slwInputArgs{Kind: "pointer", Action: "click", Button: "left", X: 0.5, Y: 0.25})
		targetInFront("click")
		waitFor("click lands on the target", func() bool { return strings.Contains(readLog(), "down Left 1") })

		coverInFront("right")
		in("right", slwInputArgs{Kind: "pointer", Action: "right", X: 0.5, Y: 0.25})
		targetInFront("right")
		waitFor("right click lands on the target", func() bool { return strings.Contains(readLog(), "down Right 1") })

		coverInFront("double")
		in("double", slwInputArgs{Kind: "pointer", Action: "double", X: 0.5, Y: 0.25})
		targetInFront("double")
		waitFor("double click lands on the target", func() bool { return strings.Contains(readLog(), "double") })

		coverInFront("drag")
		in("drag down", slwInputArgs{Kind: "pointer", Action: "down", Button: "left", X: 0.4, Y: 0.25})
		in("drag move", slwInputArgs{Kind: "pointer", Action: "move", X: 0.6, Y: 0.25})
		in("drag up", slwInputArgs{Kind: "pointer", Action: "up", Button: "left", X: 0.6, Y: 0.25})
		targetInFront("drag")
	}

	coverInFront("text")
	in("text", slwInputArgs{Kind: "text", Text: "hello 你好 🙂"})
	targetInFront("text")
	waitFor("text typed into the target", func() bool { return readText() == "hello 你好 🙂" })
	shot("text")

	coverInFront("keys")
	in("select all", slwInputArgs{Kind: "key", Key: "cmd+a"})
	targetInFront("keys")
	in("replace", slwInputArgs{Kind: "text", Text: "X"})
	in("return", slwInputArgs{Kind: "key", Key: "return"})
	in("line two", slwInputArgs{Kind: "text", Text: "line2"})
	in("backspace", slwInputArgs{Kind: "key", Key: "delete"})
	in("word left", slwInputArgs{Kind: "key", Key: "opt+left"})
	in("insert", slwInputArgs{Kind: "text", Text: ">"})
	waitFor("keys edit the target", func() bool { return readText() == "X\n>line" })
	shot("keys")

	coverInFront("scroll")
	in("scroll", slwInputArgs{Kind: "scroll", X: 0.5, Y: 0.75, DY: -120})
	time.Sleep(300 * time.Millisecond)
	if !slwForegroundIs(uintptr(cover)) {
		t.Error("a scroll raised the target")
	}

	if !dimmed {
		coverInFront("click text box")
		in("click text box", slwInputArgs{Kind: "pointer", Action: "click", Button: "left", X: 0.9, Y: 0.9})
		targetInFront("click text box")
		in("type at the click", slwInputArgs{Kind: "text", Text: "!"})
		waitFor("typing after a click goes to the text box", func() bool { return strings.HasSuffix(readText(), "!") })
	}
	shot("end")
	t.Logf("log %q, text %q", readLog(), readText())
}
