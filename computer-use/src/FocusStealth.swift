import AppKit
import CoreGraphics
import Foundation

// Private Carbon CPS (Core Process Services) APIs. These are marked
// deprecated since 10.9 but still function in macOS 14 and what Codex
// uses to make a target window key WITHOUT making the process frontmost.
//
// SetFrontProcessWithOptions with kSetFrontProcessFrontWindowOnly:
//   "If this option is set, the process's frontmost window is made key.
//    If not set, the process is made the front process."
// The critical difference: the former activates ONLY the window for key
// input — Dock, menu bar, and frontmost-app state are untouched. No
// flicker. The target app then processes the subsequent CGEvent as if
// it were the key app, because its window IS the key window.
private let kSetFrontProcessFrontWindowOnly: UInt32 = 1 << 0

// Build a ProcessSerialNumber by pid. GetProcessForPID lives in the
// Process Manager (HIServices/ApplicationServices). It's also deprecated
// but is what Codex uses (their strings show "_GetProcessForPID" in the
// import table).
private struct PSN {
    var highLongOfPSN: UInt32
    var lowLongOfPSN: UInt32
}

@_silgen_name("GetProcessForPID")
private func _GetProcessForPID(_ pid: pid_t, _ psn: UnsafeMutablePointer<PSN>) -> OSStatus

@_silgen_name("SetFrontProcessWithOptions")
private func _SetFrontProcessWithOptions(_ psn: UnsafePointer<PSN>, _ options: UInt32) -> OSStatus

/// Sentinel written to `kCGEventSourceUserData` of every event we synthesize.
/// The focus-steal preventer's event tap matches this and lets our own
/// events through instead of dropping them alongside the system focus-change
/// notifications it's filtering out.
///
/// 8 ASCII chars → 64-bit int: "ALMANOFL" (ALMa NO FLicker).
let AlmaSyntheticEventSentinel: Int64 = 0x414C_4D41_4E4F_464C

/// Make `pid`'s front window the system key window WITHOUT making the
/// process itself frontmost. This is Codex's actual mechanism (reverse-
/// engineered from SkyComputerUseService's use of `SetFrontProcessWith
/// Options` + `kCPSNotifyKeyFocusTaken`):
///
/// • The Window Server's "front process" stays whoever it was — the
///   Dock highlight, menu bar, and cmd-tab order are all unchanged.
/// • The target process's frontmost window gains key status — any
///   subsequent CGEventPostToPid lands in a live, event-processing
///   window instead of being silently discarded.
///
/// No restoration needed on exit: because the front PROCESS never
/// changed, there's nothing to restore. Only the target window's key
/// status toggled, and the system naturally returns key focus to the
/// user's app as soon as they move or click their own cursor.
///
/// Returns true on success, false if the private API returned an error
/// (caller can fall back to plain CGEventPostToPid with the caveat that
/// some apps will drop the event).
@discardableResult
func makeWindowKeyWithoutActivating(pid: pid_t) -> Bool {
    var psn = PSN(highLongOfPSN: 0, lowLongOfPSN: 0)
    guard _GetProcessForPID(pid, &psn) == 0 else { return false }
    let err = _SetFrontProcessWithOptions(&psn, kSetFrontProcessFrontWindowOnly)
    return err == 0
}

/// Force `pid` to be the front process at the CPS layer WITHOUT the
/// `kSetFrontProcessFrontWindowOnly` flag — i.e. the real system-wide
/// frontmost. Used to reassert the user's original app after a click
/// caused the target to self-activate (a common Cocoa behaviour: many
/// apps call `[NSApp activateIgnoringOtherApps:]` from their click
/// handler). This is Codex's `reenableKFocusSteal` — wrapping the click
/// with "make target key, click, restore original front" all inside
/// the FocusStealPreventer tap window so the user-visible flicker is
/// suppressed.
@discardableResult
func restoreFrontProcess(pid: pid_t) -> Bool {
    var psn = PSN(highLongOfPSN: 0, lowLongOfPSN: 0)
    guard _GetProcessForPID(pid, &psn) == 0 else { return false }
    let err = _SetFrontProcessWithOptions(&psn, 0)
    return err == 0
}

/// Watch `NSWorkspace.didActivateApplicationNotification` while active.
/// If ANY process other than `preservePid` becomes frontmost, snap back
/// to `preservePid` immediately — no delay, no polling.
///
/// Why this exists: many Cocoa / CEF apps respond to a mouse click by
/// calling `[NSApp activateIgnoringOtherApps:]` in their click handler.
/// We can't prevent that (it's the target's own code). But we can
/// observe the activation notification the moment it fires and undo
/// it in the same main-loop cycle, so the user sees no menu-bar swap
/// or dock-highlight jump.
final class PreserveFrontmostWatcher {
    private let preservePid: pid_t
    private var observer: NSObjectProtocol?

    init(preservePid: pid_t) {
        self.preservePid = preservePid
    }

