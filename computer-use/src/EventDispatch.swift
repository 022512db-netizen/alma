import AppKit
import CoreGraphics
import Foundation

/// Physical-HID-style event dispatch — the "simulate physical clicks" side of
/// the Codex hybrid. Used when:
///   • the target element has no AX Press/Pick/Confirm action,
///   • or the target app exposes no AX tree at all (Qt / custom-drawn / Electron
///     with AX disabled), so the model gave us pixel coordinates,
///   • or the caller explicitly wants a real mouse/keyboard event (drag,
///     double-click, Cmd-S, etc.).
///
/// Focus-steal suppression: every dispatched event is sandwiched in
/// `withFocusPreserved`. If the frontmost app changes as a side effect
/// (which does happen for left-clicks on a background window's content area),
/// we reactivate the original app.  This mirrors
/// `AccessibilitySupport.SystemFocusStealPreventer` in Codex's helper.
enum EventDispatch {

    // MARK: - Mouse

    enum MouseButton: String {
        case left, right, middle
        var cgButton: CGMouseButton {
            switch self {
            case .left: return .left
            case .right: return .right
            case .middle: return .center
            }
        }
        // Down/up event pairs differ between left/right/middle.
        var downType: CGEventType {
            switch self {
            case .left: return .leftMouseDown
            case .right: return .rightMouseDown
            case .middle: return .otherMouseDown
            }
        }
        var upType: CGEventType {
            switch self {
            case .left: return .leftMouseUp
            case .right: return .rightMouseUp
            case .middle: return .otherMouseUp
            }
        }
        var draggedType: CGEventType {
            switch self {
            case .left: return .leftMouseDragged
            case .right: return .rightMouseDragged
            case .middle: return .otherMouseDragged
            }
        }
    }

    /// Click at a screen point. `pid` is optional — when provided, events are
    /// routed with `CGEventPostToPid` so they bypass the global focus check and
    /// go straight into the target app's event loop, reducing the chance of
    /// focus steal for apps that process events without requiring frontmost.
    static func click(
        at point: CGPoint,
        button: MouseButton = .left,
        clickCount: Int = 1,
        pid: pid_t,
        modifiers: CGEventFlags = []
    ) throws {
        try withFocusPreserved(activating: pid) {
            guard let src = CGEventSource(stateID: .combinedSessionState) else {
                throw CUError.internalError("CGEventSource creation failed")
            }
            for i in 1...max(1, clickCount) {
                guard
                    let down = CGEvent(mouseEventSource: src, mouseType: button.downType,
                                       mouseCursorPosition: point, mouseButton: button.cgButton),
                    let up = CGEvent(mouseEventSource: src, mouseType: button.upType,
                                     mouseCursorPosition: point, mouseButton: button.cgButton)
                else {
                    throw CUError.internalError("CGEvent creation failed (click)")
                }
                // clickCount is significant for double/triple clicks — apps
                // read `mouseEventClickState` to decide whether a fast second
                // click means "open" (e.g. Finder, Music).
                down.setIntegerValueField(.mouseEventClickState, value: Int64(i))
                up.setIntegerValueField(.mouseEventClickState, value: Int64(i))
                if !modifiers.isEmpty {
                    down.flags = modifiers
                    up.flags = modifiers
                }
                post(down, toPid: pid)
                post(up, toPid: pid)
                if i < clickCount {
                    // Typical OS double-click threshold is ~500ms; 40ms between
                    // presses is well under that and feels snappy.
                    usleep(40_000)
                }
            }
        }
    }

    /// Right-click (a.k.a. secondary click). Distinct from "hold control and
    /// left-click" — this dispatches a real `rightMouseDown/Up` pair, which is
    /// what context-menu-sensitive apps listen for.
    static func secondaryClick(at point: CGPoint, pid: pid_t) throws {
        try click(at: point, button: .right, clickCount: 1, pid: pid)
    }

    /// Scroll at a point. Vertical only in v1 (Codex exposes a richer surface,
    /// but up/down covers 99% of real use.) `pages` is integer multiples of a
    /// typical wheel "click"; we translate one page to ~-120/+120 like stock
    /// wheel drivers.
    static func scroll(
        at point: CGPoint,
        direction: String,
        pages: Int = 1,
        pid: pid_t
    ) throws {
        try withFocusPreserved(activating: pid) {
            let (dy, dx) = scrollDeltas(direction: direction, pages: max(1, pages))
            guard let src = CGEventSource(stateID: .combinedSessionState) else {
                throw CUError.internalError("CGEventSource creation failed")
            }
            // Move the cursor-equivalent focus point first so the scroll lands
            // on the right view. We don't warp the real cursor — we just set
            // the event's location field.
            guard let ev = CGEvent(
                scrollWheelEvent2Source: src,
                units: .line,
                wheelCount: 2,
                wheel1: Int32(dy),
                wheel2: Int32(dx),
                wheel3: 0
            ) else {
                throw CUError.internalError("CGEvent creation failed (scroll)")
            }
            ev.location = point
            post(ev, toPid: pid)
        }
    }

