// Speak, and the words are typed on the Mac. Typing is the slow part of
// driving a desktop from a phone, so the keyboard bar and the full-screen
// page both carry a microphone: tap it, talk, watch the words appear in
// the pill, tap send (or the microphone again) and they land in whatever
// has focus on the Mac, through the same `text` input a typed message
// uses. The agent chat's composer takes the words the same way.
//
// The engines, picked in Settings → Voice Input (DictationEngine):
// Apple's, in the phone's own language (SpeechAnalyzer on iOS 26 and later,
// on the device with no model to ship, SFSpeechRecognizer before it);
// SenseVoice, streaming Paraformer and FireRedASR, run locally by
// sherpa-onnx once their models are downloaded (LocalASR.swift); and
// Doubao, Volcengine's streaming recognizer, with the reader's own keys
// (DoubaoASR.swift).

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
        /// Stopped listening; the engine is settling the last words.
        case finishing
        case failed(String)
    }

    private(set) var state: State = .idle
    /// The words so far, revised as recognition catches up.
    private(set) var transcript = ""
    /// Loudness of the last stretch of audio, 0…1, for the meter.
    private(set) var level: Double = 0

    var isActive: Bool { state == .starting || state == .listening || state == .finishing }
    /// The last start failed because the microphone (or speech
    /// recognition) is turned off for Alma in Settings.
    private(set) var accessDenied = false

    @ObservationIgnored private var pipe: (any DictationPipe)?
    /// Bumped by every start and cancel: a start that awaited the
    /// permission prompt while a hold was let go must not open the
    /// microphone afterwards.
    @ObservationIgnored private var attempt = 0
    @ObservationIgnored private var sample: Task<Void, Never>?

    // MARK: Lifecycle

    func start() async {
        guard !isActive else { return }
        stopSample()
        transcript = ""
        level = 0
        accessDenied = false
        state = .starting
        attempt &+= 1
        let mine = attempt
        let engine = DictationEngine.current
        let allowed = await Self.authorize(speech: engine == .apple)
        guard mine == attempt else { return }
        guard allowed else {
            accessDenied = true
            state = .failed(engine == .apple
                ? "Allow Alma to use the microphone and speech recognition in Settings."
                : "Allow Alma to use the microphone in Settings.")
            return
        }
        let pipe: any DictationPipe
        if let missing = engine.models.first(where: { !$0.isInstalled }) {
            state = .failed("Download the \(missing.title) model in Settings → Voice Input.")
            return
        }
        if engine == .senseVoice {
            pipe = OfflinePipe.senseVoice()
        } else if engine == .streaming {
            pipe = StreamingPipe()
        } else if engine == .fireRed {
            pipe = OfflinePipe.fireRed()
        } else if engine == .doubao {
            guard let keys = DoubaoKeys.load() else {
                state = .failed("Add your Doubao keys in Settings → Voice Input.")
                return
            }
            pipe = DoubaoPipe(keys: keys)
        } else if #available(iOS 26, *), SpeechTranscriber.isAvailable, let locale = await Self.analyzerLocale() {
            guard mine == attempt else { return }
            pipe = AnalyzerPipe(locale: locale)
        } else if let recognizer = Self.recognizer(), recognizer.isAvailable {
            pipe = AudioPipe(recognizer: recognizer)
        } else {
            state = .failed("Speech recognition isn't available right now.")
            return
        }
        self.pipe = pipe
        do {
            try await pipe.start(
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
            pipe.stop()
            if self.pipe === pipe {
                self.pipe = nil
                state = .failed(error.localizedDescription)
            }
            return
        }
        // start() may have been cancelled meanwhile.
        if self.pipe === pipe { state = .listening }
    }

    /// Stop listening and hand back what was heard, once the engine has
    /// settled the last words. Empty if dictation was cancelled meanwhile.
    func finish() async -> String {
        if state == .listening, let pipe {
            state = .finishing
            let settled = await pipe.finish()
            guard self.pipe === pipe, state == .finishing else { return "" }
            if let settled { transcript = settled }
        }
        let text = transcript.trimmingCharacters(in: .whitespacesAndNewlines)
        cancel()
        return text
    }

    func cancel() {
        attempt &+= 1
        stopSample()
        pipe?.stop()
        pipe = nil
        state = .idle
        transcript = ""
        level = 0
    }

    func dismissFailure() {
        if case .failed = state { state = .idle }
        accessDenied = false
    }

    // MARK: Setup

    /// Nonisolated on purpose: the TCC reply arrives on a background
    /// queue, and a closure created inside a main-actor method would be
    /// inferred main-actor and trip the executor check (crashed in 1.47).
    nonisolated private static func authorize(speech: Bool) async -> Bool {
        if speech {
            let allowed: Bool = await withCheckedContinuation { c in
                SFSpeechRecognizer.requestAuthorization { @Sendable status in
                    c.resume(returning: status == .authorized)
                }
            }
            guard allowed else { return false }
        }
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

    /// The phone's first language the on-device transcriber knows,
    /// otherwise English.
    @available(iOS 26, *)
    private static func analyzerLocale() async -> Locale? {
        let wanted = Locale.preferredLanguages.map(Locale.init(identifier:)) + [Locale.current]
        for l in wanted {
            if let match = await SpeechTranscriber.supportedLocale(equivalentTo: l) { return match }
        }
        return await SpeechTranscriber.supportedLocale(equivalentTo: Locale(identifier: "en-US"))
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

/// The microphone feeding a recognizer. Audio taps and recognition
/// callbacks arrive off the main actor, so pipes live outside it and
/// report through plain closures.
protocol DictationPipe: AnyObject, Sendable {
    func start(onText: @escaping @Sendable (String) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void,
               onError: @escaping @Sendable (String) -> Void) async throws
    /// Stop the microphone and return the final words, for engines that
    /// settle them only after the audio ends; nil keeps what was shown.
    /// `stop()` still follows.
    func finish() async -> String?
    func stop()
}

extension DictationPipe {
    func finish() async -> String? { nil }
}

/// Loudness for the meter, every few buffers: enough for a meter, not a flood.
struct LevelGauge {
    private var smoothed: Float = 0
    private var buffers = 0

    mutating func take(_ buffer: AVAudioPCMBuffer) -> Double? {
        buffers &+= 1
        guard buffers % 3 == 0, let data = buffer.floatChannelData?[0] else { return nil }
        let n = Int(buffer.frameLength)
        guard n > 0 else { return nil }
        var sum: Float = 0
        for i in 0..<n { sum += data[i] * data[i] }
        let rms = sqrt(sum / Float(n))
        // Speech sits around -40…-10 dBFS; map that onto 0…1.
        let db = 20 * log10(max(rms, 1e-6))
        let norm = min(1, max(0, (db + 45) / 35))
        smoothed = smoothed * 0.6 + norm * 0.4
        return Double(smoothed)
    }
}

private func startRecordingSession() throws {
    let session = AVAudioSession.sharedInstance()
    try session.setCategory(.record, mode: .measurement, options: [.duckOthers])
    try session.setActive(true, options: .notifyOthersOnDeactivation)
}

/// The microphone, converted to the format a recognizer takes, with the
/// meter's level on the side. Buffers arrive on the audio thread.
final class MicTap: @unchecked Sendable {
    private let engine = AVAudioEngine()
    private var gauge = LevelGauge()
    private var running = false

    func start(format: AVAudioFormat,
               onLevel: @escaping @Sendable (Double) -> Void,
               onBuffer: @escaping @Sendable (AVAudioPCMBuffer) -> Void) throws {
        try startRecordingSession()
        let mic = engine.inputNode
        let micFormat = mic.outputFormat(forBus: 0)
        guard micFormat.sampleRate > 0, micFormat.channelCount > 0,
              let converter = AVAudioConverter(from: micFormat, to: format) else {
            throw NSError(domain: "Dictation", code: 1, userInfo: [NSLocalizedDescriptionKey: "No microphone input."])
        }
        running = true
        mic.installTap(onBus: 0, bufferSize: 1024, format: micFormat) { [weak self] buffer, _ in
            guard let self, self.running else { return }
            if let level = self.gauge.take(buffer) { onLevel(level) }
            let ratio = format.sampleRate / micFormat.sampleRate
            let capacity = AVAudioFrameCount((Double(buffer.frameLength) * ratio).rounded(.up)) + 16
            guard let out = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: capacity) else { return }
            // The converter asks for input inside convert(), on this thread.
            nonisolated(unsafe) var fed = false
            nonisolated(unsafe) let source = buffer
            var error: NSError?
            converter.convert(to: out, error: &error) { _, status in
                if fed {
                    status.pointee = .noDataNow
                    return nil
                }
                fed = true
                status.pointee = .haveData
                return source
            }
            if error == nil, out.frameLength > 0 { onBuffer(out) }
        }
        engine.prepare()
        do {
            try engine.start()
        } catch {
            stop()
            throw error
        }
    }

    func stop() {
        guard running else { return }
        running = false
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }
}

/// iOS 26's on-device transcriber: words arrive while they are still being
/// revised, then settle.
@available(iOS 26, *)
private final class AnalyzerPipe: DictationPipe, @unchecked Sendable {
    private let locale: Locale
    private let mic = MicTap()
    private var input: AsyncStream<AnalyzerInput>.Continuation?
    private var analyzer: SpeechAnalyzer?
    private var results: Task<Void, Never>?
    private var stopped = false

    init(locale: Locale) { self.locale = locale }

    func start(onText: @escaping @Sendable (String) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void,
               onError: @escaping @Sendable (String) -> Void) async throws {
        let transcriber = SpeechTranscriber(locale: locale, transcriptionOptions: [], reportingOptions: [.volatileResults, .fastResults], attributeOptions: [])
        // The language's model, once per phone; the system keeps it.
        if let install = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            try await install.downloadAndInstall()
        }
        guard !stopped else { return }
        guard let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [transcriber]) else {
            throw NSError(domain: "Dictation", code: 2, userInfo: [NSLocalizedDescriptionKey: "Speech recognition can't take this audio."])
        }
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        self.analyzer = analyzer
        let (stream, input) = AsyncStream<AnalyzerInput>.makeStream()
        self.input = input

        results = Task { [weak self] in
            var settled = AttributedString()
            do {
                for try await result in transcriber.results {
                    if result.isFinal {
                        settled += result.text
                        onText(String(settled.characters))
                    } else {
                        onText(String((settled + result.text).characters))
                    }
                }
            } catch {
                if self?.stopped == false { onError(error.localizedDescription) }
            }
        }

        try mic.start(format: format, onLevel: onLevel) { [weak self] buffer in
            self?.input?.yield(AnalyzerInput(buffer: buffer))
        }
        try await analyzer.start(inputSequence: stream)
    }

    func stop() {
        guard !stopped else { return }
        stopped = true
        mic.stop()
        input?.finish()
        input = nil
        results?.cancel()
        results = nil
        if let analyzer {
            Task { await analyzer.cancelAndFinishNow() }
        }
        analyzer = nil
    }
}

