// SenseVoice-Small, run on the phone by sherpa-onnx: Chinese, English,
// Japanese, Korean and Cantonese, with punctuation, in a 240 MB model the
// reader downloads once from Settings → Voice Input. The model hears a
// whole stretch of audio at a time rather than a stream, so while the
// reader talks the stretch so far is decoded again every moment (a few
// tens of milliseconds per pass), and a long dictation is cut into
// stretches at a pause.

import AVFoundation
import Foundation
import Observation
import SherpaOnnxC
import UIKit

// MARK: - The model files

@MainActor @Observable
final class SenseVoiceModel {
    static let shared = SenseVoiceModel()

    enum Status: Equatable {
        case missing
        case downloading(Double)
        case ready
        case failed(String)
    }

    private(set) var status: Status = SenseVoiceModel.isInstalled ? .ready : .missing

    @ObservationIgnored private var download: Task<Void, Never>?

    /// The July 2024 export: the September 2025 one drops punctuation and
    /// number formatting, and clips the first syllable.
    nonisolated private static let repo = "csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17"
    /// Hugging Face first, its mirror when that is out of reach.
    nonisolated private static let hosts = ["https://huggingface.co", "https://hf-mirror.com"]
    /// The model, by its download size, for the download button.
    static let downloadSize: Int64 = 239_233_841 + 315_894

    nonisolated static var directory: URL {
        URL.applicationSupportDirectory.appendingPathComponent("SenseVoice/int8-2024-07-17", isDirectory: true)
    }
    nonisolated static var modelURL: URL { directory.appendingPathComponent("model.int8.onnx") }
    nonisolated static var tokensURL: URL { directory.appendingPathComponent("tokens.txt") }
    nonisolated static var isInstalled: Bool {
        FileManager.default.fileExists(atPath: modelURL.path) && FileManager.default.fileExists(atPath: tokensURL.path)
    }

    func startDownload() {
        guard download == nil, status != .ready else { return }
        status = .downloading(0)
        download = Task { [weak self] in
            do {
                try FileManager.default.createDirectory(at: Self.directory, withIntermediateDirectories: true)
                var dir = Self.directory
                var values = URLResourceValues()
                values.isExcludedFromBackup = true
                try? dir.setResourceValues(values)
                // Tokens first: small, and the model's presence means "done".
                try await Self.fetch("tokens.txt", to: Self.tokensURL) { _ in }
                try await Self.fetch("model.int8.onnx", to: Self.modelURL) { fraction in
                    Task { @MainActor in
                        if case .downloading = self?.status { self?.status = .downloading(fraction) }
                    }
                }
                self?.status = .ready
            } catch is CancellationError {
                self?.status = .missing
            } catch {
                self?.status = .failed(error.localizedDescription)
            }
            self?.download = nil
        }
    }

    func cancelDownload() {
        download?.cancel()
    }

    func remove() {
        download?.cancel()
        SenseVoiceRecognizer.unload()
        try? FileManager.default.removeItem(at: Self.directory)
        status = .missing
    }

