// A shell's history for a message box, as on the desktop
// (desktop-native composer_history.go): a quick swipe up on the field
// brings back the last message sent, another the one before; a swipe down
// walks back towards the newest and then to the empty field. It only acts
// while the field is empty or still shows the message it brought back, so
// nothing being written is ever replaced. The Alma chat and the agents'
// chats keep one history each, across threads and panes.

import SwiftUI
import UIKit

@MainActor final class ComposerHistory {
    static let alma = ComposerHistory(key: "composer.history")
    static let herdr = ComposerHistory(key: "herdr.composer.history")

    static let limit = 200

    private let key: String
    private let defaults: UserDefaults
    private(set) var items: [String] // oldest first
    /// By field (a thread, a pane): the entry shown and its text.
    private var nav: [String: (pos: Int, shown: String)] = [:]

    init(key: String, defaults: UserDefaults = .standard) {
        self.key = key
        self.defaults = defaults
        items = defaults.stringArray(forKey: key) ?? []
    }

    /// Records a message that was sent.
    func add(_ text: String, box: String) {
        nav[box] = nil
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty, items.last != t else { return }
        items.append(t)
        if items.count > Self.limit { items.removeFirst(items.count - Self.limit) }
        defaults.set(items, forKey: key)
    }

    /// The text that replaces what the field holds, or nil when the swipe
    /// is not the history's.
    func step(box: String, older: Bool, text: String) -> String? {
        let browsing = nav[box].map { $0.shown == text } ?? false
        if !browsing { nav[box] = nil }
        if older {
            guard browsing || text.isEmpty, !items.isEmpty else { return nil }
            let pos = browsing ? nav[box]!.pos - 1 : items.count - 1
            guard pos >= 0 else { return nil } // the oldest: stay
            return show(box, pos)
        }
        guard browsing, let n = nav[box] else { return nil }
        if n.pos + 1 >= items.count {
            nav[box] = nil
            return ""
        }
        return show(box, n.pos + 1)
    }

    private func show(_ box: String, _ pos: Int) -> String {
        nav[box] = (pos, items[pos])
        return items[pos]
    }
}

/// Watches for a quick vertical swipe over the view behind the field. Like
/// `FocusedFieldHold` it watches from the window, alongside the field's own
/// gestures, and never takes the touch: the caret, selection, the loupe and
/// the hold to talk carry on as before. Only a flick counts: short from
/// touch to lift, mostly vertical, so a press that rests first (the loupe,
/// a drag-select) is left alone.
struct HistorySwipe: UIViewRepresentable {
    var enabled = true
    /// `older`: up, as ↑ on a keyboard.
    let onSwipe: (_ older: Bool) -> Void

    static let minDistance: CGFloat = 24
    static let maxDuration: TimeInterval = 0.5

    /// Up (true), down (false), or not a swipe.
    static func direction(translation t: CGSize, duration: TimeInterval) -> Bool? {
        guard duration <= maxDuration, abs(t.height) >= minDistance, abs(t.height) > abs(t.width) * 1.5 else { return nil }
        return t.height < 0
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> Anchor {
        let v = Anchor()
        v.isUserInteractionEnabled = false
        v.coordinator = context.coordinator
        context.coordinator.anchor = v
        return v
    }

    func updateUIView(_ v: Anchor, context: Context) {
        context.coordinator.parent = self
        context.coordinator.recognizer.isEnabled = enabled
    }

    static func dismantleUIView(_ v: Anchor, coordinator: Coordinator) {
        coordinator.recognizer.view?.removeGestureRecognizer(coordinator.recognizer)
    }

    final class Anchor: UIView {
        weak var coordinator: Coordinator?
        override func didMoveToWindow() {
            super.didMoveToWindow()
            coordinator?.attach(to: window)
        }
    }

    /// Follows one touch from down to up and never recognizes, so no other
    /// gesture waits on it or is cancelled by it.
    final class Watcher: UIGestureRecognizer {
        var onLift: ((_ translation: CGSize, _ duration: TimeInterval) -> Void)?
        private var from: CGPoint = .zero
        private var at: TimeInterval = 0
        private var tracking = false

        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
            guard !tracking, touches.count == 1, let t = touches.first else {
                tracking = false
                state = .failed
                return
            }
            tracking = true
            from = t.location(in: nil)
            at = t.timestamp
        }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) {
            if tracking, let t = touches.first {
                let p = t.location(in: nil)
                onLift?(CGSize(width: p.x - from.x, height: p.y - from.y), t.timestamp - at)
            }
            tracking = false
            state = .failed
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent) {
            tracking = false
            state = .failed
        }

        override func reset() {
            super.reset()
            tracking = false
        }

        override func canPrevent(_ other: UIGestureRecognizer) -> Bool { false }
        override func canBePrevented(by other: UIGestureRecognizer) -> Bool { false }
    }

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var parent: HistorySwipe?
        weak var anchor: UIView?

        lazy var recognizer: Watcher = {
            let r = Watcher()
            r.cancelsTouchesInView = false
            r.delaysTouchesBegan = false
            r.delaysTouchesEnded = false
            r.delegate = self
            r.onLift = { [weak self] t, duration in
                guard let older = HistorySwipe.direction(translation: t, duration: duration) else { return }
                self?.parent?.onSwipe(older)
            }
            return r
        }()

        func attach(to window: UIWindow?) {
            guard recognizer.view !== window else { return }
            recognizer.view?.removeGestureRecognizer(recognizer)
            window?.addGestureRecognizer(recognizer)
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            guard let anchor, anchor.window != nil, !anchor.isHidden else { return false }
            return anchor.bounds.contains(touch.location(in: anchor))
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }
    }
}
