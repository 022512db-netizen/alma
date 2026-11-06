// Hold to talk, as in WeChat: press and hold the composer's field, speak,
// let go and the words are sent. Slide up before letting go to throw the
// recording away. While still talking, the card above has Cancel and Edit,
// for a second finger: Edit stops and puts the words in the field to
// correct first. A quick tap is an ordinary tap on the field; a hold let go
// too soon was a slip and does nothing. VoiceOver
// gets the field's Dictate action instead, the review-first dictation pill
// (the words land in the field): holding is no gesture for a screen reader.
//
// Recognition is the same `Dictation` the agent composer and the screen
// pages use (ScreenDictation.swift), with the engine from Settings → Voice
// Input.

import SwiftUI
import UIKit

enum HoldToTalk {
    /// Held this long, a press is a hold and the microphone opens; shorter
    /// is a tap.
    static let holdAfter: Duration = .milliseconds(250)
    /// The same, on the focused field, where a press that moves first is
    /// the text's (selection, the loupe).
    static let focusedHoldAfter: TimeInterval = 0.3
    /// A hold let go sooner than this, counted from the touch, was a slip.
    static let minimumHold: TimeInterval = 0.5
    /// How far up the finger slides before letting go cancels.
    static let cancelDistance: CGFloat = 60

    enum Outcome: Equatable {
        /// Let go before the hold began: an ordinary tap.
        case tap
        /// Held, but too briefly to be meant: nothing happens.
        case tooShort
        /// Let go in the cancel zone.
        case cancel
        /// Let go: the words are sent.
        case send
    }

    static func inCancelZone(_ translation: CGSize) -> Bool {
        translation.height <= -cancelDistance
    }

    static func outcome(holding: Bool, heldFor: TimeInterval, translation: CGSize) -> Outcome {
        guard holding else { return .tap }
        if inCancelZone(translation) { return .cancel }
        if heldFor < minimumHold { return .tooShort }
        return .send
    }
}

/// The composer's field, as in WeChat: press and hold anywhere on it to
/// talk; a quick tap is a tap (it opens the keyboard). It lies over the
/// field transparently and owns the press: while the finger is down it must
/// stay in the hierarchy, even as the field turns into the strip, or the
/// touch is lost. Hidden from VoiceOver, which reaches dictation through the
/// field's own action.
struct HoldToTalkZone: View {
    let onTap: () -> Void
    let onHoldBegan: () -> Void
    let onMove: (_ cancelArmed: Bool) -> Void
    let onRelease: (_ outcome: HoldToTalk.Outcome) -> Void
    /// The system took the touch (an alert, the app leaving).
    let onInterrupted: () -> Void

    @GestureState private var pressing = false
    @State private var pressedAt: Date?
    @State private var holdTimer: Task<Void, Never>?
    @State private var began = false
    @State private var lastArmed = false

    var body: some View {
        Color.clear
            .contentShape(Rectangle())
            .gesture(press)
            .onChange(of: pressing) { _, down in
                guard !down else { return }
                // onEnded runs in the same update when the finger lifts; a
                // touch the system cancelled never reaches it.
                Task { @MainActor in
                    guard pressedAt != nil else { return }
                    reset()
                    onInterrupted()
                }
            }
            .accessibilityHidden(true)
    }

    private var press: some Gesture {
        DragGesture(minimumDistance: 0, coordinateSpace: .global)
            .updating($pressing) { _, state, _ in state = true }
            .onChanged { value in
                if pressedAt == nil {
                    pressedAt = Date()
                    holdTimer = Task { @MainActor in
                        try? await Task.sleep(for: HoldToTalk.holdAfter)
                        guard !Task.isCancelled, pressedAt != nil else { return }
                        began = true
                        onHoldBegan()
                    }
                    return
                }
                guard began else { return }
                let armed = HoldToTalk.inCancelZone(value.translation)
                if armed != lastArmed {
                    lastArmed = armed
                    onMove(armed)
                }
            }
            .onEnded { value in
                let held = pressedAt.map { Date().timeIntervalSince($0) } ?? 0
                let outcome = HoldToTalk.outcome(holding: began, heldFor: held, translation: value.translation)
                reset()
                onRelease(outcome)
            }
    }

    private func reset() {
        holdTimer?.cancel()
        holdTimer = nil
        pressedAt = nil
        began = false
        lastArmed = false
    }
}

/// The focused field's hold-to-talk. With the keyboard up the field owns
/// its touches (cursor, selection, the loupe), so nothing may lie over it:
/// instead a long press is watched from the window, for touches inside
/// this view's frame (put it behind the field), alongside the text view's
/// own gestures. Still for `HoldToTalk.focusedHoldAfter` and it is a hold;
/// moving first leaves the touch to the text (drag-select, the loupe).
struct FocusedFieldHold: UIViewRepresentable {
    var enabled: Bool
    let onBegan: () -> Void
    let onMove: (_ cancelArmed: Bool) -> Void
    let onEnded: (_ outcome: HoldToTalk.Outcome) -> Void
    let onCancelled: () -> Void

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

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var parent: FocusedFieldHold?
        weak var anchor: UIView?
        private var start = CGPoint.zero
        private var touchedAt = Date()
        private var armed = false

