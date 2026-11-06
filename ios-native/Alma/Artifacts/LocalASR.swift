// Speech recognition on the phone, by sherpa-onnx, with models the reader
// downloads once from Settings → Voice Input. Three engines:
//
// - SenseVoice-Small (240 MB): Chinese, English, Japanese, Korean and
//   Cantonese, with punctuation. It hears a whole stretch of audio at a
//   time rather than a stream, so while the reader talks the stretch so far
//   is decoded again every moment, and a long dictation is cut at a pause.
// - Streaming Paraformer (bilingual Chinese/English, 237 MB): a true
//   streaming model, so words appear as they are spoken, the way the Doubao
//   keyboard types. It writes no punctuation, so at each pause the finished
//   sentence goes through CT-Transformer (294 MB).
// - FireRedASR-AED-L (1.7 GB): the most accurate Mandarin model here, and
//   the slowest; it is decoded like SenseVoice, in shorter stretches, and
//   punctuated like Paraformer.
//
// No number-formatting rule (sherpa-onnx's itn_zh_number.fst): it turns
// 一下 into 1下 and 第一种 into 第1种, which reads worse than 二零二六.

import AVFoundation
import Foundation
import Observation
import SherpaOnnxC
import UIKit

// MARK: - The model files

/// One model's files on Hugging Face and where they live on the phone.
struct ASRModel: Sendable, Hashable, Identifiable {
    struct File: Sendable, Hashable {
        let name: String
        let size: Int64
    }

    let id: String
    let title: String
    let repo: String
    let folder: String
    /// Smallest first: a partial download is resumed file by file, and the
    /// big file arriving last means "done".
    let files: [File]

    var downloadSize: Int64 { files.reduce(0) { $0 + $1.size } }
    var directory: URL { URL.applicationSupportDirectory.appendingPathComponent(folder, isDirectory: true) }
    func path(_ name: String) -> String { directory.appendingPathComponent(name).path }
    var isInstalled: Bool { files.allSatisfy { FileManager.default.fileExists(atPath: path($0.name)) } }

    /// The July 2024 export: the September 2025 one drops punctuation and
    /// number formatting, and clips the first syllable.
    static let senseVoice = ASRModel(
        id: "senseVoice", title: "SenseVoice-Small",
        repo: "csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17",
        folder: "SenseVoice/int8-2024-07-17",
        files: [File(name: "tokens.txt", size: 315_894), File(name: "model.int8.onnx", size: 239_233_841)])

    static let paraformer = ASRModel(
        id: "paraformer", title: "Streaming Paraformer",
        repo: "csukuangfj/sherpa-onnx-streaming-paraformer-bilingual-zh-en",
        folder: "Paraformer/streaming-bilingual-zh-en-int8",
        files: [File(name: "tokens.txt", size: 75_756), File(name: "decoder.int8.onnx", size: 71_664_561),
                File(name: "encoder.int8.onnx", size: 165_462_184)])

    static let fireRed = ASRModel(
        id: "fireRed", title: "FireRedASR-AED-L",
        repo: "csukuangfj/sherpa-onnx-fire-red-asr-large-zh_en-2025-02-16",
        folder: "FireRedASR/large-zh_en-int8-2025-02-16",
        files: [File(name: "tokens.txt", size: 71_448), File(name: "decoder.int8.onnx", size: 445_469_383),
                File(name: "encoder.int8.onnx", size: 1_293_430_814)])

    static let punctuation = ASRModel(
        id: "punctuation", title: "CT-Transformer Punctuation",
        repo: "csukuangfj/sherpa-onnx-punct-ct-transformer-zh-en-vocab272727-2024-04-12",
        folder: "Punctuation/ct-transformer-zh-en-2024-04-12",
        files: [File(name: "model.onnx", size: 294_372_519)])
}

/// Downloads of the model files, and what each model's state is.
@MainActor @Observable
final class ASRDownloads {
    static let shared = ASRDownloads()

    enum Status: Equatable {
        case missing
        case downloading(Double)
        case ready
        case failed(String)
    }

