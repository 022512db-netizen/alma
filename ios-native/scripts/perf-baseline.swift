#!/usr/bin/env swift
// PR-0 Reproducible Performance Baseline — iOS Native Algorithms (Release -O Swift 6)
//
// Runs verbatim production iOS hot-path algorithms on Apple Silicon with `-O`
// (same optimization level as shipping App Store/TestFlight binaries):
//   I1: HerdrQuote.cites(400 items, 20 quotes) — cold (SelectableText.styled) & warm (Cite.flat O(N^2 * L))
//   I2: MarkdownSplitter.split + CJKStrong.rescue on 20 KB streaming CJK+EN reply
//   I3: ANSIText.parse + ANSIText.strip on 50x140 CJK+ANSI terminal screen
//
// Run:
//   swiftc -O ios-native/scripts/perf-baseline.swift -o /tmp/ios-perf-baseline && /tmp/ios-perf-baseline

import AppKit
import Foundation

struct BenchResult {
    let id: String
    let name: String
    let p50Ms: Double
    let p95Ms: Double
    let meanMs: Double
    let maxMs: Double
    let note: String
}

func measure(_ id: String, _ name: String, warmup: Int, iters: Int, note: String = "", _ body: (Int) -> Void) -> BenchResult {
    for i in 0..<warmup { body(-1 - i) }
    var samples: [Double] = []
    samples.reserveCapacity(iters)
    for i in 0..<iters {
        let t0 = ContinuousClock.now
        body(i)
        let dt = t0.duration(to: .now)
        samples.append(Double(dt.components.seconds) * 1000.0 + Double(dt.components.attoseconds) / 1e15)
    }
    let sorted = samples.sorted()
    let pct: (Double) -> Double = { p in sorted[min(sorted.count - 1, Int(Double(sorted.count - 1) * p))] }
    let mean = sorted.reduce(0, +) / Double(max(sorted.count, 1))
    let r3: (Double) -> Double = { ($0 * 1000.0).rounded() / 1000.0 }
    return BenchResult(id: id, name: name, p50Ms: r3(pct(0.5)), p95Ms: r3(pct(0.95)), meanMs: r3(mean), maxMs: r3(sorted.last ?? 0), note: note)
}

// --- Verbatim Cite.flat (ios-native/Alma/Chat/CiteCard.swift:109) ---
func citeFlat(_ s: String) -> String {
    var out = ""
    var space = false
    for c in s {
        if c.isWhitespace {
            if !space { out.append(" ") }
            space = true
        } else {
            out.append(c)
            space = false
        }
    }
    return out.trimmingCharacters(in: .whitespaces)
}

// --- Verbatim SelectableText.styled (ios-native/Alma/Chat/MessageRow.swift:1570) ---
func styledPlainText(_ markdown: String) -> String {
    let opts = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace)
    var out = ""
    var inFence = false
    for raw in markdown.components(separatedBy: "\n") {
        let trimmed = raw.trimmingCharacters(in: .whitespaces)
        if trimmed.hasPrefix("```") { inFence.toggle(); continue }
        if trimmed.isEmpty, !inFence { continue }
        let line: String
        if inFence {
            line = raw
        } else if let m = trimmed.firstMatch(of: /^(#{1,6})\s+(.*)$/) {
            let s = String(m.2)
            line = (try? String(AttributedString(markdown: s, options: opts).characters)) ?? s
        } else {
            line = (try? String(AttributedString(markdown: raw, options: opts).characters)) ?? raw
        }
        if !out.isEmpty { out.append("\n") }
        out.append(line)
    }
    return out
}

// --- Verbatim HerdrQuote.split + cites (ios-native/Alma/Agents/AgentQuote.swift:32-76) ---
struct SimpleItem {
    let id: String
    let isUser: Bool
    let text: String
}

func quoteSplit(_ text: String) -> String? {
    var lines = text.trimmingCharacters(in: .newlines).replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")[...]
    var quoted: [String] = []
    while let l = lines.first, l.hasPrefix(">") {
        var s = l.dropFirst()
        if s.hasPrefix(" ") { s = s.dropFirst() }
        quoted.append(String(s))
        lines = lines.dropFirst()
    }
    let q = quoted.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
    return q.isEmpty ? nil : q
}

