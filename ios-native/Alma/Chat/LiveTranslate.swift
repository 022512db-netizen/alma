import Foundation
import MarkdownUI
import SwiftUI

// Live translation of agent output, under each finished block of Alma Chat
// and Herdr replies. The block cutting is a port of
// src/lib/liveTranslateChunks.ts and must cut the same text into the same
// blocks (the Mac caches translations by block text, so a block the desktop
// already paid for is free here); AlmaTests/LiveTranslateTests runs the
// shared golden file against it.

struct LiveBlock: Equatable, Sendable {
    let text: String
    let start: Int
    let end: Int
    let done: Bool
    let translate: Bool
}

enum LiveChunks {
    private static func re(_ p: String, _ o: NSRegularExpression.Options = []) -> NSRegularExpression {
        try! NSRegularExpression(pattern: p, options: o)
    }
    nonisolated(unsafe) private static let fence = re("^ {0,3}(`{3,}|~{3,})")
    nonisolated(unsafe) private static let heading = re("^ {0,3}#{1,6}(\\s|$)")
    nonisolated(unsafe) private static let listItem = re("^\\s*([-*+]|\\d{1,9}[.)])\\s+\\S")
    nonisolated(unsafe) private static let quote = re("^ {0,3}>")
    nonisolated(unsafe) private static let table = re("^\\s*\\|")
    nonisolated(unsafe) private static let rule = re("^ {0,3}([-*_])(\\s*\\1){2,}\\s*$")
    nonisolated(unsafe) private static let htmlOnly = re("^\\s*</?[A-Za-z][^>]*>\\s*$")
    nonisolated(unsafe) private static let errorLine = re(
        "^\\s*(?:(?:error|fatal|panic|warning|exception)(?:\\[[^\\]]*\\])?:|Traceback \\(most recent call last\\)|[A-Za-z_.]*(?:Error|Exception):|at\\s+\\S+\\s+\\(.*:\\d+(?::\\d+)?\\)\\s*$)",
        .caseInsensitive)
    nonisolated(unsafe) private static let strips: [(NSRegularExpression, String)] = [
        (re("`+[^`]*`+"), " "),
        (re("\\]\\([^)]*\\)"), "]"),
        (re("https?://\\S+"), " "),
        (re("(?:^|\\s)(?:~|\\.{1,2})?/[^\\s]*"), " "),
        (re("[A-Za-z0-9_.-]+\\.[A-Za-z]{1,5}(?::\\d+)?\\b"), " "),
    ]

    private enum Kind { case para, heading, item, quote, skip }

    private static func has(_ r: NSRegularExpression, _ s: String) -> Bool {
        r.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)) != nil
    }

    private static func kind(_ line: String) -> Kind {
        if has(heading, line) { return .heading }
        if has(rule, line) || has(table, line) || has(htmlOnly, line) { return .skip }
        if has(listItem, line) { return .item }
        if has(quote, line) { return .quote }
        return .para
    }

    private static func trim(_ s: String) -> String { s.trimmingCharacters(in: .whitespacesAndNewlines) }

    static func worthTranslating(_ text: String) -> Bool {
        let lines = text.components(separatedBy: "\n")
        if lines.allSatisfy({ has(errorLine, $0) }) { return false }
        var prose = text
        for (r, with) in strips {
            prose = r.stringByReplacingMatches(in: prose, range: NSRange(prose.startIndex..., in: prose), withTemplate: with)
        }
        var latin = 0, cjk = 0
        for u in prose.unicodeScalars {
            let c = u.value
            if (65...90).contains(c) || (97...122).contains(c) { latin += 1 }
            else if (0x3040...0x30ff).contains(c) || (0x3400...0x9fff).contains(c) || (0xac00...0xd7af).contains(c) || (0xf900...0xfaff).contains(c) { cjk += 1 }
        }
        return latin >= 3 && latin > cjk
    }

    static func blocks(_ source: String, streaming: Bool) -> [LiveBlock] {
        let lines = source.components(separatedBy: "\n")
        var out: [LiveBlock] = []
        var cur: (kind: Kind, start: Int, end: Int)?
        var open: (ch: Character, len: Int)?

        func close(_ followed: Bool) {
            guard let c = cur else { return }
            let text = trim(lines[c.start...c.end].joined(separator: "\n"))
            if !text.isEmpty, c.kind != .skip {
                out.append(LiveBlock(text: text, start: c.start, end: c.end, done: followed, translate: worthTranslating(text)))
            }
            cur = nil
        }
        func fenceRun(_ line: String) -> String? {
            guard let m = fence.firstMatch(in: line, range: NSRange(line.startIndex..., in: line)),
                  let r = Range(m.range(at: 1), in: line) else { return nil }
            return String(line[r])
        }

        for (i, line) in lines.enumerated() {
            if let f = open {
                if let run = fenceRun(line), run.first == f.ch, run.count >= f.len, trim(line) == run { open = nil }
                continue
            }
            if let run = fenceRun(line) {
                close(true)
                open = (run.first!, run.count)
                continue
            }
            if trim(line).isEmpty {
                close(true)
                continue
            }
            let k = kind(line)
            if let c = cur {
                let joins: Bool
                switch k {
                case .para: joins = c.kind != .heading && c.kind != .skip
                case .quote: joins = c.kind == .quote
                case .skip: joins = c.kind == .skip
                default: joins = false
                }
                if joins {
                    cur?.end = i
                    continue
                }
                close(true)
            }
            cur = (k, i, i)
        }
        if let c = cur {
            let endedLine = c.end < lines.count - 1
            close(!streaming || (endedLine && c.kind == .heading))
        }
        return out
    }
}