private final class AudioPipe: DictationPipe, @unchecked Sendable {
    private let recognizer: SFSpeechRecognizer
    private let engine = AVAudioEngine()
    private let request = SFSpeechAudioBufferRecognitionRequest()
    private var task: SFSpeechRecognitionTask?
    private var stopped = false
    private var gauge = LevelGauge()

    init(recognizer: SFSpeechRecognizer) { self.recognizer = recognizer }

    func start(onText: @escaping @Sendable (String) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void,
               onError: @escaping @Sendable (String) -> Void) async throws {
        try startRecordingSession()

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
            if let level = self.gauge.take(buffer) { onLevel(level) }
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
    /// What the round button does with the words: type them on the
    /// computer, or put them in a composer.
    var sendSymbol = "arrow.up"
    var sendLabel: LocalizedStringKey = "Type on the computer"
    /// Drawn inside a field that has its own background.
    var plain = false

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var canSend: Bool {
        dictation.state == .listening && !dictation.transcript.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }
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
                case .finishing:
                    Text(dictation.transcript.isEmpty ? "Finishing…" : dictation.transcript)
                        .foregroundStyle(fgDim)
                        .truncationMode(.head)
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
                Task {
                    let text = await dictation.finish()
                    guard !text.isEmpty else { return }
                    Haptics.impact(.light)
                    onSend(text)
                }
            } label: {
                ZStack {
                    if dictation.state == .finishing {
                        ProgressView()
                            .controlSize(.small)
                            .tint(prominent ? Color(white: 0.07) : .white)
                    } else {
                        Image(systemName: sendSymbol)
                            .font(.footnote.weight(.bold))
                            .foregroundStyle(prominent ? Color(white: 0.07) : .white)
                    }
                }
                .frame(width: 30, height: 30)
                .background(prominent ? Color.white : Theme.accent, in: Circle())
                .opacity(canSend || dictation.state == .finishing ? 1 : 0.35)
            }
            .buttonStyle(.pressable)
            .disabled(!canSend)
            .animation(Motion.snappy, value: canSend)
            .accessibilityLabel(sendLabel)
            .padding(.trailing, 4)
        }
        .frame(minHeight: 36)
        .padding(.vertical, 2)
        .background {
            if prominent || plain {
                Color.clear
            } else {
                Capsule().fill(Theme.Surface.composer)
            }
        }
    }
}

/// Four thin bars that rise with the voice.
struct LevelMeter: View {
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