    private var states: [String: Status] = [:]
    @ObservationIgnored private var tasks: [String: Task<Void, Never>] = [:]

    /// Hugging Face first, its mirror when that is out of reach.
    nonisolated private static let hosts = ["https://huggingface.co", "https://hf-mirror.com"]

    func status(_ model: ASRModel) -> Status {
        states[model.id] ?? (model.isInstalled ? .ready : .missing)
    }

    func start(_ model: ASRModel) {
        guard tasks[model.id] == nil, status(model) != .ready else { return }
        states[model.id] = .downloading(0)
        tasks[model.id] = Task { [weak self] in
            do {
                try FileManager.default.createDirectory(at: model.directory, withIntermediateDirectories: true)
                var dir = model.directory
                var values = URLResourceValues()
                values.isExcludedFromBackup = true
                try? dir.setResourceValues(values)
                let total = Double(max(model.downloadSize, 1))
                var done: Int64 = 0
                for file in model.files {
                    let destination = model.directory.appendingPathComponent(file.name)
                    if !FileManager.default.fileExists(atPath: destination.path) {
                        let before = done
                        try await Self.fetch(model.repo, file.name, to: destination) { fraction in
                            let overall = (Double(before) + fraction * Double(file.size)) / total
                            Task { @MainActor in
                                if case .downloading = self?.states[model.id] { self?.states[model.id] = .downloading(overall) }
                            }
                        }
                    }
                    done += file.size
                }
                self?.states[model.id] = .ready
            } catch is CancellationError {
                self?.states[model.id] = model.isInstalled ? .ready : .missing
            } catch {
                self?.states[model.id] = .failed(error.localizedDescription)
            }
            self?.tasks[model.id] = nil
        }
    }

    func cancel(_ model: ASRModel) {
        tasks[model.id]?.cancel()
    }

    func remove(_ model: ASRModel) {
        tasks[model.id]?.cancel()
        LocalRecognizers.unloadAll()
        try? FileManager.default.removeItem(at: model.directory)
        states[model.id] = .missing
    }

    nonisolated private static func fetch(_ repo: String, _ name: String, to destination: URL,
                                          progress: @escaping @Sendable (Double) -> Void) async throws {
        var lastError: Error?
        for host in hosts {
            try Task.checkCancellation()
            let url = URL(string: "\(host)/\(repo)/resolve/main/\(name)")!
            do {
                try await fetch(url, to: destination, progress: progress)
                return
            } catch is CancellationError {
                throw CancellationError()
            } catch {
                lastError = error
            }
        }
        throw lastError ?? URLError(.cannotLoadFromNetwork)
    }

    /// A download task rather than `URLSession.download(from:)`, for its
    /// progress; the file is moved into place inside the completion
    /// handler, before the system deletes it.
    nonisolated private static func fetch(_ url: URL, to destination: URL, progress: @escaping @Sendable (Double) -> Void) async throws {
        let box = TaskBox()
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
                let task = URLSession.shared.downloadTask(with: url) { file, response, error in
                    if let error {
                        c.resume(throwing: (error as? URLError)?.code == .cancelled ? CancellationError() : error)
                        return
                    }
                    guard let file, let http = response as? HTTPURLResponse, http.statusCode == 200 else {
                        c.resume(throwing: URLError(.badServerResponse))
                        return
                    }
                    do {
                        try? FileManager.default.removeItem(at: destination)
                        try FileManager.default.moveItem(at: file, to: destination)
                        c.resume()
                    } catch {
                        c.resume(throwing: error)
                    }
                }
                box.task = task
                box.watch = task.progress.observe(\.fractionCompleted) { p, _ in progress(p.fractionCompleted) }
                task.resume()
            }
        } onCancel: {
            box.task?.cancel()
        }
    }

    private final class TaskBox: @unchecked Sendable {
        var task: URLSessionDownloadTask?
        var watch: NSKeyValueObservation?
    }
}

// MARK: - Loaded models

