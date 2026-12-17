package linuxscreen

// The compositor's tools run for real (screen-linux.ts' readTool, run,
// compositorOutputs, wakeOutputs, cursorPosition, wlrootsActiveWindow,
// wlrootsScreenShot, linuxWorkspaces, switchLinuxWorkspace, linuxDisplays,
// the screencopy probe, LockedHint and lock-session), behind a Runner the
// tests fake.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yetone/alma/server-go/internal/screenlive"
)

// GrimTimeout is how long grim may take for a picture.
const GrimTimeout = 3 * time.Second

// Runner runs a tool for at most timeout and gives what it wrote, its
// output kept when it fails too.
type Runner func(tool string, args []string, timeout time.Duration) ([]byte, error)

// ExecRunner runs the tool. A tool that isn't there says how to install
// it; one past its time says it gave no picture.
func ExecRunner(tool string, args []string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("Install " + tool + " on this computer to stream and control it (e.g. sudo apt install " + tool + ")")
	}
	if ctx.Err() != nil {
		return stdout.Bytes(), errors.New(tool + " gave no picture within " + strconv.FormatFloat(timeout.Seconds(), 'f', -1, 64) + "s")
	}
	msg := "Command failed: " + strings.Join(append([]string{tool}, args...), " ")
	if s := strings.TrimSpace(stderr.String()); s != "" {
		msg += "\n" + s
	}
	return stdout.Bytes(), errors.New(msg)
}

// Tools reaches this session's compositor. Getenv is the server's
// environment (os.Getenv when nil); Run the tools (ExecRunner when nil);
// Wayland the compositor's socket, for the screencopy probe.
type Tools struct {
	Getenv    func(string) string
	Run       Runner
	Wayland   *Wayland
	DirExists func(string) bool

	once   sync.Once
	hypr   *Hyprctl
	mu     sync.Mutex
	probed *bool
}

func (t *Tools) env(k string) string {
	if t.Getenv != nil {
		return t.Getenv(k)
	}
	return os.Getenv(k)
}

func (t *Tools) run(tool string, args []string, timeout time.Duration) ([]byte, error) {
	if t.Run != nil {
		return t.Run(tool, args, timeout)
	}
	return ExecRunner(tool, args, timeout)
}

// read is readTool: a compositor query's output, false when it failed or
// timed out.
func (t *Tools) read(tool string, args ...string) (string, bool) {
	out, err := t.run(tool, args, 2*time.Second)
	if err != nil {
		return "", false
	}
	return string(out), true
}

func (t *Tools) hyprland() bool { return t.env("HYPRLAND_INSTANCE_SIGNATURE") != "" }
func (t *Tools) sway() bool     { return t.env("SWAYSOCK") != "" }

// Hyprctl is this session's hyprctl, its dispatch forms remembered.
func (t *Tools) Hyprctl() *Hyprctl {
	t.once.Do(func() {
		t.hypr = &Hyprctl{Run: func(args []string) (string, error) {
			out, err := t.run("hyprctl", args, 5*time.Second)
			return string(out), err
		}}
	})
	return t.hypr
}

// Outputs are the compositor's monitors; nil when it can't say (not
// Hyprland, Sway or niri, or the query failed).
func (t *Tools) Outputs() []CompositorOutput {
	parsed := func(list []CompositorOutput, err error) []CompositorOutput {
		if err != nil {
			return nil
		}
		return list
	}
	switch {
	case t.hyprland():
		if out, ok := t.read("hyprctl", "-j", "monitors"); ok {
			return parsed(ParseHyprMonitors(out))
		}
	case t.sway():
		if out, ok := t.read("swaymsg", "-r", "-t", "get_outputs"); ok {
			return parsed(ParseSwayOutputs(out))
		}
	case t.env("NIRI_SOCKET") != "":
		focused := ""
		if f, ok := t.read("niri", "msg", "--json", "focused-output"); ok {
			focused = NiriFocusedName(f)
		}
		if out, ok := t.read("niri", "msg", "--json", "outputs"); ok {
			return parsed(ParseNiriOutputs(out, focused))
		}
	}
	return nil
}

// CursorPosition is where the pointer is, when the compositor says
// (Hyprland).
func (t *Tools) CursorPosition() (x, y float64, ok bool) {
	if !t.hyprland() {
		return 0, 0, false
	}
	out, err := t.run("hyprctl", []string{"cursorpos"}, 5*time.Second)
	if err != nil {
		return 0, 0, false
	}
	return ParseCursorPos(string(out))
}