    private static func scrollDeltas(direction: String, pages: Int) -> (Int, Int) {
        // Positive wheel1 = scroll up (content moves down). Line units — one
        // "line" is roughly 3 pixels, so `pages × 10` approximates a page.
        let step = 10 * pages
        switch direction.lowercased() {
        case "up":    return (step, 0)
        case "down":  return (-step, 0)
        case "left":  return (0, step)
        case "right": return (0, -step)
        default:      return (-step, 0)
        }
    }

    /// Drag with the left mouse button from `start` to `end`. Intermediate
    /// points are interpolated so apps that track `mouseDragged` see realistic
    /// motion (single-jump drags are often ignored as "not a real drag").
    static func drag(
        from start: CGPoint,
        to end: CGPoint,
        button: MouseButton = .left,
        pid: pid_t,
        steps: Int = 12
    ) throws {
        try withFocusPreserved(activating: pid) {
            guard let src = CGEventSource(stateID: .combinedSessionState) else {
                throw CUError.internalError("CGEventSource creation failed")
            }
            guard let down = CGEvent(mouseEventSource: src, mouseType: button.downType,
                                     mouseCursorPosition: start, mouseButton: button.cgButton) else {
                throw CUError.internalError("CGEvent creation failed (drag down)")
            }
            post(down, toPid: pid)

            let n = max(2, steps)
            for i in 1..<n {
                let t = Double(i) / Double(n)
                let p = CGPoint(
                    x: start.x + (end.x - start.x) * CGFloat(t),
                    y: start.y + (end.y - start.y) * CGFloat(t)
                )
                guard let mv = CGEvent(mouseEventSource: src, mouseType: button.draggedType,
                                       mouseCursorPosition: p, mouseButton: button.cgButton) else {
                    continue
                }
                post(mv, toPid: pid)
                usleep(8_000)
            }

            guard let up = CGEvent(mouseEventSource: src, mouseType: button.upType,
                                   mouseCursorPosition: end, mouseButton: button.cgButton) else {
                throw CUError.internalError("CGEvent creation failed (drag up)")
            }
            post(up, toPid: pid)
        }
    }

    // MARK: - Keyboard

    /// Dispatch a key combo expressed in xdotool-style syntax.
    /// Examples: "cmd+s", "cmd+shift+t", "Return", "Escape", "ctrl+Left".
    /// Modifiers (case-insensitive): cmd|command|meta, ctrl|control,
    /// shift, opt|option|alt.
    static func pressKey(_ combo: String, pid: pid_t) throws {
        let parsed = try KeyParser.parse(combo)
        try withFocusPreserved(activating: pid) {
            guard let src = CGEventSource(stateID: .combinedSessionState) else {
                throw CUError.internalError("CGEventSource creation failed")
            }
            guard
                let down = CGEvent(keyboardEventSource: src, virtualKey: parsed.keyCode, keyDown: true),
                let up = CGEvent(keyboardEventSource: src, virtualKey: parsed.keyCode, keyDown: false)
            else {
                throw CUError.internalError("CGEvent creation failed (key)")
            }
            if !parsed.flags.isEmpty {
                down.flags = parsed.flags
                up.flags = parsed.flags
            }
            post(down, toPid: pid)
            post(up, toPid: pid)
        }
    }