enum LiveMode: String, CaseIterable, Sendable {
    case original, translation, bilingual

    var label: String {
        switch self {
        case .original: return String(localized: "Original")
        case .translation: return String(localized: "Translation")
        case .bilingual: return String(localized: "Bilingual")
        }
    }
}

/// One block's translation, observed on its own so a translation arriving
/// redraws only the block it belongs to.
@MainActor @Observable
final class LiveSlot {
    var value: String?
}

/// Queues the blocks on screen, sends them to the Mac in small batches (two
/// at a time), and keeps what comes back for the session. Blocks scrolled off
/// or replaced are dropped from the queue, and a batch nobody waits for any
/// more is cancelled. Failures leave the original showing, silently.
@MainActor @Observable
final class LiveTranslator {
    static let shared = LiveTranslator()
    static let modeKey = "liveTranslation.mode"

    var mode: LiveMode {
        didSet {
            UserDefaults.standard.set(mode.rawValue, forKey: Self.modeKey)
            if mode == .original { dropAll() }
            Log.translate.info("mode → \(mode.rawValue)")
        }
    }

    @ObservationIgnored private var backend: (any Backend)?
    @ObservationIgnored private var slots: [String: LiveSlot] = [:]
    @ObservationIgnored private var interest: [String: Int] = [:]
    @ObservationIgnored private var queue: [String] = []
    @ObservationIgnored private var pending: Set<String> = []
    @ObservationIgnored private var failedAt: [String: Date] = [:]
    @ObservationIgnored private var batches: [Int: (texts: [String], task: Task<Void, Never>)] = [:]
    @ObservationIgnored private var nextBatch = 0
    @ObservationIgnored private var flushTask: Task<Void, Never>?
    @ObservationIgnored private var unsupported = false

    private init() {
        mode = LiveMode(rawValue: UserDefaults.standard.string(forKey: Self.modeKey) ?? "") ?? .original
    }

    func attach(_ backend: (any Backend)?) {
        dropAll()
        self.backend = backend
        unsupported = false
    }

    func slot(_ text: String) -> LiveSlot {
        if let s = slots[text] { return s }
        let s = LiveSlot()
        slots[text] = s
        return s
    }

    /// The view showing `texts` is on screen.
    func want(_ texts: [String]) {
        guard mode != .original, backend != nil, !unsupported, !texts.isEmpty else { return }
        var hits = 0
        for t in texts {
            interest[t, default: 0] += 1
            if slots[t]?.value != nil { hits += 1; continue }
            if pending.contains(t) { continue }
            if let at = failedAt[t], Date().timeIntervalSince(at) < 120 { continue }
            pending.insert(t)
            queue.append(t)
        }
        if hits > 0 { Log.translate.debug("\(hits) block(s) from the session cache") }
        scheduleFlush()
    }

    /// The view showing `texts` left the screen or changed.
    func release(_ texts: [String]) {
        for t in texts {
            guard let n = interest[t] else { continue }
            if n <= 1 { interest[t] = nil } else { interest[t] = n - 1 }
        }
        for (id, b) in batches where b.texts.allSatisfy({ interest[$0] == nil }) {
            b.task.cancel()
            batches[id] = nil
            for t in b.texts { pending.remove(t) }
            Log.translate.info("cancelled a batch of \(b.texts.count) nobody is looking at")
        }
    }

    private func dropAll() {
        for b in batches.values { b.task.cancel() }
        batches = [:]
        queue = []
        pending = []
        flushTask?.cancel()
        flushTask = nil
    }

    private func scheduleFlush() {
        guard flushTask == nil, !queue.isEmpty else { return }
        flushTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(250))
            guard let self, !Task.isCancelled else { return }
            self.flushTask = nil
            self.flush()
        }
    }

    private func flush() {
        while batches.count < 2, !queue.isEmpty {
            var texts: [String] = []
            var chars = 0
            while let t = queue.first, texts.count < 12, chars + t.count <= 4000 || texts.isEmpty {
                queue.removeFirst()
                if interest[t] == nil || slots[t]?.value != nil { pending.remove(t); continue }
                texts.append(t)
                chars += t.count
            }
            if texts.isEmpty { continue }
            send(texts)
        }
    }

    private func send(_ texts: [String]) {
        guard let backend else { return }
        let id = nextBatch
        nextBatch += 1
        let started = Date()
        let task = Task { [weak self] in
            var got: [String?] = Array(repeating: nil, count: texts.count)
            var hits = 0
            var gone = false
            do {
                let r = try await backend.post("/api/translate/live", json: .object(["segments": .array(texts.map { .string($0) })]))
                if r.status == 404 { gone = true }
                if r.isOK, let arr = r.json?["translations"]?.array, arr.count == texts.count {
                    got = arr.map(\.string)
                    hits = r.json?["hits"]?.int ?? 0
                }
            } catch {}
            guard let self, !Task.isCancelled else { return }
            self.batches[id] = nil
            if gone, !self.unsupported {
                self.unsupported = true
                Log.translate.info("this Mac has no live translation (update Alma on it)")
            }
            var failed = 0
            for (t, v) in zip(texts, got) {
                self.pending.remove(t)
                if let v { self.slot(t).value = v } else { self.failedAt[t] = Date(); failed += 1 }
            }
            Log.translate.info("\(texts.count) block(s): \(hits) from the Mac's cache, \(failed) failed, \(Int(Date().timeIntervalSince(started) * 1000))ms")
            self.flush()
            self.scheduleFlush()
        }
        batches[id] = (texts, task)
    }
}