/// Loaded models, shared by every dictation: loading one takes a second or
/// more and hundreds of MB, so it stays until memory runs short, a model is
/// removed, or another recognizer is loaded (only one at a time, beside the
/// punctuation model).
enum LocalRecognizers {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var cache: [String: AnyObject] = [:]
    nonisolated(unsafe) private static var memoryWatch: NSObjectProtocol?

    /// Slow on first use: call off the main thread.
    static func get<T: AnyObject>(_ model: ASRModel, recognizer: Bool = true, make: () -> T?) throws -> T {
        lock.lock()
        defer { lock.unlock() }
        if let hit = cache[model.id] as? T { return hit }
        if recognizer {
            cache = cache.filter { $0.key == ASRModel.punctuation.id }
        }
        guard let made = make() else {
            throw NSError(domain: "Dictation", code: 3, userInfo: [NSLocalizedDescriptionKey:
                "The \(model.title) model couldn't be loaded. Download it again in Settings → Voice Input."])
        }
        cache[model.id] = made
        if memoryWatch == nil {
            memoryWatch = NotificationCenter.default.addObserver(forName: UIApplication.didReceiveMemoryWarningNotification, object: nil, queue: nil) { _ in
                LocalRecognizers.unloadAll()
            }
        }
        return made
    }

    static func unloadAll() {
        lock.lock()
        cache = [:]
        lock.unlock()
    }
}

/// C strings for a sherpa-onnx config: the C side copies the config, so
/// they only need to live until the recognizer is made.
private final class CStrings {
    private var owned: [UnsafeMutablePointer<CChar>] = []
    func callAsFunction(_ s: String) -> UnsafePointer<CChar> {
        let p = strdup(s)!
        owned.append(p)
        return UnsafePointer(p)
    }
    deinit { owned.forEach { free($0) } }
}

/// A model that hears a whole stretch of audio at once.
final class OfflineASR: @unchecked Sendable {
    private let handle: OpaquePointer

    private init?(threads: Int32, _ configure: (inout SherpaOnnxOfflineRecognizerConfig, CStrings) -> Void) {
        let c = CStrings()
        var config = SherpaOnnxOfflineRecognizerConfig()
        config.feat_config.sample_rate = 16000
        config.feat_config.feature_dim = 80
        config.model_config.num_threads = threads
        config.model_config.provider = c("cpu")
        config.model_config.debug = 0
        config.decoding_method = c("greedy_search")
        configure(&config, c)
        guard let handle = SherpaOnnxCreateOfflineRecognizer(&config) else { return nil }
        self.handle = handle
    }

    static func senseVoice() throws -> OfflineASR {
        let m = ASRModel.senseVoice
        return try LocalRecognizers.get(m) {
            OfflineASR(threads: 2) { config, c in
                config.model_config.sense_voice.model = c(m.path("model.int8.onnx"))
                config.model_config.sense_voice.language = c("auto")
                config.model_config.sense_voice.use_itn = 1
                config.model_config.tokens = c(m.path("tokens.txt"))
            }
        }
    }

    static func fireRed() throws -> OfflineASR {
        let m = ASRModel.fireRed
        return try LocalRecognizers.get(m) {
            OfflineASR(threads: 4) { config, c in
                config.model_config.fire_red_asr.encoder = c(m.path("encoder.int8.onnx"))
                config.model_config.fire_red_asr.decoder = c(m.path("decoder.int8.onnx"))
                config.model_config.tokens = c(m.path("tokens.txt"))
            }
        }
    }

    deinit {
        SherpaOnnxDestroyOfflineRecognizer(handle)
    }

