// Hold to talk, as in WeChat: press and hold the composer's field, speak,
// let go and the words are sent. Slide up before letting go to throw the
// recording away. A quick tap is an ordinary tap on the field. VoiceOver
// gets the field's Dictate action instead, the review-first dictation pill
// (the words land in the field): holding is no gesture for a screen reader.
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
        /// Let go before the hold began: an ordinary tap.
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

/// The words of hold-to-talk, in Chinese when the phone is (the app has no
/// string catalog yet; these follow WeChat's wording).
enum HoldToTalkWords {
    static var zh: Bool { Locale.preferredLanguages.first?.hasPrefix("zh") == true }
    static var placeholder: String { zh ? "按住 说话" : "Hold to talk" }
    static var title: String { zh ? "我正在使用语音输入法" : "Using voice input" }
    static var release: String { zh ? "松手 发送" : "Release to send" }
    static var releaseToCancel: String { zh ? "松手 取消" : "Release to cancel" }
    static var cancel: String { zh ? "取消" : "Cancel" }
    static var starting: String { zh ? "正在准备…" : "Starting…" }
    static var listening: String { zh ? "正在听…" : "Listening…" }
    static var sending: String { zh ? "正在发送…" : "Sending…" }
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
                       tint: cancelArmed ? Theme.Text.destructive : Theme.accent)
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

/// Above the field while the finger is down, as in WeChat: what it is, the
/// words as they arrive, and what letting go will do — send, or (slid up)
/// cancel. It floats over the list and never over the field; the finger
/// stays on the field, so the card takes no touches.
struct HoldToTalkCard: View {
    let dictation: Dictation
    let cancelArmed: Bool
    let sending: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(HoldToTalkWords.title)
                .font(.footnote.weight(.medium))
                .foregroundStyle(Theme.Personal.muted)
            words
                .font(.message)
                .lineLimit(1...6)
                .truncationMode(.head)
                .frame(maxWidth: .infinity, minHeight: 24, alignment: .topLeading)
                .multilineTextAlignment(.leading)
            HStack {
                Text(sending ? HoldToTalkWords.sending : cancelArmed ? HoldToTalkWords.releaseToCancel : HoldToTalkWords.release)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(cancelArmed ? Theme.Text.destructive : Theme.Personal.ink)
                    .contentTransition(.opacity)
                Spacer(minLength: 12)
                if !sending {
                    Text(HoldToTalkWords.cancel)
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(cancelArmed ? Color.white : Theme.Personal.muted)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 6)
                        .background(Capsule().fill(cancelArmed ? Theme.Text.destructive : Theme.Personal.hairline))
                        .scaleEffect(cancelArmed ? 1.08 : 1)
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background {
            RoundedRectangle(cornerRadius: 22, style: .continuous)
                .fill(Theme.Personal.chip)
                .shadow(color: Theme.Personal.shadow, radius: 16, y: 6)
        }
        .overlay {
            RoundedRectangle(cornerRadius: 22, style: .continuous)
                .strokeBorder(cancelArmed ? Theme.Text.destructive : Theme.Personal.hairline, lineWidth: cancelArmed ? 1.5 : 1)
        }
        .animation(Motion.snappy, value: cancelArmed)
        .animation(.easeOut(duration: 0.15), value: dictation.transcript)
        .allowsHitTesting(false)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.updatesFrequently)
        .accessibilityIdentifier("holdToTalkCard")
    }

    @ViewBuilder private var words: some View {
        if case .failed(let message) = dictation.state {
            Text(message).foregroundStyle(Theme.Text.destructive)
        } else if dictation.transcript.isEmpty {
            Text(dictation.state == .starting ? HoldToTalkWords.starting : HoldToTalkWords.listening)
                .foregroundStyle(Theme.Personal.muted)
        } else {
            Text(dictation.transcript)
                .foregroundStyle(cancelArmed ? Theme.Personal.muted : Theme.Personal.ink)
        }
    }
}
