import AppKit
import CoreGraphics
import Foundation

/// "Double modifier" hotkey detector — Alma's equivalent of Codex's
/// `bare-modifier-monitor` helper binary. Detects the user pressing the same
/// modifier key twice in quick succession OR pressing both sides
/// simultaneously (⌘⌘ / ⌥⌥ / ⇧⇧) and emits NDJSON events on the
/// `appshot.monitor` topic.
///
/// Why CGEventTap and not NSEvent.addGlobalMonitor:
///   - We need modifier presses while *any* app is frontmost, including
///     full-screen ones. CGEventTap on the session tap sees them all.
///   - It requires Accessibility permission — Alma already needs it for
///     the rest of Computer Use, so there's no incremental ask.
///
/// Side-of-modifier detection uses CGEvent's device-dependent flag bits
/// (kCGEventFlagMaskLeft*/Right*, the lower 16 bits of CGEventFlags). The
/// device-*independent* `.maskCommand` etc. only tells us "some command is
/// down", not which side; the lower bits do.
///
/// Hot-key variants supported: `DoubleCommand`, `DoubleOption`, `DoubleShift`
/// — same names Codex uses.
final class BareModifierMonitor {
    enum Hotkey: String {
        case doubleCommand = "DoubleCommand"
        case doubleOption  = "DoubleOption"
        case doubleShift   = "DoubleShift"
    }

    static let shared = BareModifierMonitor()

    /// 350ms — feels deliberate yet quick. Same ballpark as macOS's own
    /// "double-tap shift to lock caps" timing.
    private let doubleTapWindow: TimeInterval = 0.35

    /// Cooldown after firing "down" to avoid double-fires when the user
    /// holds the modifiers briefly. Codex uses ~600ms in practice.
    private let cooldown: TimeInterval = 0.5

    private var currentHotkey: Hotkey?
    private var eventTap: CFMachPort?
    private var runLoopSource: CFRunLoopSource?
    private var thread: Thread?

    // Per-side latches reconstructed from device-dependent flag bits.
    private var leftDown = false
    private var rightDown = false

    private var firstTapAt: Date?
    private var lastFireAt: Date?
    private let lock = NSLock()

    // Device-dependent CGEvent flag bits (lower 16 bits). Apple doesn't
    // expose these via the Swift `CGEventFlags` enum, but the raw bits are
    // stable across macOS releases — confirmed in WebKit, Chromium, Karabiner.
    private static let bitLeftShift:   UInt64 = 0x00000002
    private static let bitRightShift:  UInt64 = 0x00000004
    private static let bitLeftCmd:     UInt64 = 0x00000008
    private static let bitRightCmd:    UInt64 = 0x00000010
    private static let bitLeftOption:  UInt64 = 0x00000020
    private static let bitRightOption: UInt64 = 0x00000040

    func isSupported() -> Bool {
        // CGEventTap needs Accessibility trust. Caller decides whether to
        // prompt — we don't force the system dialog.
        return AXIsProcessTrusted()
    }

    func currentHotkeyName() -> String? {
        lock.lock(); defer { lock.unlock() }
        return currentHotkey?.rawValue
    }

    /// Start (or switch) the active hotkey. `nil` disables monitoring.
    /// Idempotent — calling with the same hotkey when the tap is already
    /// running is a no-op; switching tears down and rebuilds.
    @discardableResult
    func start(hotkey: Hotkey?) -> (started: Bool, error: String?) {
        lock.lock()
        let prev = currentHotkey
        lock.unlock()

        if prev == hotkey, eventTap != nil { return (true, nil) }

        stop()

        guard let hk = hotkey else { return (true, nil) }
        guard isSupported() else { return (false, "Accessibility permission not granted") }

        let mask: CGEventMask = (1 << CGEventType.flagsChanged.rawValue)
        let selfPtr = Unmanaged.passUnretained(self).toOpaque()
        guard let tap = CGEvent.tapCreate(
            tap: .cgSessionEventTap,
            place: .headInsertEventTap,
            options: .listenOnly,
            eventsOfInterest: mask,
            callback: { _, type, event, userInfo in
                guard let userInfo = userInfo else { return Unmanaged.passRetained(event) }
                let m = Unmanaged<BareModifierMonitor>.fromOpaque(userInfo).takeUnretainedValue()
                m.handle(type: type, flags: event.flags)
                return Unmanaged.passRetained(event)
            },
            userInfo: selfPtr
        ) else {
            return (false, "CGEvent.tapCreate returned nil — Accessibility not granted, or a higher-priority tap claimed the slot")
        }

        let source = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0)