    /// FireRedASR writes English in capitals (昨天是 MONDAY TODAY IS…):
    /// lower-case an all-capital word unless it reads as an acronym (PR,
    /// E S, API), that is, up to three letters, not a common word, and not
    /// inside a run of words being lower-cased (THE DAY AFTER).
    static func lowercasingShouts(_ text: String) -> String {
        // Words and what lies between them, alternating, starting with a gap.
        var gaps = [""]
        var words: [String] = []
        for ch in text {
            if ch.isASCII, ch.isLetter {
                if words.count < gaps.count { words.append("") }
                words[words.count - 1].append(ch)
            } else {
                if gaps.count == words.count { gaps.append("") }
                gaps[gaps.count - 1].append(ch)
            }
        }
        let shouting = words.map { $0 == $0.uppercased() }
        var lower = words.indices.map { shouting[$0] && (words[$0].count >= 4 || commonShort.contains(words[$0])) }
        // Spread along a phrase: neighbours apart by spaces alone.
        var changed = true
        while changed {
            changed = false
            for i in words.indices where !lower[i] && shouting[i] {
                let joinedBefore = i > 0 && lower[i - 1] && gaps[i].allSatisfy { $0 == " " }
                let joinedAfter = i + 1 < words.count && lower[i + 1] && gaps[i + 1].allSatisfy { $0 == " " }
                if joinedBefore || joinedAfter {
                    lower[i] = true
                    changed = true
                }
            }
        }
        var out = ""
        for i in gaps.indices {
            out += gaps[i]
            if i < words.count { out += lower[i] ? words[i].lowercased() : words[i] }
        }
        return out
    }

    private static let commonShort: Set<String> = [
        "A", "I", "AN", "AM", "AS", "AT", "BE", "BY", "DO", "GO", "HE", "IF", "IN", "IS", "IT", "ME", "MY", "NO",
        "OF", "OK", "ON", "OR", "SO", "TO", "UP", "US", "WE", "AND", "ARE", "BUT", "CAN", "DID", "FOR", "GET",
        "HAS", "HOW", "ITS", "LET", "NOT", "NOW", "OUR", "OUT", "SEE", "SHE", "THE", "TOO", "TRY", "USE", "WAS",
        "WHO", "WHY", "YES", "YOU",
    ]