extension EnvironmentValues {
    /// Set by the chat views whose assistant text may be translated.
    @Entry var liveTranslatable = false
}

/// A prose block of an assistant reply, with its translation under it (or in
/// its place). Outside a chat, or with translation off, it is the block alone.
struct LiveProse<Original: View>: View {
    let text: String
    let live: Bool
    @ViewBuilder let original: () -> Original
    @Environment(\.liveTranslatable) private var translatable

    var body: some View {
        if translatable, LiveTranslator.shared.mode != .original {
            LiveProseTranslated(text: text, live: live, mode: LiveTranslator.shared.mode, original: original)
        } else {
            original()
        }
    }
}

private struct LiveProseTranslated<Original: View>: View {
    let text: String
    let live: Bool
    let mode: LiveMode
    @ViewBuilder let original: () -> Original
    /// The text as it last stood still for LiveCompose.settle; nil until
    /// first seen (a reply seen first is settled). A herdr reply grows
    /// without `live`, so one still changing holds its last block back:
    /// it may be half a sentence.
    @State private var settled: String?

    var body: some View {
        let writing = settled != nil && settled != text
        let blocks = LiveChunks.blocks(text, streaming: live || writing)
        let wanted = blocks.filter { $0.done && $0.translate }.map(\.text)
        let slots = wanted.map { LiveTranslator.shared.slot($0) }
        let got = Dictionary(zip(wanted, slots.map(\.value)), uniquingKeysWith: { a, _ in a }).compactMapValues { $0 }
        Group {
            if mode == .translation, !got.isEmpty {
                LiveTranslationText(text: LiveCompose.replacing(text, blocks: blocks, with: got), muted: false)
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    original()
                    if mode == .bilingual, !got.isEmpty {
                        LiveTranslationText(text: LiveCompose.joined(blocks: blocks, with: got), muted: true)
                    }
                }
            }
        }
        .onAppear { LiveTranslator.shared.want(wanted) }
        .onDisappear { LiveTranslator.shared.release(wanted) }
        .onChange(of: wanted) { old, new in
            LiveTranslator.shared.want(new)
            LiveTranslator.shared.release(old)
        }
        .task(id: text) {
            if settled == nil { settled = text; return }
            try? await Task.sleep(for: LiveCompose.settle)
            if !Task.isCancelled { settled = text }
        }
    }
}

/// Puts translations into a reply's prose (LiveProse).
enum LiveCompose {
    /// How long a reply's text stands still before its last block counts as done.
    static let settle: Duration = .milliseconds(1200)

    /// The block with each translated piece put where it stood.
    static func replacing(_ text: String, blocks: [LiveBlock], with got: [String: String]) -> String {
        var lines = text.components(separatedBy: "\n")
        for b in blocks.reversed() {
            guard let t = got[b.text], b.end < lines.count else { continue }
            lines.replaceSubrange(b.start...b.end, with: [t])
        }
        return lines.joined(separator: "\n")
    }

    /// The translations alone, in order (list items stay one list).
    static func joined(blocks: [LiveBlock], with got: [String: String]) -> String {
        var out = ""
        var prevItem = false
        for b in blocks {
            guard let t = got[b.text] else { continue }
            let item = b.text.first.map { "-*+0123456789".contains($0) } ?? false
            if !out.isEmpty { out += (item && prevItem) ? "\n" : "\n\n" }
            out += t
            prevItem = item
        }
        return out
    }
}

private struct LiveTranslationText: View {
    let text: String
    let muted: Bool

    @MainActor static let muted = MarkdownUI.Theme.alma.text {
        FontSize(16)
        ForegroundColor(.secondary)
    }

    var body: some View {
        // In the theme: a text style outside it is overwritten by the theme's.
        let md = Markdown(MarkdownCache.content(text))
            .markdownTheme(muted ? Self.muted : .alma)
            .textSelection(.enabled)
        if muted {
            md
                .padding(.leading, 10)
                .overlay(alignment: .leading) {
                    RoundedRectangle(cornerRadius: 1).fill(Color.secondary.opacity(0.25)).frame(width: 2)
                }
        } else {
            md
        }
    }
}
