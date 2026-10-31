import AppKit
import Carbon
import CoreGraphics
import Foundation

/// Remote control driven by a HUMAN on the phone (`/ws/screen`).
///
/// This is the one place in the helper that posts through the global HID
/// tap and moves the real cursor — on purpose. `EventDispatch` exists to
/// let the *agent* act without touching the user's pointer or focus; here
/// the user *is* the one acting, from another device, so the pointer must
/// move, windows must come to front, and keystrokes must land wherever the
/// Mac's keyboard focus currently is — exactly like a physical mouse and
/// keyboard. Events still carry `AlmaSyntheticEventSentinel` so the
/// focus-steal tap lets them through.
///
/// Coordinates arrive as fractions (0…1) of the display's bounds so the
/// phone never needs to know the Mac's point size or backing scale.
enum RemoteControl {
    private static let lock = NSLock()
    private static var lastPoint = CGPoint.zero
    private static var heldButton: EventDispatch.MouseButton?
    private static var lastClickAt: TimeInterval = 0
    private static var lastClickPoint = CGPoint.zero
    private static var clickState = 1

    struct Display {
        let id: CGDirectDisplayID
        let bounds: CGRect
    }

    static func display(_ raw: Int?) -> Display {
        let id = raw.map { CGDirectDisplayID($0) } ?? CGMainDisplayID()
        return Display(id: id, bounds: CGDisplayBounds(id))
    }

    /// Map a fraction pair into global (CG, top-left origin) coordinates.
    static func point(fx: Double, fy: Double, on d: Display) -> CGPoint {
        let x = d.bounds.minX + min(max(fx, 0), 1) * d.bounds.width
        let y = d.bounds.minY + min(max(fy, 0), 1) * d.bounds.height
        return CGPoint(x: x, y: y)
    }

    // MARK: - Pointer

    enum PointerAction: String {
        case move, down, up, click, double, right, middle
    }

    static func pointer(_ action: PointerAction, at p: CGPoint, button: EventDispatch.MouseButton) throws {
        lock.lock(); defer { lock.unlock() }
        guard let src = CGEventSource(stateID: .combinedSessionState) else {
            throw CUError.internalError("CGEventSource creation failed")
        }
        switch action {
        case .move:
            try move(src, to: p)
        case .down:
            try move(src, to: p)
            try press(src, button, at: p, clicks: nextClickState(at: p))
            heldButton = button
        case .up:
            let b = heldButton ?? button
            try move(src, to: p)
            try release(src, b, at: p, clicks: clickState)
            heldButton = nil
        case .click:
            try move(src, to: p)
            let n = nextClickState(at: p)
            try press(src, button, at: p, clicks: n)
            try release(src, button, at: p, clicks: n)
        case .double:
            try move(src, to: p)
            try press(src, .left, at: p, clicks: 1)
            try release(src, .left, at: p, clicks: 1)
            usleep(30_000)
            try press(src, .left, at: p, clicks: 2)
            try release(src, .left, at: p, clicks: 2)
            clickState = 2
            lastClickAt = ProcessInfo.processInfo.systemUptime
            lastClickPoint = p
        case .right:
            try move(src, to: p)
            try press(src, .right, at: p, clicks: 1)
            try release(src, .right, at: p, clicks: 1)
        case .middle:
            try move(src, to: p)
            try press(src, .middle, at: p, clicks: 1)
            try release(src, .middle, at: p, clicks: 1)
        }
    }

    /// Consecutive clicks within the system double-click window and a few
    /// points of each other escalate clickState (1 → 2 → 3) the way a real
    /// mouse does, so a phone double-tap selects a word and triple selects a
    /// line.
    private static func nextClickState(at p: CGPoint) -> Int {
        let now = ProcessInfo.processInfo.systemUptime
        let within = now - lastClickAt < NSEvent.doubleClickInterval
            && abs(p.x - lastClickPoint.x) < 4 && abs(p.y - lastClickPoint.y) < 4
        clickState = within ? min(clickState + 1, 3) : 1
        lastClickAt = now
        lastClickPoint = p
        return clickState
    }

    private static func move(_ src: CGEventSource, to p: CGPoint) throws {
        let type: CGEventType
        if let held = heldButton {
            type = held.draggedType
        } else {
            type = .mouseMoved
        }
        guard let ev = CGEvent(mouseEventSource: src, mouseType: type, mouseCursorPosition: p,
                               mouseButton: (heldButton ?? .left).cgButton)
        else { throw CUError.internalError("CGEvent creation failed (move)") }
        if let held = heldButton {
            ev.setIntegerValueField(.mouseEventButtonNumber, value: Int64(held.fieldValue))
            ev.setIntegerValueField(.mouseEventClickState, value: Int64(clickState))
        }
        post(ev)
        lastPoint = p
    }

    private static func press(_ src: CGEventSource, _ b: EventDispatch.MouseButton, at p: CGPoint, clicks: Int) throws {
        guard let ev = CGEvent(mouseEventSource: src, mouseType: b.downType, mouseCursorPosition: p, mouseButton: b.cgButton)
        else { throw CUError.internalError("CGEvent creation failed (down)") }
        ev.setIntegerValueField(.mouseEventButtonNumber, value: Int64(b.fieldValue))
        ev.setIntegerValueField(.mouseEventClickState, value: Int64(clicks))
        post(ev)
    }