    /// 16 kHz mono samples in, words out.
    func transcribe(_ samples: [Float]) -> String {
        guard let stream = SherpaOnnxCreateOfflineStream(handle) else { return "" }
        defer { SherpaOnnxDestroyOfflineStream(stream) }
        samples.withUnsafeBufferPointer { buf in
            SherpaOnnxAcceptWaveformOffline(stream, 16000, buf.baseAddress, Int32(buf.count))
        }
        SherpaOnnxDecodeOfflineStream(handle, stream)
        guard let result = SherpaOnnxGetOfflineStreamResult(stream) else { return "" }
        defer { SherpaOnnxDestroyOfflineRecognizerResult(result) }
        guard let text = result.pointee.text else { return "" }
        return String(cString: text).trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

/// Punctuation for a model that writes none.
final class Punctuator: @unchecked Sendable {
    private let handle: OpaquePointer

    private init?() {
        let c = CStrings()
        var config = SherpaOnnxOfflinePunctuationConfig()
        config.model.ct_transformer = c(ASRModel.punctuation.path("model.onnx"))
        config.model.num_threads = 1
        config.model.provider = c("cpu")
        config.model.debug = 0
        guard let handle = SherpaOnnxCreateOfflinePunctuation(&config) else { return nil }
        self.handle = handle
    }

    static func shared() throws -> Punctuator {
        try LocalRecognizers.get(ASRModel.punctuation, recognizer: false) { Punctuator() }
    }

    deinit {
        SherpaOnnxDestroyOfflinePunctuation(handle)
    }

    func punctuate(_ text: String) -> String {
        guard !text.isEmpty, let out = SherpaOfflinePunctuationAddPunct(handle, text) else { return text }
        defer { SherpaOfflinePunctuationFreeText(out) }
        return String(cString: out)
    }
}

/// A streaming model: audio goes in as it arrives, words come out as they
/// are recognized, and it says where a sentence ends.
final class StreamingASR: @unchecked Sendable {
    let handle: OpaquePointer

    private init?() {
        let m = ASRModel.paraformer
        let c = CStrings()
        var config = SherpaOnnxOnlineRecognizerConfig()
        config.feat_config.sample_rate = 16000
        config.feat_config.feature_dim = 80
        config.model_config.paraformer.encoder = c(m.path("encoder.int8.onnx"))
        config.model_config.paraformer.decoder = c(m.path("decoder.int8.onnx"))
        config.model_config.tokens = c(m.path("tokens.txt"))
        config.model_config.num_threads = 2
        config.model_config.provider = c("cpu")
        config.model_config.debug = 0
        config.decoding_method = c("greedy_search")
        config.enable_endpoint = 1
        // A sentence ends at a pause of over a second after speech; a long
        // run without a pause is cut at 20 s.
        config.rule1_min_trailing_silence = 2.4
        config.rule2_min_trailing_silence = 1.2
        config.rule3_min_utterance_length = 20
        guard let handle = SherpaOnnxCreateOnlineRecognizer(&config) else { return nil }
        self.handle = handle
    }

    static func shared() throws -> StreamingASR {
        try LocalRecognizers.get(ASRModel.paraformer) { StreamingASR() }
    }

    deinit {
        SherpaOnnxDestroyOnlineRecognizer(handle)
    }
}

/// Stretches of Chinese run together; stretches of a spaced language get a
/// space between them.
private func joinStretches(_ a: String, _ b: String) -> String {
    guard !a.isEmpty else { return b }
    guard !b.isEmpty else { return a }
    let spaced = a.last.map { $0.isASCII } == true && b.first.map { $0.isASCII } == true
    return spaced ? a + " " + b : a + b
}

// MARK: - Whole-stretch pipe (SenseVoice, FireRedASR)

final class OfflinePipe: DictationPipe, @unchecked Sendable {
    private static let rate = 16000

    private let load: @Sendable () throws -> (OfflineASR, Punctuator?)
    private let tidy: @Sendable (String) -> String
    private let interval: Duration
    /// A stretch longer than this is closed at the next pause…
    private let softCut: Int
    /// …and at this length regardless (the models are trained on short clips).
    private let hardCut: Int
    private let mic = MicTap()
    private let queue = DispatchQueue(label: "me.yetone.alma.offline-asr", qos: .userInitiated)
    private let lock = NSLock()
    private var recognizer: OfflineASR?
    private var punctuator: Punctuator?
    /// The current stretch, and what is settled before it.
    private var samples: [Float] = []
    private var settled = ""
    private var decodedCount = 0
    private var decoding = false
    private var ticker: Task<Void, Never>?
    private var onText: (@Sendable (String) -> Void)?
    private var stopped = false

    /// `interval` is how often the stretch so far is decoded again; a pass
    /// still running when the next is due skips it, so a slow model simply
    /// updates less often. A slow model also gets shorter stretches, so the
    /// last one, decoded after the reader stops, comes back soon.
    private init(interval: Duration, softCut: Double, hardCut: Double,
                 tidy: @escaping @Sendable (String) -> String = { $0 },
                 load: @escaping @Sendable () throws -> (OfflineASR, Punctuator?)) {
        self.interval = interval
        self.softCut = Int(softCut * Double(Self.rate))
        self.hardCut = Int(hardCut * Double(Self.rate))
        self.tidy = tidy
        self.load = load
    }

    static func senseVoice() -> OfflinePipe {
        OfflinePipe(interval: .milliseconds(600), softCut: 12, hardCut: 25) { (try OfflineASR.senseVoice(), nil) }
    }

    static func fireRed() -> OfflinePipe {
        OfflinePipe(interval: .milliseconds(900), softCut: 7, hardCut: 15, tidy: OfflineASR.lowercasingShouts) {
            (try OfflineASR.fireRed(), try Punctuator.shared())
        }
    }

    func start(onText: @escaping @Sendable (String) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void,
               onError: @escaping @Sendable (String) -> Void) async throws {
        // The microphone first: audio gathers while the model loads (the
        // decoder waits for it), so the meter moves at once.
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: Double(Self.rate), channels: 1, interleaved: false)!
        try mic.start(format: format, onLevel: onLevel, onLost: onError) { [weak self] buffer in
            guard let self, let data = buffer.floatChannelData?[0] else { return }
            self.take(UnsafeBufferPointer(start: data, count: Int(buffer.frameLength)))
        }
        do {
            try await prepare(onText: onText)
        } catch {
            mic.stop()
            throw error
        }
        guard !lock.withLock({ stopped }) else { return }
        let interval = self.interval
        ticker = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: interval)
                self?.tick()
            }
        }
    }

    /// Load the models. Apart from the microphone, for tests.
    func prepare(onText: @escaping @Sendable (String) -> Void) async throws {
        self.onText = onText
        let queue = self.queue
        let load = self.load
        let (recognizer, punctuator) = try await withCheckedThrowingContinuation { c in
            queue.async { c.resume(with: Result { try load() }) }
        }
        self.recognizer = recognizer
        self.punctuator = punctuator
    }

    /// 16 kHz audio, from the microphone or a test.
    func take<C: Collection>(_ chunk: C) where C.Element == Float {
        lock.lock()
        samples.append(contentsOf: chunk)
        lock.unlock()
    }

    private func words(_ samples: [Float]) -> String {
        guard let recognizer else { return "" }
        let text = tidy(recognizer.transcribe(samples))
        return punctuator?.punctuate(text) ?? text
    }

    /// Decode the stretch so far, unless a pass is already running.
    private func tick() {
        lock.lock()
        guard !stopped, !decoding, recognizer != nil, samples.count > decodedCount, samples.count >= Self.rate / 3 else {
            lock.unlock()
            return
        }
        decoding = true
        let snapshot = samples
        lock.unlock()
        queue.async { [weak self] in
            guard let self else { return }
            let text = self.words(snapshot)
            self.lock.lock()
            self.decoding = false
            guard !self.stopped else {
                self.lock.unlock()
                return
            }
            self.decodedCount = snapshot.count
            let cut = snapshot.count >= self.hardCut || (snapshot.count >= self.softCut && Self.endsQuiet(snapshot))
            if cut {
                self.settled = joinStretches(self.settled, text)
                self.samples.removeFirst(snapshot.count)
                self.decodedCount = 0
            }
            let shown = cut ? self.settled : joinStretches(self.settled, text)
            let onText = self.onText
            self.lock.unlock()
            onText?(shown)
        }
    }

    func finish() async -> String? {
        mic.stop()
        ticker?.cancel()
        ticker = nil
        let (snapshot, settled) = lock.withLock { (samples, self.settled) }
        guard recognizer != nil else { return nil }
        // Behind any pass still running, on the same queue.
        return await withCheckedContinuation { c in
            queue.async {
                let tail = snapshot.count >= Self.rate / 5 ? self.words(snapshot) : ""
                c.resume(returning: joinStretches(settled, tail))
            }
        }
    }

    func stop() {
        lock.lock()
        stopped = true
        lock.unlock()
        mic.stop()
        ticker?.cancel()
        ticker = nil
    }

    /// The last third of a second is near silence: a place to cut.
    private static func endsQuiet(_ s: [Float]) -> Bool {
        let n = rate / 3
        guard s.count > n else { return false }
        var sum: Float = 0
        for v in s[(s.count - n)...] { sum += v * v }
        return sqrt(sum / Float(n)) < 0.01
    }
}

