import AppKit
import CoreGraphics
import Foundation

/// Sentinel written to `kCGEventSourceUserData` of every event we synthesize.
/// The focus-steal preventer's event tap matches this and lets our own
/// events through instead of dropping them alongside the system focus-change
/// notifications it's filtering out.
///
/// 8 ASCII chars → 64-bit int: "ALMANOFL" (ALMa NO FLicker).
let AlmaSyntheticEventSentinel: Int64 = 0x414C_4D41_4E4F_464C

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