    private static func release(_ src: CGEventSource, _ b: EventDispatch.MouseButton, at p: CGPoint, clicks: Int) throws {
        guard let ev = CGEvent(mouseEventSource: src, mouseType: b.upType, mouseCursorPosition: p, mouseButton: b.cgButton)
        else { throw CUError.internalError("CGEvent creation failed (up)") }
        ev.setIntegerValueField(.mouseEventButtonNumber, value: Int64(b.fieldValue))
        ev.setIntegerValueField(.mouseEventClickState, value: Int64(clicks))
        post(ev)
    }

    // MARK: - Scroll

    /// `dx`/`dy` are in pixels, positive = content moves like a finger drag
    /// on the phone (natural scrolling): dragging up scrolls the page down.
    static func scroll(at p: CGPoint, dx: Double, dy: Double) throws {
        lock.lock(); defer { lock.unlock() }
        guard let src = CGEventSource(stateID: .combinedSessionState) else {
            throw CUError.internalError("CGEventSource creation failed")
        }
        if heldButton == nil, abs(p.x - lastPoint.x) > 1 || abs(p.y - lastPoint.y) > 1 {
            try move(src, to: p)
        }
        guard let ev = CGEvent(scrollWheelEvent2Source: src, units: .pixel, wheelCount: 2,
                               wheel1: Int32(dy.rounded()), wheel2: Int32(dx.rounded()), wheel3: 0)
        else { throw CUError.internalError("CGEvent creation failed (scroll)") }
        ev.location = p
        // Mark as a continuous (trackpad-style) gesture so apps apply
        // pixel-precise, non-accelerated scrolling.
        ev.setIntegerValueField(.scrollWheelEventIsContinuous, value: 1)
        post(ev)
    }

    // MARK: - Keyboard

    static func key(_ combo: String) throws {
        let parsed = try KeyParser.parse(combo)
        lock.lock(); defer { lock.unlock() }
        guard let src = CGEventSource(stateID: .combinedSessionState) else {
            throw CUError.internalError("CGEventSource creation failed")
        }
        guard
            let down = CGEvent(keyboardEventSource: src, virtualKey: parsed.keyCode, keyDown: true),
            let up = CGEvent(keyboardEventSource: src, virtualKey: parsed.keyCode, keyDown: false)
        else { throw CUError.internalError("CGEvent creation failed (key)") }
        if !parsed.flags.isEmpty {
            down.flags = parsed.flags
            up.flags = parsed.flags
        }
        post(down)
        post(up)
    }

    static func text(_ text: String) throws {
        guard !text.isEmpty else { return }
        lock.lock(); defer { lock.unlock() }
        guard let src = CGEventSource(stateID: .combinedSessionState) else {
            throw CUError.internalError("CGEventSource creation failed")
        }
        // Physical key presses through the current layout where possible —
        // shortcuts and IMEs see real keys. Characters the layout can't
        // produce (CJK from the phone keyboard, emoji) go as unicode
        // payload events, which every Cocoa text view accepts.
        if let presses = try? KeyboardLayoutTranslator.keyPresses(for: text) {
            for (press, character) in zip(presses, text) {
                guard
                    let down = CGEvent(keyboardEventSource: src, virtualKey: press.keyCode, keyDown: true),
                    let up = CGEvent(keyboardEventSource: src, virtualKey: press.keyCode, keyDown: false)
                else { throw CUError.internalError("CGEvent creation failed (text)") }
                if !press.flags.isEmpty {
                    down.flags = press.flags
                    up.flags = press.flags
                    // The event's characters were worked out when it was
                    // created, with no shift held, so "A" would still type
                    // "a" (Discord: ylorn). Carry the character itself.
                    let utf16 = Array(String(character).utf16)
                    utf16.withUnsafeBufferPointer { buf in
                        down.keyboardSetUnicodeString(stringLength: buf.count, unicodeString: buf.baseAddress)
                        up.keyboardSetUnicodeString(stringLength: buf.count, unicodeString: buf.baseAddress)
                    }
                }
                post(down)
                post(up)
                usleep(3_000)
            }
            return
        }
        let scalars = Array(text.unicodeScalars)
        var idx = 0
        while idx < scalars.count {
            let end = min(idx + 20, scalars.count)
            let chunk = String(String.UnicodeScalarView(scalars[idx..<end]))
            guard
                let down = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: true),
                let up = CGEvent(keyboardEventSource: src, virtualKey: 0, keyDown: false)
            else { throw CUError.internalError("CGEvent creation failed (unicode)") }
            let utf16 = Array(chunk.utf16)
            utf16.withUnsafeBufferPointer { buf in
                down.keyboardSetUnicodeString(stringLength: buf.count, unicodeString: buf.baseAddress)
                up.keyboardSetUnicodeString(stringLength: buf.count, unicodeString: buf.baseAddress)
            }
            post(down)
            post(up)
            idx = end
        }
    }

    // MARK: - Posting

    private static func post(_ event: CGEvent) {
        event.setIntegerValueField(.eventSourceUserData, value: AlmaSyntheticEventSentinel)
        event.post(tap: .cghidEventTap)
    }
}