// WakeOutputs powers the named outputs on, the compositor's way.
func (t *Tools) WakeOutputs(names []string) error {
	if t.hyprland() {
		return t.Hyprctl().WakeOutputs(names)
	}
	if t.sway() {
		for _, name := range names {
			// `power` since Sway 1.8, `dpms` before it.
			if _, err := t.run("swaymsg", []string{"output", name, "power", "on"}, 5*time.Second); err != nil {
				if _, err := t.run("swaymsg", []string{"output", name, "dpms", "on"}, 5*time.Second); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Screencopy is whether the compositor offers wlr-screencopy, once
// ProbeScreencopy has asked; nil before.
func (t *Tools) Screencopy() *bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.probed
}

// ProbeScreencopy asks the compositor (once) whether it offers
// wlr-screencopy.
func (t *Tools) ProbeScreencopy() bool {
	if p := t.Screencopy(); p != nil {
		return *p
	}
	w := t.Wayland
	if w == nil {
		w = &Wayland{}
	}
	globals, _ := w.Globals(SocketPath(t.env))
	yes := globals["zwlr_screencopy_manager_v1"]
	t.mu.Lock()
	t.probed = &yes
	t.mu.Unlock()
	return yes
}

// Compositor is wlrootsCompositor for this session.
func (t *Tools) Compositor() string { return WlrootsCompositor(t.env, t.Screencopy()) }

// ActiveWindow is the focused window on Hyprland, Sway or niri; nil when
// unknown or nothing has focus.
func (t *Tools) ActiveWindow() *ActiveWindow {
	var (
		tool  string
		args  []string
		parse func(string) (*ActiveWindow, error)
	)
	switch t.Compositor() {
	case "hyprland":
		tool, args, parse = "hyprctl", []string{"-j", "activewindow"}, ParseHyprActiveWindow
	case "sway":
		tool, args, parse = "swaymsg", []string{"-r", "-t", "get_tree"}, ParseSwayFocused
	case "niri":
		tool, args, parse = "niri", []string{"msg", "--json", "focused-window"}, ParseNiriFocusedWindow
	default:
		return nil
	}
	out, ok := t.read(tool, args...)
	if !ok {
		return nil
	}
	w, err := parse(out)
	if err != nil {
		return nil
	}
	return w
}

// ScreenShot is a JPEG of the focused monitor through grim, its long
// edge at most maxLongEdge; nil while that monitor is asleep (DPMS): grim
// would only hang on it, and nobody is looking at it.
func (t *Tools) ScreenShot(maxLongEdge, quality float64) ([]byte, error) {
	args := FocusedShotArgs(t.Outputs(), maxLongEdge, quality)
	if args == nil {
		return nil, nil
	}
	return t.run("grim", args, GrimTimeout)
}

// Workspaces are the workspaces on the monitor showing displayID (the
// focused one when unknown), on Hyprland or Sway; nil elsewhere or when
// the compositor can't say.
func (t *Tools) Workspaces(displays []Placed, displayID *int64) []Workspace {
	hypr := t.hyprland()
	if !hypr && !t.sway() {
		return nil
	}
	outputs := t.Outputs()
	if len(outputs) == 0 {
		return nil
	}
	output, found := CompositorOutput{}, false
	if displayID != nil {
		output, found = MatchOutputs(displays, outputs)[*displayID]
	}
	if !found {
		output = outputs[0]
		for _, o := range outputs {
			if o.Focused {
				output = o
				break
			}
		}
	}
	if hypr {
		ws, ok1 := t.read("hyprctl", "-j", "workspaces")
		mons, ok2 := t.read("hyprctl", "-j", "monitors")
		clients, ok3 := t.read("hyprctl", "-j", "clients")
		if !ok1 || !ok2 {
			return nil
		}
		if !ok3 {
			clients = "[]"
		}
		list, err := ParseHyprWorkspaces(ws, mons, clients, output.Name)
		if err != nil {
			return nil
		}
		return list
	}
	ws, ok := t.read("swaymsg", "-r", "-t", "get_workspaces")
	if !ok {
		return nil
	}
	tree, ok := t.read("swaymsg", "-r", "-t", "get_tree")
	if !ok {
		tree = "{}"
	}
	list, err := ParseSwayWorkspaces(ws, tree, output.Name)
	if err != nil {
		return nil
	}
	return list
}

// SwitchWorkspace shows a workspace (an id from Workspaces).
func (t *Tools) SwitchWorkspace(id string) error {
	if t.hyprland() {
		return t.Hyprctl().SwitchWorkspace(id)
	}
	if t.sway() {
		_, err := t.run("swaymsg", SwayWorkspaceArgs(id), 5*time.Second)
		return err
	}
	return errors.New("This desktop has no workspaces to switch")
}

// SessionLocked is linuxSessionLocked: logind's LockedHint, which both
// lockers set; where logind can't say, events (the lock events the native
// app passes on). Falls back to Hyprland / Omarchy ext-session-lock probes
// because quickshell lockers (e.g. omarchy.lock) leave LockedHint at "no"
// (Discord: Alex).
func (t *Tools) SessionLocked(events func() bool) bool {
	if SessionLocked(func() (string, error) {
		out, err := t.run("loginctl", []string{"show-session", "auto", "-p", "LockedHint", "--value"}, 2*time.Second)
		return string(out), err
	}, events) {
		return true
	}
	return t.compositorLocked()
}

func (t *Tools) isOmarchy() bool {
	de := t.DirExists
	if de == nil {
		de = func(p string) bool {
			fi, err := os.Stat(p)
			return err == nil && fi.IsDir()
		}
	}
	return DetectDesktop(t.env, de) == "omarchy"
}

func (t *Tools) compositorLocked() bool {
	if t.hyprland() {
		if out, ok := t.read("hyprctl", "-j", "monitors"); ok && HyprMonitorsLocked(out) {
			return true
		}
	}
	if t.isOmarchy() {
		if out, ok := t.read("omarchy-shell", "lock", "isLocked"); ok {
			switch strings.ToLower(strings.TrimSpace(out)) {
			case "true":
				return true
			case "false":
				return false
			}
		}
		if _, err := t.run("omarchy-hyprland-session-locked", nil, 2*time.Second); err == nil {
			return true
		}
	}
	return false
}

// LockSession locks this session again (GNOME, KDE, and
// hypridle/swayidle with a lock_cmd all answer logind's Lock).
func (t *Tools) LockSession() error {
	_, err := t.run("loginctl", []string{"lock-session"}, 3*time.Second)
	return err
}

// SystemDisplay is one display as the desktop numbers it (the ids capture
// and input use): its label, logical bounds and scale factor.
type SystemDisplay struct {
	ID     int64
	Label  string
	Bounds Rect
	Scale  float64
	// Primary is the desktop's main display, where the platform says.
	Primary bool
}

// Displays are the displays to offer. Wayland has no "primary" display
// (Chromium just takes the first output), so where the compositor says
// which monitor has focus, that one leads; else primaryID does. The
// compositor's names, sizes and real fractional scale win over the
// toolkit's (GTK3 truncates 1.5/1.6 to 1).
func (t *Tools) Displays(all []SystemDisplay, primaryID int64) []screenlive.ScreenDisplay {
	var outputs []CompositorOutput
	if t.env("WAYLAND_DISPLAY") != "" {
		outputs = t.Outputs()
	}
	return LinuxDisplays(all, primaryID, outputs)
}

// LinuxDisplays is Displays given the compositor's outputs (nil when it
// can't say).
func LinuxDisplays(all []SystemDisplay, primaryID int64, outputs []CompositorOutput) []screenlive.ScreenDisplay {
	matched := map[int64]CompositorOutput{}
	if outputs != nil {
		placed := make([]Placed, len(all))
		for i, d := range all {
			placed[i] = Placed{ID: d.ID, X: d.Bounds.X, Y: d.Bounds.Y}
		}
		matched = MatchOutputs(placed, outputs)
	}
	primary := primaryID
	for _, d := range all {
		if o, ok := matched[d.ID]; ok && o.Focused {
			primary = d.ID
			break
		}
	}
	list := make([]screenlive.ScreenDisplay, len(all))
	for i, d := range all {
		o, ok := matched[d.ID]
		name := d.Label
		if ok {
			name = o.Name
			if o.Description != "" {
				name += " · " + o.Description
			}
		} else if name == "" {
			name = "Display " + strconv.Itoa(i+1)
		}
		scale := d.Scale
		if ok && o.Scale > 0 {
			scale = o.Scale
		} else if scale == 0 {
			scale = 1
		}
		width, height := d.Bounds.Width, d.Bounds.Height
		if ok && o.Width > 0 {
			width = o.Width
		}
		if ok && o.Height > 0 {
			height = o.Height
		}
		list[i] = screenlive.ScreenDisplay{ID: d.ID, Name: name, Width: width, Height: height, Scale: scale, Primary: d.ID == primary}
	}
	return list
}