        lazy var recognizer: UILongPressGestureRecognizer = {
            let r = UILongPressGestureRecognizer(target: self, action: #selector(handle(_:)))
            r.minimumPressDuration = HoldToTalk.focusedHoldAfter
            r.allowableMovement = 10
            r.delaysTouchesBegan = false
            r.delaysTouchesEnded = false
            r.isEnabled = false
            r.delegate = self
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

        private func translation(_ r: UIGestureRecognizer) -> CGSize {
            let p = r.location(in: nil)
            return CGSize(width: p.x - start.x, height: p.y - start.y)
        }

        @objc private func handle(_ r: UILongPressGestureRecognizer) {
            switch r.state {
            case .began:
                start = r.location(in: nil)
                touchedAt = Date().addingTimeInterval(-HoldToTalk.focusedHoldAfter)
                armed = false
                parent?.onBegan()
            case .changed:
                let now = HoldToTalk.inCancelZone(translation(r))
                if now != armed {
                    armed = now
                    parent?.onMove(now)
                }
            case .ended:
                parent?.onEnded(HoldToTalk.outcome(holding: true, heldFor: Date().timeIntervalSince(touchedAt), translation: translation(r)))
            case .cancelled:
                parent?.onCancelled()
            default:
                break
            }
        }
    }
}

/// The words of hold-to-talk, in Chinese when the phone is (the app has no
/// string catalog yet; these follow WeChat's wording).
enum HoldToTalkWords {
    static var zh: Bool { Locale.preferredLanguages.first?.hasPrefix("zh") == true }
    static var placeholder: String { zh ? "按住 说话" : "Hold to talk" }
    static var release: String { zh ? "松开 发送" : "Release to send" }
    static var releaseToCancel: String { zh ? "松开 取消" : "Release to cancel" }
    static var cancel: String { zh ? "取消" : "Cancel" }
    static var edit: String { zh ? "编辑" : "Edit" }
    static var starting: String { zh ? "正在准备…" : "Starting…" }
    static var listening: String { zh ? "正在听…" : "Listening…" }
    static var sending: String { zh ? "正在识别…" : "Finishing…" }
}

/// In the field's place while the finger is down: the level and how long it
/// has been. The words are in the card above (`HoldToTalkCard`).
struct HoldToTalkStrip: View {
    let dictation: Dictation
    let startedAt: Date
    let cancelArmed: Bool
    let sending: Bool

    var body: some View {
        ZStack {
            LevelMeter(level: dictation.level, active: (dictation.state == .listening || dictation.state == .starting) && !cancelArmed && !sending,
                       tint: cancelArmed ? Theme.Personal.muted : Theme.accent)
                .frame(width: 22, height: 18)
            if !sending {
                Text(timerInterval: startedAt...Date.distantFuture, countsDown: false)
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Theme.Personal.muted)
                    .fixedSize()
                    .frame(maxWidth: .infinity, alignment: .trailing)
            }
        }
        .padding(.horizontal, 12)
        .frame(minHeight: 36)
        .accessibilityHidden(true)
    }
}

/// Above the field while the finger is down, as in WeChat: the composer
/// grows upward and this fills the new part — a line saying what letting
/// go will do (send, or cancel), Cancel and Edit, then the words as
/// they arrive. It has no glass, edge or
/// shadow of its own: the composer's glass runs up behind it
/// (ComposerView), so field and words read as one panel. The holding finger
/// stays on the field; only the two buttons take touches, from another
/// finger, while it holds.
struct HoldToTalkCard: View {
    let dictation: Dictation
    let cancelArmed: Bool
    let sending: Bool
    let onCancel: () -> Void
    let onEdit: () -> Void