final class ShownEntry {
    let shown: String
    let flat: String
    init(_ s: String) { shown = s; flat = citeFlat(s) }
}
let shownCache: NSCache<NSString, ShownEntry> = { let c = NSCache<NSString, ShownEntry>(); c.countLimit = 512; return c }()
func quoteShownEntry(_ md: String) -> ShownEntry {
    let key = md as NSString
    if let hit = shownCache.object(forKey: key) { return hit }
    let e = ShownEntry(styledPlainText(md))
    shownCache.setObject(e, forKey: key)
    return e
}
final class CiteBox { let id: String; init(_ id: String) { self.id = id } }
let citeCache: NSCache<NSString, CiteBox> = { let c = NSCache<NSString, CiteBox>(); c.countLimit = 512; return c }()

func mayStartWithQuote(_ text: String) -> Bool {
    for c in text {
        if c.isNewline { continue }
        return c == ">"
    }
    return false
}

func herdrCites(in items: [SimpleItem], paneID: String = "pane-1") -> [String: String] {
    var out: [String: String] = [:]
    var assistantCount = 0
    var lastAssistantId = ""
    var lastAssistantHash = 0
    for (i, item) in items.enumerated() {
        if !item.isUser {
            if !item.text.isEmpty {
                assistantCount += 1
                lastAssistantId = item.id
                lastAssistantHash = item.text.hashValue
            }
            continue
        }
        guard mayStartWithQuote(item.text), let q = quoteSplit(item.text) else { continue }
        let key = "\(paneID)\0\(item.id)\0\(q)\0\(assistantCount)\0\(lastAssistantId)\0\(lastAssistantHash)" as NSString
        if let hit = citeCache.object(forKey: key) {
            out[item.id] = hit.id
            continue
        }
        let want = citeFlat(q)
        for earlier in items[..<i].reversed() where !earlier.isUser {
            let entry = quoteShownEntry(earlier.text)
            if entry.flat.contains(want) {
                citeCache.setObject(CiteBox(earlier.id), forKey: key)
                out[item.id] = earlier.id
                break
            }
        }
    }
    return out
}

// --- Verbatim MarkdownSplitter.split + CJKStrong.rescue (ios-native/Alma/Markdown/MarkdownBlocks.swift) ---
func splitMarkdown(_ text: String) -> [String] {
    var blocks: [String] = []
    var current: [Substring] = []
    var inFence = false
    var fenceMarker: Substring = ""
    func flush() {
        let joined = current.joined(separator: "\n").trimmingCharacters(in: .newlines)
        if !joined.isEmpty { blocks.append(joined) }
        current = []
    }
    for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
        let trimmed = line.drop(while: { $0 == " " })
        if !inFence, trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") {
            flush(); inFence = true; fenceMarker = trimmed.prefix(3); current.append(line); continue
        }
        if inFence {
            current.append(line)
            if trimmed.hasPrefix(fenceMarker) && trimmed.count >= 3 && trimmed.dropFirst(3).allSatisfy({ $0 == " " || $0 == "`" || $0 == "~" }) && current.count > 1 {
                inFence = false; flush()
            }
            continue
        }
        if line.trimmingCharacters(in: .whitespaces).isEmpty { flush() } else { current.append(line) }
    }
    flush()
    return blocks
}

struct StreamSplitState { let prefix: String; let prefixUTF8Count: Int; let safeBlocks: [String] }
var lastSplitStream: StreamSplitState?
func splitMarkdownStreaming(_ raw: String) -> [String] {
    if let prev = lastSplitStream,
       raw.utf8.count >= prev.prefixUTF8Count,
       raw.utf8.prefix(prev.prefixUTF8Count).elementsEqual(prev.prefix.utf8) {
        let tailStart = raw.utf8.index(raw.utf8.startIndex, offsetBy: prev.prefixUTF8Count)
        let tailBlocks = splitMarkdown(String(raw[tailStart...]))
        var merged = prev.safeBlocks
        merged.append(contentsOf: tailBlocks)
        return merged
    }
    let full = splitMarkdown(raw)
    var cuts: [String.Index] = []
    var inFence = false
    var pos = raw.startIndex
    while pos < raw.endIndex {
        let nl = raw[pos...].firstIndex(of: "\n")
        let line = raw[pos..<(nl ?? raw.endIndex)]
        let trimmed = line.drop(while: { $0 == " " })
        if !inFence, trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") { inFence = true }
        else if inFence, trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") { inFence = false }
        else if !inFence, trimmed.trimmingCharacters(in: .whitespaces).isEmpty, let nl {
            let nxt = raw.index(after: nl)
            if nxt < raw.endIndex, raw[nxt] != " ", raw[nxt] != "\t", raw[nxt] != "\n" { cuts.append(nxt) }
        }
        pos = nl.map { raw.index(after: $0) } ?? raw.endIndex
    }
    if cuts.count >= 3 {
        let cut = cuts[cuts.count - 3]
        let prefix = String(raw[..<cut])
        lastSplitStream = StreamSplitState(prefix: prefix, prefixUTF8Count: prefix.utf8.count, safeBlocks: splitMarkdown(prefix))
    }
    return full
}

