// Markdown rendering tuned for streaming: the text is split into top-level
// blocks (paragraphs, fences, lists) and each block is its own view, so a
// delta only re-lays-out the last block instead of the whole message.

import Highlightr
import MarkdownUI
import SwiftUI

struct MarkdownBlock: Identifiable, Equatable {
    let id: Int
    let text: String
    let isCode: Bool
}

enum MarkdownSplitter {
    /// Split on blank lines outside fenced code. Fences stay intact even
    /// while the closing ``` has not streamed in yet.
    static func split(_ text: String) -> [MarkdownBlock] {
        var blocks: [MarkdownBlock] = []
        var current: [Substring] = []
        var inFence = false
        var fenceMarker: Substring = ""
        func flush() {
            let joined = current.joined(separator: "\n").trimmingCharacters(in: .newlines)
            if !joined.isEmpty {
                blocks.append(MarkdownBlock(id: blocks.count, text: joined, isCode: joined.hasPrefix("```") || joined.hasPrefix("~~~")))
            }
            current = []
        }
        for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
            let trimmed = line.drop(while: { $0 == " " })
            if !inFence, trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") {
                flush()
                inFence = true
                fenceMarker = trimmed.prefix(3)
                current.append(line)
                continue
            }
            if inFence {
                current.append(line)
                if trimmed.hasPrefix(fenceMarker) && trimmed.count >= 3 && trimmed.dropFirst(3).allSatisfy({ $0 == " " || $0 == "`" || $0 == "~" }) && current.count > 1 {
                    inFence = false
                    flush()
                }
                continue
            }
            if line.trimmingCharacters(in: .whitespaces).isEmpty {
                // Blank line ends a block unless we're inside a list/quote continuation.
                flush()
            } else {
                current.append(line)
            }
        }
        flush()
        return blocks
    }
}

/// CommonMark refuses to close a `**` run whose inner edge is punctuation
/// and whose outer neighbour is a letter — the shape of most CJK sentences:
/// `**…下注。**这是` renders with literal asterisks. The desktop re-emphasizes
/// the leftovers after parsing (cjkStrongFallback.ts); MarkdownUI gives no
/// hook there, so before parsing the edge punctuation steps outside the
/// markers, which makes the run flank legally. Code spans are left alone.
enum CJKStrong {
    nonisolated(unsafe) private static let run = /\*\*([^\n*`]+?)\*\*/

    static func rescue(_ text: String) -> String {
        guard text.contains("**") else { return text }
        // Even segments are outside code spans.
        return text.split(separator: "`", omittingEmptySubsequences: false).enumerated()
            .map { $0.offset.isMultiple(of: 2) ? fix(String($0.element)) : String($0.element) }
            .joined(separator: "`")
    }

    private static func isPunct(_ c: Character?) -> Bool { c.map { $0.isPunctuation || $0.isSymbol } ?? false }
    private static func isLetter(_ c: Character?) -> Bool { c.map { !$0.isWhitespace && !isPunct($0) } ?? false }

    private static func fix(_ s: String) -> String {
        guard s.contains("**") else { return s }
        var out = ""
        var cursor = s.startIndex
        for m in s.matches(of: run) {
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
    }
}

struct MarkdownText: View {
    let text: String
    var streaming = false

    var body: some View {
        let blocks = MarkdownSplitter.split(text)
        VStack(alignment: .leading, spacing: 10) {
            ForEach(blocks) { block in
                if block.isCode {
                    CodeBlockView(source: block.text, streaming: streaming && block.id == blocks.count - 1)
                } else {
                    Markdown(WebLinks.decorate(CJKStrong.rescue(block.text)))
                        .markdownTheme(.alma)
                        .markdownImageProvider(AlmaImageProvider())
                        .markdownInlineImageProvider(AlmaInlineImageProvider())
                        .markdownTextStyle(\.code) {
                            FontFamilyVariant(.monospaced)
                            FontSize(.em(0.9))
                            BackgroundColor(Theme.Surface.code)
                        }
                        // Per block, not on the stack: selection turns its
                        // host into one backing layer, and a long reply is
                        // taller than a layer can be (16384 px, ~5400 pt at
                        // 3x), so everything past that drew as blank.
                        .textSelection(.enabled)
                }
            }
        }
    }
}

extension MarkdownUI.Theme {
    @MainActor static let alma = MarkdownUI.Theme()
        .text { FontSize(17) }
        .paragraph { cfg in cfg.label.fixedSize(horizontal: false, vertical: true).lineSpacing(3) }
        .heading1 { cfg in cfg.label.markdownTextStyle { FontWeight(.semibold); FontSize(.em(1.35)) }.padding(.top, 4) }
        .heading2 { cfg in cfg.label.markdownTextStyle { FontWeight(.semibold); FontSize(.em(1.2)) }.padding(.top, 2) }
        .heading3 { cfg in cfg.label.markdownTextStyle { FontWeight(.semibold); FontSize(.em(1.05)) } }
        .heading4 { cfg in cfg.label.markdownTextStyle { FontWeight(.semibold) } }
        .link { ForegroundColor(Theme.accent) }
        .blockquote { cfg in
            cfg.label
                .padding(.leading, 12)
                .overlay(alignment: .leading) { Rectangle().fill(Theme.Surface.separator).frame(width: 2) }
                .foregroundStyle(.secondary)
        }
        .listItem { cfg in cfg.label.markdownMargin(top: .em(0.25)) }
        .table { cfg in
            ScrollView(.horizontal, showsIndicators: false) {
                cfg.label
                    .markdownTableBorderStyle(.init(.insideHorizontalBorders, color: Theme.Surface.separator))
                    .markdownTableBackgroundStyle(.clear)
                    .clipShape(RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous))
                    .overlay(RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous).strokeBorder(Theme.Surface.separator, lineWidth: 1))
            }
        }
        .tableCell { cfg in
            cfg.label
                .markdownTextStyle {
                    FontSize(15)
                    if cfg.row == 0 { FontWeight(.semibold) }
                }
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .frame(minWidth: 72, alignment: .leading)
        }
        .thematicBreak { Divider().padding(.vertical, 6) }
}

