// Hold to talk, as in WeChat: press and hold the composer's microphone,
// speak, let go and the words are sent. Slide up before letting go to
// throw the recording away. A quick tap opens the review-first dictation
// pill instead (the words land in the field), which is also what VoiceOver
// gets: holding is no gesture for a screen reader.
//
// Recognition is the same `Dictation` the agent composer and the screen
// pages use (ScreenDictation.swift), with the engine from Settings → Voice
// Input.

import SwiftUI

enum HoldToTalk {
    /// Held this long, a press is a hold and the microphone opens; shorter
    /// is a tap.
    static let holdAfter: Duration = .milliseconds(250)
    /// A hold let go sooner than this, counted from the touch, was a slip.
    static let minimumHold: TimeInterval = 1
    /// How far up the finger slides before letting go cancels.
    static let cancelDistance: CGFloat = 60

    enum Outcome: Equatable {
        /// Let go before the hold began: open the dictation pill.
        case tap
        /// Held, but too briefly to be meant.
        case tooShort
        /// Let go in the cancel zone.
        case cancel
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

/// The microphone where Send would be. It owns the press: while the
/// finger is down this view must stay in the hierarchy, or the touch is
/// lost.
struct HoldToTalkButton: View {
    /// The hold has begun (the microphone is open or opening).
    let holding: Bool
    let cancelArmed: Bool
    let onTap: () -> Void
    let onHoldBegan: () -> Void
    let onMove: (_ cancelArmed: Bool) -> Void
    let onRelease: (_ outcome: HoldToTalk.Outcome) -> Void
    /// The system took the touch (an alert, the app leaving).
    let onInterrupted: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @GestureState private var pressing = false
    @State private var pressedAt: Date?
    @State private var holdTimer: Task<Void, Never>?
    @State private var began = false
    @State private var lastArmed = false

    var body: some View {
        Image(systemName: holding ? "mic.fill" : "mic")
            .font(.system(size: holding ? 16 : 18, weight: holding ? .semibold : .regular))
            .foregroundStyle(holding ? Theme.Personal.onPrimary : Theme.Personal.ink)
            .frame(width: 36, height: 36)
            .background {
                Circle()
                    .fill(cancelArmed ? Theme.Text.destructive : Theme.Personal.primary)
                    .opacity(holding ? 1 : 0)
            }
            .scaleEffect(holding && !reduceMotion ? 1.18 : 1)
            .animation(reduceMotion ? nil : Motion.snappy, value: holding)
            .animation(reduceMotion ? nil : Motion.snappy, value: cancelArmed)
            .contentShape(Circle())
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
            .accessibilityElement()
            .accessibilityLabel("Dictate")
            .accessibilityHint("Hold to talk and let go to send")
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { onTap() }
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

/// Inside the composer while the finger is down: the level, the words as
/// they arrive and how long it has been.
struct HoldToTalkStrip: View {
    let dictation: Dictation
    let startedAt: Date
    let cancelArmed: Bool
    let sending: Bool

    var body: some View {
        HStack(spacing: 10) {
            LevelMeter(level: dictation.level, active: dictation.state == .listening && !cancelArmed,
                       tint: cancelArmed ? Theme.Text.destructive : Theme.accent)
                .frame(width: 22, height: 18)
            Group {
                if case .failed(let message) = dictation.state {
                    Text(message).foregroundStyle(Theme.Text.destructive)
                } else if dictation.transcript.isEmpty {
                    // The hint above says what letting go will do.
                    Text(sending ? "Sending…" : dictation.state == .starting ? "Starting…" : "Listening…")
                        .foregroundStyle(cancelArmed ? Theme.Text.destructive : Theme.Personal.muted)
                } else {
                    Text(dictation.transcript)
                        .foregroundStyle(cancelArmed ? Theme.Text.destructive : Theme.Personal.ink)
                        .truncationMode(.head)
                }
            }
            .font(.message)
            .lineLimit(1)
            .frame(maxWidth: .infinity, alignment: .leading)
            if !sending {
                Text(timerInterval: startedAt...Date.distantFuture, countsDown: false)
                    .font(.footnote.monospacedDigit())
                    .foregroundStyle(Theme.Personal.muted)
                    .fixedSize()
            }
        }
        .padding(.leading, 12)
        .padding(.trailing, 4)
        .frame(minHeight: 36)
        .accessibilityElement(children: .combine)
    }
}