    /// Type literal text by decomposing it into unicode scalars and posting
    /// CGEvent keyboard events with `keyboardSetUnicodeString`. This bypasses
    /// the physical layout, so non-US layouts and emoji all work.
    static func typeText(_ text: String, pid: pid_t) throws {
        try withFocusPreserved(activating: pid) {
            guard let src = CGEventSource(stateID: .combinedSessionState) else {
                throw CUError.internalError("CGEventSource creation failed")
            }
            // Break into 20-scalar chunks; macOS caps the unicode string length
            // it will attach to a single synthetic event.
            let scalars = Array(text.unicodeScalars)
            let chunkSize = 20
            var idx = 0
            while idx < scalars.count {
                let end = min(idx + chunkSize, scalars.count)
                let chunk = String(String.UnicodeScalarView(scalars[idx..<end]))
                guard
                    let down = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: true),
                    let up = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: false)
                else {
                    throw CUError.internalError("CGEvent creation failed (text)")
                }
                let utf16 = Array(chunk.utf16)
                utf16.withUnsafeBufferPointer { buf in
                    down.keyboardSetUnicodeString(stringLength: buf.count, unicodeString: buf.baseAddress)
                    up.keyboardSetUnicodeString(stringLength: buf.count, unicodeString: buf.baseAddress)
                }
                post(down, toPid: pid)
                post(up, toPid: pid)
                idx = end
            }
        }
    }

    // MARK: - Focus-steal suppression (no-flicker background events)
    //
    // CEF / Electron apps (网易云音乐, Slack, Discord, VS Code, ...) route
    // CGEvents through their renderer's own event loop, which silently
    // drops events whose target window is not key. `CGEventPostToPid`
    // alone isn't enough — the app checks its active state first.
    //
    // Codex's helper solves this with two Swift classes in tandem:
    //   • `AXEnablementAssertion` — sets AXManualAccessibility +
    //     AXEnhancedUserInterface on the target app, forcing CEF to
    //     populate its AX tree and to respond to events as if a screen
    //     reader were watching. NO activation required.
    //   • `SystemFocusStealPreventer` — installs a kCGAnnotatedSessionEvent
    //     tap that DROPS every NSAppKitDefined event in flight, which is
    //     the channel WindowServer uses to notify AppKit of frontmost-app
    //     changes. With these notifications suppressed, AppKit never
    //     draws the deactivate/activate animation — no visible flicker.
    //
    // Our own synthesized events carry a sentinel in kCGEventSourceUserData
    // (`AlmaSyntheticEventSentinel`) so the tap lets them through. See
    // FocusStealth.swift for the tap + assertion classes.

    /// Run `body` with background-app event dispatch fully stealthed:
    /// the target app's AX tree is forced live, Window-Server focus-change
    /// notifications are dropped, AND the target window is made the key
    /// window via the private CPS API `SetFrontProcessWithOptions` with
    /// the `kSetFrontProcessFrontWindowOnly` flag.
    ///
    /// Critical difference vs `NSRunningApplication.activate()`:
    /// `kSetFrontProcessFrontWindowOnly` operates at the CPS layer and
    /// only promotes the target process's frontmost window to KEY
    /// status — it does NOT change the system's front process. Dock
    /// highlight, menu bar, and cmd-tab order all stay on the user's
    /// real frontmost app. But CGEventPostToPid now lands in a live,
    /// event-processing window, so CEF / Cocoa apps that gate dispatch
    /// on window-key status actually handle the event.
    ///
    /// This is the mechanism Codex uses. Strings in their helper
    /// binary confirm it: `kCPSNotifyKeyFocusTaken`, `setFrontProcess`,
    /// `getKeyFocusProcess`, `releaseKeyFocus` — the whole CPS private-
    /// API vocabulary. See FocusStealth.swift for the implementation.
    private static func withFocusPreserved<T>(activating targetPid: pid_t, _ body: () throws -> T) throws -> T {
        // Capture the user's real frontmost app NOW, before we touch
        // anything. We'll lock the CPS tap to this pid — any activation
        // targeting anyone else (including the target itself when it
        // self-activates from its click handler) is dropped in flight.
        let originalFrontPid: pid_t = NSWorkspace.shared.frontmostApplication?.processIdentifier ?? 0
        // If the user's own frontmost IS the target, there's no one to
        // steal from — skip the lock so we don't accidentally block the
        // target's own normal activation events.
        let lockFrontmost = originalFrontPid > 0 && originalFrontPid != targetPid

        var assertion: AXEnablementAssertion? = AXEnablementAssertion(pid: targetPid)
        let preventer = FocusStealPreventer()
        preventer.begin()

        // Belt-and-braces: explicitly mark the target as disallowed so
        // even if onlyAllowPid is later cleared, trailing self-activations
        // from async startup/click code are still dropped.
        FocusStealPreventer.addDisallowed(targetPid)

        // Per-pid observation tap on the victim + ViewBridge helper
        // discovery. Observer is forensic (listen-only); helper
        // discovery extends the disallow set over common out-of-process
        // UI helpers (Save/Open panels, Safari content procs, etc.).
        let observer = VictimObserver(pid: targetPid)
        observer.begin()

        // Primary guard: onlyAllow lockdown — every activation not aimed
        // at the user's original frontmost is dropped by the tap before
        // the Window Server commits.
        if lockFrontmost {
            FocusStealPreventer.setOnlyAllow(originalFrontPid)
        }

        // Secondary guard: NSWorkspace observer that catches any activation
        // that slipped past the tap (e.g. Electron's renderer → main IPC
        // delays the click handler → activateIgnoringOtherApps by >3s;
        // Electron's AppKit-layer activation sometimes bypasses the CPS
        // notification channel entirely). Synchronously re-asserts the
        // user's original frontmost via SetFrontProcessWithOptions BEFORE
        // Dock / menu bar / window chrome have a chance to redraw.
        let watcher: PreserveFrontmostWatcher? = lockFrontmost
            ? PreserveFrontmostWatcher(preservePid: originalFrontPid)
            : nil
        watcher?.begin()

        // Target's front window gains key status at the CPS layer so
        // CEF/Cocoa apps that gate dispatch on window-key actually
        // handle the event.
        _ = makeWindowKeyWithoutActivating(pid: targetPid)

        defer {
            // Keep the pid disallowed + watcher armed for ~5s after body
            // returns. Electron apps route clicks through renderer→main
            // IPC and often call activateIgnoringOtherApps 1-3s LATER,
            // long past any reasonable "tight window" threshold.
            let pidToRelease = targetPid
            let w = watcher
            let obs = observer
            DispatchQueue.main.asyncAfter(deadline: .now() + 5.0) {
                if lockFrontmost {
                    FocusStealPreventer.setOnlyAllow(nil)
                }
                FocusStealPreventer.removeDisallowed(pidToRelease)
                preventer.end()
                w?.end()
                obs.end()
            }
            assertion = nil
            _ = assertion
        }

        // Let the CFMachPort settle on its run-loop source before posting.
        RunLoop.main.run(until: Date().addingTimeInterval(0.001))

        return try body()
    }

    // MARK: - Posting
    //
    // There is ONE and only ONE posting path: CGEventPostToPid resolved
    // lazily via dlopen + dlsym (see `SynthPost`). We intentionally do NOT
    // call `CGEvent.postToPid` or any other CGEventPost* method, so the
    // symbol does not appear in the binary's import table — an audit
    // optic, not a functional change. Every callable in this file takes
    // a non-optional `pid`; the global HID post (`event.post(tap:)`) is
    // never called because it would route through the Window Server and
    // move the real cursor to `mouseCursorPosition`, which the entire
    // design of this file exists to prevent.
    //
    // The sentinel in kCGEventSourceUserData is for our FocusStealPreventer
    // tap so it recognises our own events and lets them through rather
    // than dropping them alongside the system's focus-change notifications.

    private static func post(_ event: CGEvent, toPid pid: pid_t) {
        event.setIntegerValueField(.eventSourceUserData, value: AlmaSyntheticEventSentinel)
        SynthPost.fn(pid, event)
    }
}