    /// The words show their last three lines; older ones fade out at the top.
    private static let leading: CGFloat = 4
    @State private var wordsHeight: CGFloat = 0
    /// One line of the words' font, measured: the window is exactly three
    /// lines tall, so no line shows cut in half.
    @State private var lineHeight: CGFloat = 22
    private var window: CGFloat { lineHeight * 3 + Self.leading * 2 }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                HStack(spacing: 6) {
                    if showsDot {
                        ListeningDot(tint: cancelArmed ? Theme.Personal.muted : Theme.accent, breathing: !cancelArmed)
                            .transition(.opacity)
                    }
                    Text(status)
                        .foregroundStyle(cancelArmed ? Theme.Personal.ink : Theme.Personal.muted)
                        .contentTransition(.opacity)
                }
                .font(.caption2.weight(.medium))
                .tracking(0.6)
                .allowsHitTesting(false)
                Spacer(minLength: 0)
                if !sending {
                    HStack(spacing: 6) {
                        CardButton(title: HoldToTalkWords.cancel, id: "holdToTalkCancel", action: onCancel)
                        CardButton(title: HoldToTalkWords.edit, id: "holdToTalkEdit", action: onEdit)
                    }
                    .transition(.opacity)
                }
            }
            if let words {
                words
                    .font(.message)
                    .lineSpacing(Self.leading)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { wordsHeight = $0 }
                    .frame(height: min(max(wordsHeight, lineHeight), window), alignment: .bottom)
                    .clipped()
                    .mask {
                        if wordsHeight > window + 1 {
                            // The oldest of the three lines fades out.
                            LinearGradient(stops: [.init(color: .clear, location: 0), .init(color: .black, location: 0.5)],
                                           startPoint: .top, endPoint: .bottom)
                        } else {
                            Color.black
                        }
                    }
                    .transition(.opacity)
                    .allowsHitTesting(false)
            }
        }
        .background {
            Text("字").font(.message).hidden()
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { lineHeight = $0 }
        }
        .padding(.horizontal, 20)
        .padding(.top, 14)
        .padding(.bottom, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .bottom) {
            // The seam with the field below.
            Rectangle()
                .fill(Theme.Personal.hairline)
                .frame(height: 0.5)
                .padding(.horizontal, 14)
        }
        .animation(Motion.snappy, value: cancelArmed)
        .animation(.easeOut(duration: 0.15), value: dictation.transcript)
        .animation(Motion.snappy, value: sending)
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.updatesFrequently)
        .accessibilityIdentifier("holdToTalkCard")
    }

    /// The microphone is open: not finishing, not failed.
    private var showsDot: Bool {
        if sending { return false }
        if case .failed = dictation.state { return false }
        return true
    }

    private var status: String {
        if sending { return HoldToTalkWords.sending }
        if cancelArmed { return HoldToTalkWords.releaseToCancel }
        if dictation.state == .starting { return HoldToTalkWords.starting }
        return dictation.transcript.isEmpty ? HoldToTalkWords.listening : HoldToTalkWords.release
    }

    private var words: Text? {
        if case .failed(let message) = dictation.state {
            return Text(message).foregroundStyle(Theme.Text.destructive)
        }
        guard !dictation.transcript.isEmpty else { return nil }
        return Text(dictation.transcript)
            .foregroundStyle(cancelArmed ? Theme.Personal.muted : Theme.Personal.ink)
    }
}

/// Cancel or Edit in the card: a small capsule, pressed by a second finger
/// while the first holds the field. The card hangs above the composer's
/// band, outside its frame, where SwiftUI never sees a touch: the press is
/// taken from the window instead (`WindowTap`), which also gets it while
/// another finger is down.
private struct CardButton: View {
    let title: String
    let id: String
    let action: () -> Void

    var body: some View {
        Text(title)
            .font(.footnote.weight(.medium))
            .foregroundStyle(Theme.Personal.ink)
            .padding(.horizontal, 14)
            .frame(minHeight: 30)
            .background(Theme.Personal.ink.opacity(0.07), in: Capsule())
            .background { WindowTap(action: action) }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { action() }
            .accessibilityIdentifier(id)
    }
}

/// A tap on this view's frame, watched from the window, as
/// `FocusedFieldHold` watches the field: it fires whatever lies on top
/// there and whatever other touch is under way.
private struct WindowTap: UIViewRepresentable {
    let action: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> Anchor {
        let v = Anchor()
        v.isUserInteractionEnabled = false
        v.coordinator = context.coordinator
        context.coordinator.anchor = v
        return v
    }

    func updateUIView(_ v: Anchor, context: Context) {
        context.coordinator.action = action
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

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var action: (() -> Void)?
        weak var anchor: UIView?

        lazy var recognizer: UITapGestureRecognizer = {
            let r = UITapGestureRecognizer(target: self, action: #selector(fire))
            r.delegate = self
            return r
        }()

        func attach(to window: UIWindow?) {
            guard recognizer.view !== window else { return }
            recognizer.view?.removeGestureRecognizer(recognizer)
            window?.addGestureRecognizer(recognizer)
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            guard let anchor, anchor.window != nil else { return false }
            // A little beyond the capsule, for a finger that lands near it.
            return anchor.bounds.insetBy(dx: -4, dy: -8).contains(touch.location(in: anchor))
        }

        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { true }

        @objc private func fire() { action?() }
    }
}

/// The status line's one ornament: a 6pt dot that breathes while the
/// microphone is open. Still under Reduce Motion, and when told to rest.
private struct ListeningDot: View {
    let tint: Color
    let breathing: Bool
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var dim = false

    var body: some View {
        Circle()
            .fill(tint)
            .frame(width: 6, height: 6)
            .opacity(!reduceMotion && dim ? 0.35 : 1)
            .animation(breathing && !reduceMotion ? .easeInOut(duration: 1.1).repeatForever(autoreverses: true) : .default, value: dim)
            .onAppear { dim = breathing }
            // A new value in a plain animation is what stops the repeat.
            .onChange(of: breathing) { _, now in dim = now }
            .accessibilityHidden(true)
    }
}
