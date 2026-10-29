// Speak, and the words are typed on the Mac. Typing is the slow part of
// driving a desktop from a phone, so the keyboard bar and the full-screen
// page both carry a microphone: tap it, talk, watch the words appear in
// the pill, tap send (or the microphone again) and they land in whatever
// has focus on the Mac, through the same `text` input a typed message
// uses. Recognition is Apple's (Speech framework), in the phone's own
// language, on the device when the language allows.

import AVFoundation
import Observation
import Speech
import SwiftUI

@MainActor @Observable
final class Dictation {
    enum State: Equatable {
        case idle
        case starting
        case listening
        case failed(String)
    }

    private(set) var state: State = .idle
    /// The words so far, revised as recognition catches up.
    private(set) var transcript = ""
    /// Loudness of the last stretch of audio, 0…1, for the meter.
    private(set) var level: Double = 0

    var isActive: Bool { state == .starting || state == .listening }

    @ObservationIgnored private var pipe: AudioPipe?
    @ObservationIgnored private var sample: Task<Void, Never>?

    // MARK: Lifecycle

    func start() async {
        guard !isActive else { return }
        stopSample()
        transcript = ""
        level = 0
        state = .starting
        guard await Self.authorize() else {
            state = .failed("Allow Alma to use the microphone and speech recognition in Settings.")
            return
        }
        guard let recognizer = Self.recognizer(), recognizer.isAvailable else {
            state = .failed("Speech recognition isn't available right now.")
            return
        }
        let pipe = AudioPipe(recognizer: recognizer)
        self.pipe = pipe
        do {
            try pipe.start(
                onText: { [weak self] text in Task { @MainActor in self?.transcript = text } },
                onLevel: { [weak self] level in Task { @MainActor in self?.level = level } },
                onError: { [weak self] message in
                    Task { @MainActor in
                        guard let self, self.pipe === pipe, self.isActive else { return }
                        self.pipe = nil
                        self.state = .failed(message)
                    }
                }
            )
        } catch {
            self.pipe = nil
            state = .failed(error.localizedDescription)
            return
        }
        // start() may have been cancelled meanwhile.
        if self.pipe === pipe { state = .listening }
    }

    /// Stop listening and hand back what was heard.
    func finish() -> String {
        let text = transcript.trimmingCharacters(in: .whitespacesAndNewlines)
        cancel()
        return text
    }

    func cancel() {
        stopSample()
        pipe?.stop()
        pipe = nil
        state = .idle
        transcript = ""
        level = 0
    }

    func dismissFailure() {
        if case .failed = state { state = .idle }
    }

    // MARK: Setup

    /// Nonisolated on purpose: the TCC reply arrives on a background
    /// queue, and a closure created inside a main-actor method would be
    /// inferred main-actor and trip the executor check (crashed in 1.47).
    nonisolated private static func authorize() async -> Bool {
        let speech: Bool = await withCheckedContinuation { c in
            SFSpeechRecognizer.requestAuthorization { @Sendable status in
                c.resume(returning: status == .authorized)
            }
        }
        guard speech else { return false }
        return await AVAudioApplication.requestRecordPermission()
    }

    /// The phone's language when Apple recognizes it, otherwise English.
    private static func recognizer() -> SFSpeechRecognizer? {
        let supported = SFSpeechRecognizer.supportedLocales()
        let wanted = Locale.preferredLanguages.map(Locale.init(identifier:)) + [Locale.current]
        for l in wanted {
            if let r = SFSpeechRecognizer(locale: l), supported.contains(where: { $0.identifier == l.identifier }) { return r }
            // "zh-Hans-CN" asks for "zh-CN"; match on language + region.
            if let match = supported.first(where: { $0.language.languageCode == l.language.languageCode && $0.region == l.region }),
               let r = SFSpeechRecognizer(locale: match) { return r }
        }
        return SFSpeechRecognizer(locale: Locale(identifier: "en-US"))
    }

    #if DEBUG
    /// A listening pill with words arriving, for screenshot runs on a
    /// simulator that has no microphone.
    func startSample(_ text: String = "帮我把这个页面的标题改成深色模式下也能看清") {
        cancel()
        state = .listening
        sample = Task { @MainActor [weak self] in
            var shown = 0
            var tick = 0
            while !Task.isCancelled {
                if shown < text.count, tick % 3 == 0 {
                    shown += 1
                    self?.transcript = String(text.prefix(shown))
                }
                self?.level = 0.25 + 0.6 * abs(sin(Double(tick) * 0.7)) * (shown < text.count ? 1 : 0.2)
                tick += 1
                try? await Task.sleep(for: .milliseconds(80))
            }
        }
    }
    #endif

    private func stopSample() {
        sample?.cancel()
        sample = nil
    }
}

// MARK: - Audio → recognizer

/// The microphone feeding a recognition request. Audio taps and
/// recognition callbacks arrive off the main actor, so this lives outside
/// it and reports through plain closures.
private final class AudioPipe: @unchecked Sendable {
    private let recognizer: SFSpeechRecognizer
    private let engine = AVAudioEngine()
    private let request = SFSpeechAudioBufferRecognitionRequest()
    private var task: SFSpeechRecognitionTask?
    private var stopped = false
    private var smoothed: Float = 0
    private var buffers = 0

    init(recognizer: SFSpeechRecognizer) { self.recognizer = recognizer }