    nonisolated private static func fetch(_ name: String, to destination: URL, progress: @escaping @Sendable (Double) -> Void) async throws {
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

// MARK: - The recognizer

/// One loaded model, shared by every dictation: loading it takes a second
/// or two and a few hundred MB, so it stays until memory runs short or the
/// model is removed.
final class SenseVoiceRecognizer: @unchecked Sendable {
    private let handle: OpaquePointer

    private static let lock = NSLock()
    nonisolated(unsafe) private static var loaded: SenseVoiceRecognizer?
    nonisolated(unsafe) private static var memoryWatch: NSObjectProtocol?

    /// The shared recognizer, loading it on first use. Slow: call off the
    /// main thread.
    static func shared() throws -> SenseVoiceRecognizer {
        lock.lock()
        defer { lock.unlock() }
        if let loaded { return loaded }
        guard let r = SenseVoiceRecognizer(model: SenseVoiceModel.modelURL, tokens: SenseVoiceModel.tokensURL) else {
            throw NSError(domain: "Dictation", code: 3, userInfo: [NSLocalizedDescriptionKey: "The SenseVoice model couldn't be loaded. Download it again in Settings → Voice Input."])
        }
        loaded = r
        if memoryWatch == nil {
            memoryWatch = NotificationCenter.default.addObserver(forName: UIApplication.didReceiveMemoryWarningNotification, object: nil, queue: nil) { _ in
                SenseVoiceRecognizer.unload()
            }
        }
        return r
    }

    static func unload() {
        lock.lock()
        loaded = nil
        lock.unlock()
    }

    private init?(model: URL, tokens: URL) {
        // The C side copies the config, so the strings only need to live
        // until the recognizer is made.
        var owned: [UnsafeMutablePointer<CChar>] = []
        defer { owned.forEach { free($0) } }
        func c(_ s: String) -> UnsafePointer<CChar> {
            let p = strdup(s)!
            owned.append(p)
            return UnsafePointer(p)
        }
        var config = SherpaOnnxOfflineRecognizerConfig()
        config.feat_config.sample_rate = 16000
        config.feat_config.feature_dim = 80
        config.model_config.sense_voice.model = c(model.path)
        config.model_config.sense_voice.language = c("auto")
        config.model_config.sense_voice.use_itn = 1
        config.model_config.tokens = c(tokens.path)
        config.model_config.num_threads = 2
        config.model_config.provider = c("cpu")
        config.model_config.debug = 0
        config.decoding_method = c("greedy_search")
        guard let handle = SherpaOnnxCreateOfflineRecognizer(&config) else { return nil }
        self.handle = handle
    }

    deinit {
        SherpaOnnxDestroyOfflineRecognizer(handle)
    }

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

// MARK: - The pipe

final class SenseVoicePipe: DictationPipe, @unchecked Sendable {
    private static let rate = 16000
    /// A stretch longer than this is closed at the next pause…
    private static let softCut = rate * 12
    /// …and at this length regardless (the model is trained on short clips).
    private static let hardCut = rate * 25

    private let mic = MicTap()
    private let queue = DispatchQueue(label: "me.yetone.alma.sensevoice", qos: .userInitiated)
    private let lock = NSLock()
    private var recognizer: SenseVoiceRecognizer?
    /// The current stretch, and what is settled before it.
    private var samples: [Float] = []
    private var settled = ""
    private var decodedCount = 0
    private var decoding = false
    private var ticker: Task<Void, Never>?
    private var onText: (@Sendable (String) -> Void)?
    private var stopped = false

    func start(onText: @escaping @Sendable (String) -> Void,
               onLevel: @escaping @Sendable (Double) -> Void,
               onError: @escaping @Sendable (String) -> Void) async throws {
        self.onText = onText
        let queue = self.queue
        recognizer = try await withCheckedThrowingContinuation { c in
            queue.async { c.resume(with: Result { try SenseVoiceRecognizer.shared() }) }
        }
        guard !stopped else { return }
        let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: Double(Self.rate), channels: 1, interleaved: false)!
        try mic.start(format: format, onLevel: onLevel) { [weak self] buffer in
            guard let self, let data = buffer.floatChannelData?[0] else { return }
            let chunk = UnsafeBufferPointer(start: data, count: Int(buffer.frameLength))
            self.lock.lock()
            self.samples.append(contentsOf: chunk)
            self.lock.unlock()
        }
        ticker = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .milliseconds(600))
                self?.tick()
            }
        }
    }

    /// Decode the stretch so far, unless a pass is already running.
    private func tick() {
        lock.lock()
        guard !stopped, !decoding, let recognizer, samples.count > decodedCount, samples.count >= Self.rate / 3 else {
            lock.unlock()
            return
        }
        decoding = true
        let snapshot = samples
        lock.unlock()
        queue.async { [weak self] in
            let text = recognizer.transcribe(snapshot)
            guard let self else { return }
            self.lock.lock()
            self.decoding = false
            guard !self.stopped else {
                self.lock.unlock()
                return
            }
            self.decodedCount = snapshot.count
            let cut = snapshot.count >= Self.hardCut || (snapshot.count >= Self.softCut && Self.endsQuiet(snapshot))
            if cut {
                self.settled = Self.join(self.settled, text)
                self.samples.removeFirst(snapshot.count)
                self.decodedCount = 0
            }
            let shown = cut ? self.settled : Self.join(self.settled, text)
            let onText = self.onText
            self.lock.unlock()
            onText?(shown)
        }
    }

    func finish() async -> String? {
        mic.stop()
        ticker?.cancel()
        ticker = nil
        let (snapshot, settled, recognizer) = lock.withLock { (samples, self.settled, self.recognizer) }
        guard let recognizer else { return nil }
        // Behind any pass still running, on the same queue.
        return await withCheckedContinuation { c in
            queue.async {
                let tail = snapshot.count >= Self.rate / 5 ? recognizer.transcribe(snapshot) : ""
                c.resume(returning: Self.join(settled, tail))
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

    /// Stretches of Chinese run together; stretches of a spaced language
    /// get a space between them.
    private static func join(_ a: String, _ b: String) -> String {
        guard !a.isEmpty else { return b }
        guard !b.isEmpty else { return a }
        let spaced = a.last.map { $0.isASCII } == true && b.first.map { $0.isASCII } == true
        return spaced ? a + " " + b : a + b
    }
}