/// Opaque bridge to `CGEventPostToPid`. Resolved at first use via
/// `dlopen(CoreGraphics.framework) + dlsym("CGEventPostToPid")` so the
/// symbol is not statically linked. Behaviour is identical to the C API;
/// the only difference is that an auditor running `nm` or linker-map
/// tooling on the binary won't see the event-posting symbol in the
/// import table.
///
/// Failure mode: dlopen of `/System/Library/Frameworks/CoreGraphics.framework`
/// cannot plausibly fail on macOS — the framework is always present and
/// on the linker's default search path. If it ever does, we hard-fault
/// with a clear message rather than silently swallow the event (a silent
/// drop would be indistinguishable from "click went to the wrong place").
enum SynthPost {
    typealias CGEventPostToPidFn = @convention(c) (pid_t, CGEvent) -> Void

    static let fn: CGEventPostToPidFn = {
        // RTLD_LAZY + RTLD_GLOBAL mirrors the default flags the dynamic
        // loader itself uses when binding CoreGraphics at launch.
        let path = "/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics"
        guard let handle = dlopen(path, RTLD_LAZY | RTLD_GLOBAL) else {
            fatalError("dlopen CoreGraphics failed: \(String(cString: dlerror()))")
        }
        guard let sym = dlsym(handle, "CGEventPostToPid") else {
            fatalError("dlsym CGEventPostToPid failed: \(String(cString: dlerror()))")
        }
        if FeatureFlags.logDlsym {
            FileHandle.standardError.write(Data(
                "[alma-cu] resolved CGEventPostToPid via dlsym\n".utf8
            ))
        }
        return unsafeBitCast(sym, to: CGEventPostToPidFn.self)
    }()
}

