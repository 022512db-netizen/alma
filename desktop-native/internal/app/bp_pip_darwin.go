//go:build darwin

package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// bpPipAttachDecision decides whether to attach (+1), detach (-1), or leave
// unchanged (0) the AppKit child-window link between the PiP panel and its
// parent window:
//   - attach when both windows are visible (not miniaturized) on the same
//     display so macOS Stage Manager groups them together across app and Space
//     switches;
//   - detach when dragged onto a different display so macOS separate-Space
//     display bounds do not clip the panel;
//   - leave unchanged when hidden/minimized so AppKit is not forced to unhide
//     the parent window.
func bpPipAttachDecision(parentVisible, winVisible, sameScreen, alreadyAttached bool) int {
	if parentVisible && winVisible && sameScreen {
		if !alreadyAttached {
			return 1
		}
		return 0
	}
	if alreadyAttached && !sameScreen {
		return -1
	}
	return 0
}

// bpPipApplyMacWindow configures the macOS NSWindow of the PiP panel so it
// cooperates with Stage Manager and Spaces (Discord: cheng):
//   - marks the panel transient, excluded from Cmd+` cycling and the Window
//     menu, and usable alongside full-screen windows;
//   - when staying with the main window (!aboveApps), uses MoveToActiveSpace
//     and attaches the panel as an AppKit child window of the main window
//     whenever both are on the same display so Stage Manager groups them
//     together across app and Space switches.
func bpPipApplyMacWindow(win, parent *mygo.Window, aboveApps bool) {
	if win == nil {
		return
	}
	wh := win.NativeHandle()
	if wh == 0 {
		return
	}
	behavior := bpPipCollectionBehavior(aboveApps)
	mygo.RunOnMain(func() {
		w := objc.ID(wh)
		w.Send(objc.RegisterName("setCollectionBehavior:"), uintptr(behavior))
		w.Send(objc.RegisterName("setExcludedFromWindowsMenu:"), uintptr(1))
	})
	bpPipSyncMacAttach(win, parent, aboveApps)
}

// bpPipSyncMacAttach keeps an in-app PiP panel attached as an AppKit child of
// parent while both are on the same display (grouping them in Stage Manager),
// and detaches it if dragged to another display (avoiding separate-Space
// clipping when "Displays have separate Spaces" is enabled).
func bpPipSyncMacAttach(win, parent *mygo.Window, aboveApps bool) {
	if aboveApps || win == nil || parent == nil || win.IsDestroyed() || parent.IsDestroyed() {
		return
	}
	wh, ph := win.NativeHandle(), parent.NativeHandle()
	if wh == 0 || ph == 0 {
		return
	}
	mygo.RunOnMain(func() {
		w, p := objc.ID(wh), objc.ID(ph)
		pVis := objc.Send[bool](p, objc.RegisterName("isVisible")) && !objc.Send[bool](p, objc.RegisterName("isMiniaturized"))
		wVis := objc.Send[bool](w, objc.RegisterName("isVisible")) && !objc.Send[bool](w, objc.RegisterName("isMiniaturized"))
		pScreen := p.Send(objc.RegisterName("screen"))
		wScreen := w.Send(objc.RegisterName("screen"))
		sameScreen := pScreen != 0 && (wScreen == 0 || wScreen == pScreen)
		alreadyAttached := w.Send(objc.RegisterName("parentWindow")) == p
		switch bpPipAttachDecision(pVis, wVis, sameScreen, alreadyAttached) {
		case 1:
			p.Send(objc.RegisterName("addChildWindow:ordered:"), w, int64(1)) // NSWindowAbove
		case -1:
			p.Send(objc.RegisterName("removeChildWindow:"), w)
		}
	})
}

// bpPipMacAttached reports whether win is currently attached as an AppKit
// child window of parent (in which case AppKit moves win synchronously with
// parent and c4PipMainMoved must not shift it a second time).
func bpPipMacAttached(win, parent *mygo.Window) bool {
	if win == nil || parent == nil || win.IsDestroyed() || parent.IsDestroyed() {
		return false
	}
	wh, ph := win.NativeHandle(), parent.NativeHandle()
	if wh == 0 || ph == 0 {
		return false
	}
	var attached bool
	mygo.RunOnMain(func() {
		attached = objc.ID(wh).Send(objc.RegisterName("parentWindow")) == objc.ID(ph)
	})
	return attached
}
