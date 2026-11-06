// Hold to talk, as in WeChat: press and hold the composer's field, speak,
// let go and the words land in the field, the keyboard up, to read over
// and correct before sending. Slide up before letting go to throw the
// recording away. A quick tap is an ordinary tap on the field. VoiceOver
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
    static let minimumHold: TimeInterval = 1
    /// How far up the finger slides before letting go cancels.
    static let cancelDistance: CGFloat = 60

    enum Outcome: Equatable {
        /// Let go before the hold began: an ordinary tap.
        case tap
        /// Held, but too briefly to be meant.
        case tooShort
        /// Let go in the cancel zone.
        case cancel
        /// Let go: the words go into the field to edit.
        case fill
    }

    static func inCancelZone(_ translation: CGSize) -> Bool {
        translation.height <= -cancelDistance
    }

    static func outcome(holding: Bool, heldFor: TimeInterval, translation: CGSize) -> Outcome {
        guard holding else { return .tap }
        if inCancelZone(translation) { return .cancel }
        if heldFor < minimumHold { return .tooShort }
        return .fill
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
    static var release: String { zh ? "松手 编辑" : "Release to edit" }
    static var releaseToCancel: String { zh ? "松手 取消" : "Release to cancel" }
    static var slideToCancel: String { zh ? "上滑 取消" : "Slide up to cancel" }
    static var starting: String { zh ? "正在准备…" : "Starting…" }
    static var listening: String { zh ? "正在听…" : "Listening…" }
    static var sending: String { zh ? "正在识别…" : "Finishing…" }
    static var tooShort: String { zh ? "说话时间太短" : "Hold longer to talk" }
    static var nothing: String { zh ? "没有听清" : "Didn't catch that" }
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
/// go will do (the words go into the field to edit), then the words as
/// they arrive. It has no glass, edge or
/// shadow of its own: the composer's glass runs up behind it
/// (ComposerView), so field and words read as one panel. The finger stays
/// on the field, so it takes no touches.
struct HoldToTalkCard: View {
    let dictation: Dictation
    let cancelArmed: Bool
    let sending: Bool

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
                Spacer(minLength: 0)
                if !sending && !cancelArmed {
                    Text(HoldToTalkWords.slideToCancel)
                        .foregroundStyle(Theme.Personal.muted)
                        .transition(.opacity)
                }
            }
            .font(.caption2.weight(.medium))
            .tracking(0.6)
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
        .allowsHitTesting(false)
        .accessibilityElement(children: .combine)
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