let cjkRun = /\*\*([^\n*`]+?)\*\*/
func isPunct(_ c: Character?) -> Bool { c.map { $0.isPunctuation || $0.isSymbol } ?? false }
func isLetter(_ c: Character?) -> Bool { c.map { !$0.isWhitespace && !isPunct($0) } ?? false }
func cjkRescue(_ text: String) -> String {
    guard text.contains("**") else { return text }
    return text.split(separator: "`", omittingEmptySubsequences: false).enumerated().map { idx, seg in
        guard idx.isMultiple(of: 2) else { return String(seg) }
        let s = String(seg)
        guard s.contains("**") else { return s }
        var out = ""
        var cursor = s.startIndex
        for m in s.matches(of: cjkRun) {
            var inner = Substring(m.output.1)
            guard let f = inner.first, let l = inner.last, !f.isWhitespace, !l.isWhitespace else { continue }
            let before = m.range.lowerBound > s.startIndex ? s[s.index(before: m.range.lowerBound)] : nil
            let after = m.range.upperBound < s.endIndex ? s[m.range.upperBound] : nil
            var lead = Substring(""), trail = Substring("")
            if isPunct(inner.last), isLetter(after) {
                let cut = inner.lastIndex(where: { !isPunct($0) }).map { inner.index(after: $0) } ?? inner.startIndex
                trail = inner[cut...]; inner = inner[..<cut]
            }
            if isPunct(inner.first), isLetter(before) {
                let cut = inner.firstIndex(where: { !isPunct($0) }) ?? inner.endIndex
                lead = inner[..<cut]; inner = inner[cut...]
            }
            guard !lead.isEmpty || !trail.isEmpty, !inner.isEmpty, inner.first?.isWhitespace == false, inner.last?.isWhitespace == false else { continue }
            out += s[cursor..<m.range.lowerBound]
            out += lead + "**" + inner + "**" + trail
            cursor = m.range.upperBound
        }
        out += s[cursor...]
        return out
    }.joined(separator: "`")
}

// --- Verbatim ANSIText.parse + strip (ios-native/Alma/Agents/AgentScreen.swift) ---
func ansiParse(_ input: String) -> AttributedString {
    var out = AttributedString()
    var run = ""
    let scalars = Array(input.unicodeScalars)
    var i = 0
    var bold = false
    func flush() {
        guard !run.isEmpty else { return }
        var piece = AttributedString(run)
        if bold { piece.inlinePresentationIntent = .stronglyEmphasized }
        out += piece
        run = ""
    }
    while i < scalars.count {
        let c = scalars[i]
        if c == "\u{1B}", i + 1 < scalars.count {
            let next = scalars[i + 1]
            if next == "[" {
                var j = i + 2
                var params = ""
                while j < scalars.count, !(0x40...0x7E).contains(scalars[j].value) {
                    params.unicodeScalars.append(scalars[j]); j += 1
                }
                if j < scalars.count, scalars[j] == "m" {
                    flush()
                    bold = params == "1"
                }
                i = j + 1
                continue
            }
            i += 2; continue
        }
        if c == "\r" { i += 1; continue }
        run.unicodeScalars.append(c)
        i += 1
    }
    flush()
    return out
}