// MARK: - Streaming pipe (Paraformer)

/// Audio is fed to the stream as it arrives, on one serial queue that owns
/// the stream and the words; each sentence is punctuated once it ends.
final class StreamingPipe: DictationPipe, @unchecked Sendable {
    private static let rate = 16000

    private let mic = MicTap()
    private let queue = DispatchQueue(label: "me.yetone.alma.streaming-asr", qos: .userInitiated)
    private let lock = NSLock()
    private var stopped = false
    // Owned by `queue`.
    private var recognizer: StreamingASR?
    private var punctuator: Punctuator?
    private var stream: OpaquePointer?
    private var settled = ""
    private var shown = ""
    private var onText: (@Sendable (String) -> Void)?

    func start(onText: @escaping @Sendable (String) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void,
               onError: @escaping @Sendable (String) -> Void) async throws {
        try await prepare(onText: onText)
        guard !lock.withLock({ stopped }) else { return }
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: Double(Self.rate), channels: 1, interleaved: false)!
        try mic.start(format: format, onLevel: onLevel, onLost: onError) { [weak self] buffer in
            guard let self, let data = buffer.floatChannelData?[0] else { return }
            self.take(Array(UnsafeBufferPointer(start: data, count: Int(buffer.frameLength))))
        }
    }

    /// Load the models and open the stream. Apart from the microphone, for
    /// tests.
    func prepare(onText: @escaping @Sendable (String) -> Void) async throws {
        let queue = self.queue
        try await withCheckedThrowingContinuation { (c: CheckedContinuation<Void, Error>) in
            queue.async {
                c.resume(with: Result {
                    let recognizer = try StreamingASR.shared()
                    self.punctuator = try Punctuator.shared()
                    guard let stream = SherpaOnnxCreateOnlineStream(recognizer.handle) else {
                        throw NSError(domain: "Dictation", code: 4, userInfo: [NSLocalizedDescriptionKey: "Speech recognition couldn't start."])
                    }
                    self.recognizer = recognizer
                    self.stream = stream
                    self.onText = onText
                })
            }
        }
    }

    /// 16 kHz audio, from the microphone or a test.
    func take(_ chunk: [Float]) {
        queue.async { self.feed(chunk) }
    }

    /// On `queue`: take audio, decode what is ready, and close the sentence
    /// at a pause.
    private func feed(_ chunk: [Float]) {
        guard let recognizer, let stream, !lock.withLock({ stopped }) else { return }
        chunk.withUnsafeBufferPointer { buf in
            SherpaOnnxOnlineStreamAcceptWaveform(stream, Int32(Self.rate), buf.baseAddress, Int32(buf.count))
        }
        decode(recognizer, stream)
        let text = current(recognizer, stream)
        if SherpaOnnxOnlineStreamIsEndpoint(recognizer.handle, stream) != 0 {
            if !text.isEmpty { settled = joinStretches(settled, punctuator?.punctuate(text) ?? text) }
            SherpaOnnxOnlineStreamReset(recognizer.handle, stream)
            report(settled)
        } else {
            report(joinStretches(settled, text))
        }
    }

    private func decode(_ recognizer: StreamingASR, _ stream: OpaquePointer) {
        while SherpaOnnxIsOnlineStreamReady(recognizer.handle, stream) != 0 {
            SherpaOnnxDecodeOnlineStream(recognizer.handle, stream)
        }
    }

    private func current(_ recognizer: StreamingASR, _ stream: OpaquePointer) -> String {
        guard let result = SherpaOnnxGetOnlineStreamResult(recognizer.handle, stream) else { return "" }
        defer { SherpaOnnxDestroyOnlineRecognizerResult(result) }
        guard let text = result.pointee.text else { return "" }
        return String(cString: text).trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private func report(_ text: String) {
        guard text != shown else { return }
        shown = text
        onText?(text)
    }

    func finish() async -> String? {
        mic.stop()
        return await withCheckedContinuation { c in
            queue.async {
                guard let recognizer = self.recognizer, let stream = self.stream else {
                    c.resume(returning: nil)
                    return
                }
                // Paraformer looks ahead: a little silence lets it emit the
                // last words before the input closes.
                let tail = [Float](repeating: 0, count: Self.rate * 4 / 5)
                tail.withUnsafeBufferPointer { buf in
                    SherpaOnnxOnlineStreamAcceptWaveform(stream, Int32(Self.rate), buf.baseAddress, Int32(buf.count))
                }
                SherpaOnnxOnlineStreamInputFinished(stream)
                self.decode(recognizer, stream)
                let text = self.current(recognizer, stream)
                let words = text.isEmpty ? self.settled : joinStretches(self.settled, self.punctuator?.punctuate(text) ?? text)
                c.resume(returning: words)
            }
        }
    }

    func stop() {
        lock.lock()
        stopped = true
        lock.unlock()
        mic.stop()
        queue.async {
            if let stream = self.stream { SherpaOnnxDestroyOnlineStream(stream) }
            self.stream = nil
            self.recognizer = nil
        }
    }
}
