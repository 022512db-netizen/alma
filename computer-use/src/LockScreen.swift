import AppKit
import ApplicationServices
import CoreGraphics
import Foundation
import IOKit.pwr_mgt

/// The Mac's lock screen, for remote control from the phone.
///
/// While the session is locked, ScreenCaptureKit lists no displays ("No
/// shareable display available"), so the picture comes from the older
/// display capture instead, which still sees the lock screen. Unlocking is
/// what remote-desktop apps do: wake the display, put the password in
/// loginwindow's password field (through Accessibility, falling back to
/// typing it), and watch the session flag flip. The password is used once
/// and never stored or logged here.
enum LockScreen {

    // MARK: - State

    static var isLocked: Bool {
        guard let d = CGSessionCopyCurrentDictionary() as? [String: Any] else { return false }
        if let b = d["CGSSessionScreenIsLocked"] as? Bool { return b }
        if let n = d["CGSSessionScreenIsLocked"] as? NSNumber { return n.boolValue }
        return false
    }

    // MARK: - Capture

    /// The display as the legacy capture sees it, lock screen included,
    /// scaled so the long edge is at most `maxWidth`.
    static func captureDisplay(displayID: CGDirectDisplayID?, maxWidth: Int?) throws -> CGImage {
        let id = displayID ?? CGMainDisplayID()
        // Looked up at run time: the SDK marks it obsoleted, but the
        // system still ships it and it is the one capture loginwindow allows.
        typealias Fn = @convention(c) (CGDirectDisplayID) -> Unmanaged<CGImage>?
        guard
            let sym = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "CGDisplayCreateImage"),
            let full = unsafeBitCast(sym, to: Fn.self)(id)?.takeRetainedValue()
        else {
            throw CUError.internalError("The display could not be captured while the Mac is locked")
        }
        guard let cap = maxWidth, cap > 0, full.width > cap else { return full }
        let w = cap
        let h = max(1, Int(Double(full.height) * Double(cap) / Double(full.width)))
        guard let ctx = CGContext(
            data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: 0,
            space: CGColorSpace(name: CGColorSpace.sRGB)!,
            bitmapInfo: CGImageAlphaInfo.noneSkipFirst.rawValue | CGBitmapInfo.byteOrder32Little.rawValue
        ) else { return full }
        ctx.interpolationQuality = .medium
        ctx.draw(full, in: CGRect(x: 0, y: 0, width: w, height: h))
        return ctx.makeImage() ?? full
    }

    // MARK: - Wake

    /// Light the display as a key press would: a locked Mac's display is
    /// usually asleep, and the password field exists only once it is up.
    static func wake() {
        var id: IOPMAssertionID = 0
        if IOPMAssertionDeclareUserActivity("Alma remote control" as CFString, kIOPMUserActiveLocal, &id) == kIOReturnSuccess {
            // The activity assertion times out on its own; release ours.
            DispatchQueue.global().asyncAfter(deadline: .now() + 5) { IOPMAssertionRelease(id) }
        }
    }

    // MARK: - Lock

    /// Lock now, as ⌃⌘Q does.
    static func lock() throws {
        guard
            let h = dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login", RTLD_NOW),
            let sym = dlsym(h, "SACLockScreenImmediate")
        else { throw CUError.internalError("Locking the screen is not available on this Mac") }
        typealias Fn = @convention(c) () -> Int32
        _ = unsafeBitCast(sym, to: Fn.self)()
    }

    // MARK: - Unlock

    enum UnlockOutcome: String {
        case unlocked
        case notLocked = "not_locked"
        /// The password went in and the Mac stayed locked: most likely wrong.
        case stillLocked = "still_locked"
    }

    static func unlock(password: String) throws -> UnlockOutcome {
        guard isLocked else { return .notLocked }
        guard !password.isEmpty else { throw CUError.invalidArg("unlock requires a password") }
        guard AXIsProcessTrusted() else { throw CUError.axDenied() }

        wake()
        // The password field appears a beat after the display lights.
        var field: AXUIElement?
        for _ in 0..<20 {
            field = passwordField()
            if field != nil { break }
            nudgePasswordPrompt()
            Thread.sleep(forTimeInterval: 0.15)
        }

        // Through Accessibility when the field takes the value — checked by
        // its character count, since an AX set can report success and leave
        // a secure field empty. Otherwise typed, key by key.
        var viaAX = false
        if let field {
            AXUIElementSetAttributeValue(field, kAXFocusedAttribute as CFString, kCFBooleanTrue)
            if AXUIElementSetAttributeValue(field, kAXValueAttribute as CFString, password as CFString) == .success,
               characterCount(field).map({ $0 == password.utf16.count }) ?? true {
                viaAX = true
                if AXUIElementPerformAction(field, kAXConfirmAction as CFString) != .success { pressReturn() }
            } else {
                AXUIElementSetAttributeValue(field, kAXValueAttribute as CFString, "" as CFString)
            }
        }
        if !viaAX {
            try RemoteControl.typePassword(password)
            pressReturn()
        }

        // Unlocking animates; give it a few seconds.
        for i in 0..<40 {
            Thread.sleep(forTimeInterval: 0.1)
            if !isLocked { return .unlocked }
            // AXConfirm can succeed without submitting: the password still
            // sits in the field. A wrong one would have been cleared.
            if viaAX, i == 12, let field, (characterCount(field) ?? 0) > 0 { pressReturn() }
        }
        return .stillLocked
    }

    /// How many characters a (secure) text field holds, when it says.
    private static func characterCount(_ field: AXUIElement) -> Int? {
        var n: CFTypeRef?
        guard AXUIElementCopyAttributeValue(field, kAXNumberOfCharactersAttribute as CFString, &n) == .success else { return nil }
        return (n as? NSNumber)?.intValue
    }

    private static func pressReturn() {
        guard let src = CGEventSource(stateID: .hidSystemState) else { return }
        CGEvent(keyboardEventSource: src, virtualKey: 0x24, keyDown: true)?.post(tap: .cghidEventTap)
        CGEvent(keyboardEventSource: src, virtualKey: 0x24, keyDown: false)?.post(tap: .cghidEventTap)
    }

    /// The lock screen sometimes shows only the clock until a key or click;
    /// a Shift tap brings up the password prompt without typing anything.
    private static func nudgePasswordPrompt() {
        guard let src = CGEventSource(stateID: .hidSystemState) else { return }
        CGEvent(keyboardEventSource: src, virtualKey: 0x38, keyDown: true)?.post(tap: .cghidEventTap)
        CGEvent(keyboardEventSource: src, virtualKey: 0x38, keyDown: false)?.post(tap: .cghidEventTap)
    }

    /// loginwindow's secure text field, if it is up.
    private static func passwordField() -> AXUIElement? {
        guard let app = NSWorkspace.shared.runningApplications.first(where: { $0.bundleIdentifier == "com.apple.loginwindow" }) else {
            return nil
        }
        return findSecureField(AXUIElementCreateApplication(app.processIdentifier), depth: 0)
    }

    private static func findSecureField(_ el: AXUIElement, depth: Int) -> AXUIElement? {
        if depth > 10 { return nil }
        var sub: CFTypeRef?
        AXUIElementCopyAttributeValue(el, kAXSubroleAttribute as CFString, &sub)
        if (sub as? String) == (kAXSecureTextFieldSubrole as String) { return el }
        var kids: CFTypeRef?
        AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &kids)
        for k in (kids as? [AXUIElement]) ?? [] {
            if let f = findSecureField(k, depth: depth + 1) { return f }
        }
        return nil
    }
}