func ansiStripDirect(_ input: String) -> String {
    guard input.contains("\u{1B}") || input.contains("\r") else { return input }
    var out = String.UnicodeScalarView()
    out.reserveCapacity(input.unicodeScalars.count)
    let scalars = Array(input.unicodeScalars)
    var i = 0
    while i < scalars.count {
        let c = scalars[i]
        if c == "\u{1B}", i + 1 < scalars.count {
            let next = scalars[i + 1]
            if next == "[" {
                var j = i + 2
                while j < scalars.count, !(0x40...0x7E).contains(scalars[j].value) { j += 1 }
                i = j + 1
                continue
            }
            if next == "]" {
                var j = i + 2
                while j < scalars.count, scalars[j] != "\u{07}", !(scalars[j] == "\u{1B}" && j + 1 < scalars.count && scalars[j + 1] == "\\") { j += 1 }
                i = j < scalars.count && scalars[j] == "\u{07}" ? j + 1 : j + 2
                continue
            }
            i += 2; continue
        }
        if c == "\r" { i += 1; continue }
        out.append(c)
        i += 1
    }
    return String(out)
}

// --- Run suite ---
let bodyPara = String(repeating: "The **reconciliation** pipeline validates every `activePath` transition against the ledger before committing to SQLite. ", count: 12)
var items: [SimpleItem] = []
for i in 0..<400 {
    if i % 20 == 19 {
        items.append(SimpleItem(id: "u-\(i)", isUser: true, text: "> unique marker phrase from assistant turn 10 about reconciliation latency\n\nCan we optimize this path further?"))
    } else {
        let extra = i == 10 ? " unique marker phrase from assistant turn 10 about reconciliation latency." : " turn=\(i)."
        items.append(SimpleItem(id: "a-\(i)", isUser: false, text: bodyPara + extra))
    }
}

var results: [BenchResult] = []
results.append(measure("I1a", "HerdrQuote.cites(400 items, 20 quotes — cold shownCache)", warmup: 0, iters: 1, note: "SelectableText.styled markdown parse + O(N^2*L) on MainActor") { _ in
    let c = herdrCites(in: items)
    precondition(c.count == 20)
})
results.append(measure("I1b", "HerdrQuote.cites(400 items, 20 quotes — warm shownCache)", warmup: 1, iters: 10, note: "Still runs O(N^2*L) Cite.flat + contains on EVERY AgentPaneView.body redraw!") { _ in
    let c = herdrCites(in: items)
    precondition(c.count == 20)
})

let md20k = String(repeating: "## 性能优化章节\n\n这里是**关键结论。**继续说明与 `inline_code` 和普通英文段落。\n\n```swift\nfunc compute(_ x: Int) -> Int { x * 2 }\n```\n\n", count: 160)
results.append(measure("I2a", "MarkdownSplitter.split(20 KB full re-split, per delta)", warmup: 3, iters: 30) { i in
    let b = splitMarkdown(md20k + "tok\(i)")
    precondition(!b.isEmpty)
})
var iosStreamBuf = md20k
results.append(measure("I2a_opt", "MarkdownSplitter.splitStreaming(20 KB incremental, per delta)", warmup: 3, iters: 30) { i in
    iosStreamBuf += " tok\(i)"
    let b = splitMarkdownStreaming(iosStreamBuf)
    precondition(!b.isEmpty)
})
results.append(measure("I2b", "CJKStrong.rescue(20 KB CJK markdown)", warmup: 3, iters: 30) { _ in
    let o = cjkRescue(md20k)
    precondition(!o.isEmpty)
})

let ansiLine = "\u{1B}[38;5;75m│\u{1B}[0m \u{1B}[1m构建进度\u{1B}[0m: \u{1B}[32m✓\u{1B}[0m server-go/internal/threadshttp/search.go — \u{1B}[33m26.3ms\u{1B}[0m (83,618 allocs) ████████████░░░░\n"
let ansiScreen = String(repeating: ansiLine, count: 50)
results.append(measure("I3a", "ANSIText.parse(50x140 CJK+ANSI screen)", warmup: 2, iters: 30) { _ in
    let a = ansiParse(ansiScreen)
    precondition(!a.characters.isEmpty)
})
results.append(measure("I3b", "ANSIText.strip(50x140 direct scalar strip)", warmup: 2, iters: 30, note: "Zero AttributedString construction") { _ in
    let p = ansiStripDirect(ansiScreen)
    precondition(!p.isEmpty)
})

print("=== iOS NATIVE RELEASE (-O) BASELINE RESULTS ===")
for r in results {
    print("\(r.id) | \(r.name) | p50=\(r.p50Ms)ms p95=\(r.p95Ms)ms mean=\(r.meanMs)ms max=\(r.maxMs)ms | \(r.note)")
}