    func begin() {
        let center = NSWorkspace.shared.notificationCenter
        observer = center.addObserver(
            forName: NSWorkspace.didActivateApplicationNotification,
            object: nil,
            queue: .main
        ) { [weak self] notif in
            guard let self = self else { return }
            guard let app = notif.userInfo?[NSWorkspace.applicationUserInfoKey] as? NSRunningApplication else { return }
            if app.processIdentifier != self.preservePid {
                // Someone else (likely the click target self-activating)
                // just became frontmost. Force the original back right now.
                _ = restoreFrontProcess(pid: self.preservePid)
            }
        }
    }

    func end() {
        if let o = observer {
            NSWorkspace.shared.notificationCenter.removeObserver(o)
        }
        observer = nil
    }
}

/// RAII handle that asserts AXManualAccessibility + AXEnhancedUserInterface
/// on a target app while held. Matches Codex's `AXEnablementAssertion`.
///
/// Why: Electron/CEF apps lazy-populate their accessibility tree only when
/// they believe a screen reader is watching. Setting these two attributes
/// forces the tree to reify immediately — replacing the 150ms sleep +
/// `activate()` dance the naive approach needed. No focus change involved.
final class AXEnablementAssertion {
    private let el: AXUIElement
    private let prevEnhanced: Bool
    private let prevManual: Bool

    init(pid: pid_t) {
        el = AXUIElementCreateApplication(pid)
        prevEnhanced = AXEnablementAssertion.read(el, "AXEnhancedUserInterface")
        prevManual = AXEnablementAssertion.read(el, "AXManualAccessibility")
        _ = AXUIElementSetAttributeValue(el, "AXEnhancedUserInterface" as CFString, kCFBooleanTrue)
        _ = AXUIElementSetAttributeValue(el, "AXManualAccessibility" as CFString, kCFBooleanTrue)
    }

    deinit {
        _ = AXUIElementSetAttributeValue(el, "AXEnhancedUserInterface" as CFString,
                                         prevEnhanced ? kCFBooleanTrue : kCFBooleanFalse)
        _ = AXUIElementSetAttributeValue(el, "AXManualAccessibility" as CFString,
                                         prevManual ? kCFBooleanTrue : kCFBooleanFalse)
    }

    private static func read(_ el: AXUIElement, _ name: String) -> Bool {
        var raw: CFTypeRef?
        let err = AXUIElementCopyAttributeValue(el, name as CFString, &raw)
        guard err == .success, let v = raw as? Bool else { return false }
        return v
    }
}

/// Installs a `kCGAnnotatedSessionEventTap` that DROPS every
/// `NSAppKitDefined` event in flight — the channel through which the
/// WindowServer notifies AppKit that the frontmost app has changed, which
/// is what triggers the visible deactivate/activate animation ("flicker").
///
/// Strategy:
///   • Tap at session scope, head-insert, default options.
///   • Let our own synthesized events through via the sentinel in
///     `kCGEventSourceUserData`.
///   • Drop every NSAppKitDefined (CGEvent type 13) event — they are the
///     `kCPSNotify*` family AppKit listens for. Other events (mouse /
///     keyboard / tablet / ...) flow normally, so no observable behaviour
///     changes for anything except focus animations.
///
/// This is Codex's `SystemFocusStealPreventer` reimplemented without the
/// ViewBridge-tap second channel for now — ViewBridge leaks only affect
/// specific Sonoma+ Electron text inputs, a later iteration can add it.
final class FocusStealPreventer {
    private var tap: CFMachPort?
    private var src: CFRunLoopSource?

    func begin() {
        // CGEventType rawValue 13 == NSEvent.EventType.appKitDefined.
        // We intentionally do NOT filter by pid inside the callback — the
        // notifications come from the WindowServer session, not a specific
        // app, so filtering by pid would miss them.
        let mask: CGEventMask = (1 << 13)

        let cb: CGEventTapCallBack = { _, _, event, _ in
            // Let Alma's own synthesized events through untouched. The
            // sentinel marks every event dispatched via `EventDispatch`.
            let userData = event.getIntegerValueField(.eventSourceUserData)
            if userData == AlmaSyntheticEventSentinel {
                return Unmanaged.passUnretained(event)
            }
            // Everything else at type 13 is a focus/activation notification
            // while the tap is active — drop it so AppKit never animates.
            return nil
        }

        guard
            let t = CGEvent.tapCreate(
                tap: .cgAnnotatedSessionEventTap,
                place: .headInsertEventTap,
                options: .defaultTap,
                eventsOfInterest: mask,
                callback: cb,
                userInfo: nil
            )
        else {
            return
        }
        tap = t
        src = CFMachPortCreateRunLoopSource(nil, t, 0)
        if let s = src {
            CFRunLoopAddSource(CFRunLoopGetCurrent(), s, .commonModes)
        }
        CGEvent.tapEnable(tap: t, enable: true)
    }

    func end() {
        if let t = tap {
            CGEvent.tapEnable(tap: t, enable: false)
            CFMachPortInvalidate(t)
        }
        if let s = src {
            CFRunLoopRemoveSource(CFRunLoopGetCurrent(), s, .commonModes)
        }
        tap = nil
        src = nil
    }
}