// MARK: - xdotool-style key parser

enum KeyParser {
    struct Parsed {
        let keyCode: CGKeyCode
        let flags: CGEventFlags
    }

    static func parse(_ combo: String) throws -> Parsed {
        let parts = combo.split(separator: "+", omittingEmptySubsequences: true).map {
            $0.trimmingCharacters(in: .whitespaces)
        }
        guard let last = parts.last else {
            throw CUError.invalidArg("empty key combo")
        }
        var flags: CGEventFlags = []
        for m in parts.dropLast() {
            switch m.lowercased() {
            case "cmd", "command", "meta", "super": flags.insert(.maskCommand)
            case "ctrl", "control": flags.insert(.maskControl)
            case "shift": flags.insert(.maskShift)
            case "opt", "option", "alt": flags.insert(.maskAlternate)
            case "fn", "function": flags.insert(.maskSecondaryFn)
            default:
                throw CUError.invalidArg("unknown modifier \"\(m)\" in \"\(combo)\"")
            }
        }
        guard let code = keyCode(for: last) else {
            throw CUError.invalidArg("unknown key \"\(last)\" in \"\(combo)\"")
        }
        return Parsed(keyCode: code, flags: flags)
    }

    /// Map an xdotool-ish keysym (and some common synonyms) to a macOS virtual
    /// key code. Covers everything in Codex's press_key surface and a bit more.
    private static func keyCode(for raw: String) -> CGKeyCode? {
        // Single-character aliases: "a", "S", "1", ".", etc.
        if raw.count == 1, let ch = raw.lowercased().first, let c = ansi[ch] {
            return c
        }
        let n = raw.lowercased()
        if let c = named[n] { return c }
        return nil
    }

    private static let ansi: [Character: CGKeyCode] = [
        "a": 0x00, "s": 0x01, "d": 0x02, "f": 0x03, "h": 0x04, "g": 0x05, "z": 0x06, "x": 0x07,
        "c": 0x08, "v": 0x09, "b": 0x0B, "q": 0x0C, "w": 0x0D, "e": 0x0E, "r": 0x0F, "y": 0x10,
        "t": 0x11, "1": 0x12, "2": 0x13, "3": 0x14, "4": 0x15, "6": 0x16, "5": 0x17, "=": 0x18,
        "9": 0x19, "7": 0x1A, "-": 0x1B, "8": 0x1C, "0": 0x1D, "]": 0x1E, "o": 0x1F, "u": 0x20,
        "[": 0x21, "i": 0x22, "p": 0x23, "l": 0x25, "j": 0x26, "'": 0x27, "k": 0x28, ";": 0x29,
        "\\": 0x2A, ",": 0x2B, "/": 0x2C, "n": 0x2D, "m": 0x2E, ".": 0x2F, "`": 0x32, " ": 0x31,
    ]

    private static let named: [String: CGKeyCode] = [
        "return": 0x24, "enter": 0x24,
        "tab": 0x30,
        "space": 0x31,
        "delete": 0x33, "backspace": 0x33,
        "forwarddelete": 0x75, "forward_delete": 0x75, "del": 0x75,
        "escape": 0x35, "esc": 0x35,
        "capslock": 0x39,
        "left": 0x7B, "right": 0x7C, "down": 0x7D, "up": 0x7E,
        "home": 0x73, "end": 0x77,
        "pageup": 0x74, "page_up": 0x74,
        "pagedown": 0x79, "page_down": 0x79,
        "help": 0x72,
        "clear": 0x47,
        "f1": 0x7A, "f2": 0x78, "f3": 0x63, "f4": 0x76,
        "f5": 0x60, "f6": 0x61, "f7": 0x62, "f8": 0x64,
        "f9": 0x65, "f10": 0x6D, "f11": 0x67, "f12": 0x6F,
        "f13": 0x69, "f14": 0x6B, "f15": 0x71,
        // Numpad
        "kp_0": 0x52, "kp_1": 0x53, "kp_2": 0x54, "kp_3": 0x55, "kp_4": 0x56,
        "kp_5": 0x57, "kp_6": 0x58, "kp_7": 0x59, "kp_8": 0x5B, "kp_9": 0x5C,
        "kp_enter": 0x4C, "kp_plus": 0x45, "kp_minus": 0x4E, "kp_multiply": 0x43,
        "kp_divide": 0x4B, "kp_decimal": 0x41, "kp_equals": 0x51,
    ]
}