// MARK: - Code

struct CodeBlockView: View {
    let source: String
    var streaming = false
    @State private var copied = false

    private var parsed: (lang: String, code: String) {
        var lines = source.split(separator: "\n", omittingEmptySubsequences: false)
        guard let first = lines.first else { return ("", "") }
        let lang = first.drop(while: { $0 == "`" || $0 == "~" || $0 == " " }).trimmingCharacters(in: .whitespaces)
        lines.removeFirst()
        if let last = lines.last, last.trimmingCharacters(in: .whitespaces).allSatisfy({ $0 == "`" || $0 == "~" }), !last.isEmpty { lines.removeLast() }
        return (String(lang), lines.joined(separator: "\n"))
    }

    var body: some View {
        let p = parsed
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(p.lang.isEmpty ? "code" : p.lang)
                    .font(.caption.weight(.medium))
                    .foregroundStyle(.secondary)
                Spacer()
                Button {
                    UIPasteboard.general.string = p.code
                    Haptics.impact(.light)
                    copied = true
                    Task { try? await Task.sleep(for: .seconds(1.2)); copied = false }
                } label: {
                    Image(systemName: copied ? "checkmark" : "doc.on.doc")
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(.secondary)
                        .frame(width: 28, height: 24)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(Theme.Surface.code.opacity(0.6))
            Divider()
            ScrollView(.horizontal, showsIndicators: false) {
                HighlightedCode(code: p.code, language: p.lang, streaming: streaming)
                    .padding(12)
            }
        }
        .background(Theme.Surface.code)
        .clipShape(RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous).strokeBorder(Theme.Surface.separator.opacity(0.5)))
    }
}

struct HighlightedCode: View {
    let code: String
    let language: String
    let streaming: Bool
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        if streaming || code.count > 20_000 {
            Text(code).font(.code)
        } else {
            Text(Highlighter.shared.attributed(code, language: language, dark: scheme == .dark))
                .font(.code)
        }
    }
}

final class Highlighter: @unchecked Sendable {
    static let shared = Highlighter()
    private let light: Highlightr
    private let dark: Highlightr
    private var cache: [Int: AttributedString] = [:]
    private let lock = NSLock()

    private init() {
        light = Highlightr()!
        light.setTheme(to: "xcode")
        dark = Highlightr()!
        dark.setTheme(to: "atom-one-dark")
    }

    func attributed(_ code: String, language: String, dark isDark: Bool) -> AttributedString {
        var h = Hasher()
        h.combine(code); h.combine(language); h.combine(isDark)
        let key = h.finalize()
        lock.lock(); defer { lock.unlock() }
        if let c = cache[key] { return c }
        let hl = isDark ? dark : light
        let lang = language.isEmpty ? nil : language
        var ns = hl.highlight(code, as: lang) ?? NSAttributedString(string: code)
        if Self.isMarkdown(lang) { ns = Self.liftQuotes(ns, in: hl) }
        var result = AttributedString(ns)
        result.font = .code
        if cache.count > 200 { cache.removeAll() }
        cache[key] = result
        return result
    }

    private static func isMarkdown(_ lang: String?) -> Bool {
        guard let l = lang?.lowercased() else { return false }
        return l == "markdown" || l == "md" || l == "mdx"
    }

    /// Both bundled hljs themes paint `.hljs-quote` in their comment colour
    /// (atom-one-dark: #5c6370 italic on #282c34, ~2.3:1), so a ```markdown
    /// sample made of `> ` lines reads as a faded smudge (Discord report). A
    /// quote in a markdown sample is body text, not a comment: repaint the
    /// theme's quote colour with its base foreground. The colours are probed
    /// from the theme itself so a theme swap keeps working.
    private static func liftQuotes(_ ns: NSAttributedString, in hl: Highlightr) -> NSAttributedString {
        func color(of sample: String, as lang: String?) -> UIColor? {
            guard let probe = hl.highlight(sample, as: lang), probe.length > 0 else { return nil }
            return probe.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? UIColor
        }
        guard let quote = color(of: "> q", as: "markdown"),
              let body = color(of: "x", as: "markdown"),
              quote != body else { return ns }
        let out = NSMutableAttributedString(attributedString: ns)
        out.enumerateAttribute(.foregroundColor, in: NSRange(location: 0, length: out.length)) { value, range, _ in
            if let c = value as? UIColor, c == quote {
                out.addAttribute(.foregroundColor, value: body, range: range)
            }
        }
        return out
    }
}

/// Markdown images go through the same tunnel-aware loader as attachments,
/// so `![](http://localhost:23001/api/gallery/...)` works from the phone.
struct AlmaImageProvider: ImageProvider {
    func makeImage(url: URL?) -> some View {
        RemoteImage(url: url?.absoluteString ?? "")
    }
}