        lock.lock()
        currentHotkey = hk
        eventTap = tap
        runLoopSource = source
        leftDown = false; rightDown = false
        firstTapAt = nil; lastFireAt = nil
        lock.unlock()

        let t = Thread {
            CFRunLoopAddSource(CFRunLoopGetCurrent(), source, .commonModes)
            CGEvent.tapEnable(tap: tap, enable: true)
            CFRunLoopRun()
        }
        t.name = "alma-appshot-monitor"
        thread = t
        t.start()

        AppshotEvents.shared.broadcast(topic: "appshot.monitor", payload: [
            "type": "ready",
            "hotkey": hk.rawValue,
        ])
        return (true, nil)
    }

    func stop() {
        lock.lock()
        let tap = eventTap
        let source = runLoopSource
        eventTap = nil
        runLoopSource = nil
        currentHotkey = nil
        leftDown = false; rightDown = false
        firstTapAt = nil; lastFireAt = nil
        lock.unlock()

        if let tap = tap {
            CGEvent.tapEnable(tap: tap, enable: false)
            if let source = source {
                CFRunLoopSourceInvalidate(source)
            }
        }
        thread = nil
    }

    // MARK: - Handler

    private func handle(type: CGEventType, flags: CGEventFlags) {
        guard type == .flagsChanged else { return }

        lock.lock()
        defer { lock.unlock() }

        guard let hk = currentHotkey else { return }

        let bits = flags.rawValue
        let (leftMask, rightMask): (UInt64, UInt64) = {
            switch hk {
            case .doubleCommand: return (Self.bitLeftCmd,    Self.bitRightCmd)
            case .doubleOption:  return (Self.bitLeftOption, Self.bitRightOption)
            case .doubleShift:   return (Self.bitLeftShift,  Self.bitRightShift)
            }
        }()

        let nowLeft  = (bits & leftMask) != 0
        let nowRight = (bits & rightMask) != 0

        // Detect transitions per side.
        let leftPressed  =  nowLeft  && !leftDown
        let rightPressed =  nowRight && !rightDown

        leftDown = nowLeft
        rightDown = nowRight

        // Abort if any *other* modifier is down — the user is in the middle
        // of a normal shortcut, not arming Appshot.
        let otherMask: UInt64 = {
            // Devise an "other modifier" mask = all six per-side bits we
            // care about, minus the hotkey's two. Hotkeys are mutually
            // exclusive (a Cmd press doesn't disqualify Shift hotkey).
            let all = Self.bitLeftCmd | Self.bitRightCmd
                    | Self.bitLeftOption | Self.bitRightOption
                    | Self.bitLeftShift | Self.bitRightShift
            return all & ~(leftMask | rightMask)
        }()
        if (bits & otherMask) != 0 {
            firstTapAt = nil
            return
        }

        let now = Date()
        if let last = lastFireAt, now.timeIntervalSince(last) < cooldown {
            // Still cooling down from a previous fire; ignore until both
            // sides go back up.
            if !nowLeft && !nowRight { lastFireAt = nil }
            return
        }

        // Fire on first observation of *both* sides being down
        // simultaneously — covers Codex's documented "press both ⌘ keys"
        // behaviour.
        if nowLeft && nowRight {
            fire(hk)
            firstTapAt = nil
            return
        }

        // Fall-back: double-tap of either side within `doubleTapWindow`.
        if leftPressed || rightPressed {
            if let first = firstTapAt, now.timeIntervalSince(first) <= doubleTapWindow {
                fire(hk)
                firstTapAt = nil
            } else {
                firstTapAt = now
            }
        }

        // Expire stale arming window.
        if let first = firstTapAt, now.timeIntervalSince(first) > doubleTapWindow {
            firstTapAt = nil
        }
    }

    private func fire(_ hk: Hotkey) {
        lastFireAt = Date()
        // Hop off the CFRunLoop thread so subscribers can do whatever
        // (including grabbing locks the tap callback holds).
        DispatchQueue.global(qos: .userInitiated).async {
            AppshotEvents.shared.broadcast(topic: "appshot.monitor", payload: [
                "type": "down",
                "hotkey": hk.rawValue,
            ])
        }
    }
}