    func start(onText: @escaping @Sendable (String) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void,
               onError: @escaping @Sendable (String) -> Void) throws {
        let session = AVAudioSession.sharedInstance()
        try session.setCategory(.record, mode: .measurement, options: [.duckOthers])
        try session.setActive(true, options: .notifyOthersOnDeactivation)

        request.shouldReportPartialResults = true
        request.addsPunctuation = true

        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        guard format.sampleRate > 0, format.channelCount > 0 else {
            throw NSError(domain: "Dictation", code: 1, userInfo: [NSLocalizedDescriptionKey: "No microphone input."])
        }
        input.installTap(onBus: 0, bufferSize: 1024, format: format) { [weak self] buffer, _ in
            guard let self, !self.stopped else { return }
            self.request.append(buffer)
            // Loudness every few buffers: enough for a meter, not a flood.
            self.buffers &+= 1
            guard self.buffers % 3 == 0, let data = buffer.floatChannelData?[0] else { return }
            let n = Int(buffer.frameLength)
            guard n > 0 else { return }
            var sum: Float = 0
            for i in 0..<n { sum += data[i] * data[i] }
            let rms = sqrt(sum / Float(n))
            // Speech sits around -40…-10 dBFS; map that onto 0…1.
            let db = 20 * log10(max(rms, 1e-6))
            let norm = min(1, max(0, (db + 45) / 35))
            self.smoothed = self.smoothed * 0.6 + norm * 0.4
            onLevel(Double(self.smoothed))
        }
        engine.prepare()
        try engine.start()

        task = recognizer.recognitionTask(with: request) { [weak self] result, error in
            guard let self, !self.stopped else { return }
            if let result { onText(result.bestTranscription.formattedString) }
            if let error {
                // Ending the audio ourselves also comes back as an error.
                let ns = error as NSError
                let cancelled = ns.domain == "kLSRErrorDomain" && ns.code == 301
                if !cancelled { onError(error.localizedDescription) }
            }
        }
    }

    func stop() {
        guard !stopped else { return }
        stopped = true
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        request.endAudio()
        task?.cancel()
        task = nil
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }
}

// MARK: - The pill

/// What the reader sees while dictating: a small level meter, the words
/// as they arrive, cancel and send. `prominent` puts it on dark chrome
/// (the full-screen page); otherwise it sits in the keyboard bar.
struct DictationPill: View {
    let dictation: Dictation
    let onSend: (String) -> Void
    var prominent = false

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var canSend: Bool { !dictation.transcript.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    private var fg: Color { prominent ? .white : Theme.Text.primary }
    private var fgDim: Color { prominent ? .white.opacity(0.55) : Theme.Text.secondary }

    var body: some View {
        HStack(spacing: 10) {
            LevelMeter(level: dictation.level, active: dictation.state == .listening, tint: prominent ? .white : Theme.accent)
                .frame(width: 22, height: 18)
                .padding(.leading, 12)

            Group {
                switch dictation.state {
                case .starting:
                    Text("Starting…").foregroundStyle(fgDim)
                case .failed(let message):
                    Text(message).foregroundStyle(Theme.Text.destructive)
                case .listening, .idle:
                    if dictation.transcript.isEmpty {
                        Text("Listening…").foregroundStyle(fgDim)
                    } else {
                        Text(dictation.transcript)
                            .foregroundStyle(fg)
                            .truncationMode(.head)
                    }
                }
            }
            .font(.subheadline)
            .lineLimit(1)
            .frame(maxWidth: .infinity, alignment: .leading)
            .animation(reduceMotion ? nil : Motion.snappy, value: dictation.transcript.isEmpty)

            Button {
                Haptics.selection()
                dictation.cancel()
            } label: {
                Image(systemName: "xmark")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(fgDim)
                    .frame(width: 30, height: 30)
                    .contentShape(Circle())
            }
            .buttonStyle(.pressable)
            .accessibilityLabel("Cancel dictation")

            Button {
                let text = dictation.finish()
                guard !text.isEmpty else { return }
                Haptics.impact(.light)
                onSend(text)
            } label: {
                Image(systemName: "arrow.up")
                    .font(.footnote.weight(.bold))
                    .foregroundStyle(prominent ? Color(white: 0.07) : .white)
                    .frame(width: 30, height: 30)
                    .background(prominent ? Color.white : Theme.accent, in: Circle())
                    .opacity(canSend ? 1 : 0.35)
            }
            .buttonStyle(.pressable)
            .disabled(!canSend)
            .animation(Motion.snappy, value: canSend)
            .accessibilityLabel("Type on the computer")
            .padding(.trailing, 4)
        }
        .frame(minHeight: 36)
        .padding(.vertical, 2)
        .background {
            if prominent {
                Color.clear
            } else {
                Capsule().fill(Theme.Surface.composer)
            }
        }
    }
}

/// Four thin bars that rise with the voice.
private struct LevelMeter: View {
    let level: Double
    let active: Bool
    let tint: Color

    private static let weights: [Double] = [0.55, 1, 0.8, 0.4]

    var body: some View {
        HStack(alignment: .center, spacing: 3) {
            ForEach(0..<4, id: \.self) { i in
                Capsule()
                    .fill(tint)
                    .frame(width: 3, height: active ? 4 + 14 * min(1, level * Self.weights[i] + 0.1) : 4)
            }
        }
        .animation(.easeOut(duration: 0.12), value: level)
        .opacity(active ? 1 : 0.5)
        .accessibilityHidden(true)
    }
}
