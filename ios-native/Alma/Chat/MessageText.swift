// What a message really contains once the machine blocks are peeled off. The composer and the server wrap
// the typed text in a few machine blocks — a quoted file range, hidden
// app-shot context, a picked UI element, injected `<system-reminder>`
// notices — and mention objects as `@[label](alma://…)`. Rendered raw
// they read as garbage; this mirrors the desktop's pipeline
// (ChatMessageCard: parseQuoteFromText, stripAppshotBlocks,
// stripElementPickBlocks, splitSystemReminders, segmentUserText).

import Foundation

enum MessageText {
    struct Quote: Equatable {
        let filePath: String
        let startLine: Int
        let endLine: Int
        let content: String
    }

    /// A hidden block shown as a collapsible note.
    struct Note: Equatable, Identifiable {
        enum Kind: Equatable { case reminder, pickedElement }
        let id: Int
        let kind: Kind
        let content: String

        var label: String { kind == .reminder ? "System note" : "Picked element" }
        var symbol: String { kind == .reminder ? "info.circle" : "scope" }
        /// The first line, as the collapsed one-liner.
        var summary: String {
            content.split(separator: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.first(where: { !$0.isEmpty }) ?? label
        }
    }

    /// A run of the visible text: plain, or an inline object mention.
    enum Segment: Equatable {
        case text(String)
        case ref(label: String, uri: String)
    }

    struct Parsed: Equatable {
        var quote: Quote?
        var notes: [Note] = []
        var segments: [Segment] = []
        /// The visible text with mentions flattened to `@label`.
        var plain: String {
            segments.map {
                switch $0 {
                case .text(let s): s
                case .ref(let label, _): "@" + label
                }
            }.joined()
        }
        var isEmpty: Bool { quote == nil && notes.isEmpty && plain.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    }

    static func parse(_ raw: String) -> Parsed {
        var out = Parsed()
        var text = raw
        if let (q, rest) = takeQuote(text) { out.quote = q; text = rest }
        text = extract(tag: "picked-element", from: text, kind: .pickedElement, into: &out.notes)
        text = strip(tag: "appshot", from: text)
        text = extract(tag: "system-reminder", from: text, kind: .reminder, into: &out.notes)
        text = collapseBlankLines(text).trimmingCharacters(in: .whitespacesAndNewlines)
        out.segments = segments(of: text)
        return out
    }

    // MARK: Pieces

    private static func takeQuote(_ text: String) -> (Quote, String)? {
        let full = #"^<quote><file_path>([\s\S]*?)</file_path><start_line>(\d+)</start_line><end_line>(\d+)</end_line><content>([\s\S]*?)</content></quote>"#
        if let m = text.firstMatch(of: try! Regex(full)) , m.range.lowerBound == text.startIndex {
            let q = Quote(filePath: String(text[m[1].range!]), startLine: Int(text[m[2].range!]) ?? 1, endLine: Int(text[m[3].range!]) ?? 1, content: String(text[m[4].range!]))
            return (q, String(text[m.range.upperBound...]))
        }
        let legacy = #"^<quote><file_path>([\s\S]*?)</file_path><content>([\s\S]*?)</content></quote>"#
        if let m = text.firstMatch(of: try! Regex(legacy)), m.range.lowerBound == text.startIndex {
            let q = Quote(filePath: String(text[m[1].range!]), startLine: 1, endLine: 1, content: String(text[m[2].range!]))
            return (q, String(text[m.range.upperBound...]))
        }
        return nil
    }

    /// Cut every `<tag …>…</tag>` block out, keeping its body as a note.
    private static func extract(tag: String, from text: String, kind: Note.Kind, into notes: inout [Note]) -> String {
        guard text.contains("<\(tag)") else { return text }
        let re = try! Regex(#"\s*<"# + tag + #"\b[^>]*>([\s\S]*?)</"# + tag + #">\s*"#)
        var result = ""
        var cursor = text.startIndex
        for m in text.matches(of: re) {
            result += text[cursor..<m.range.lowerBound]
            result += "\n"
            let body = stripANSI(String(text[m[1].range!])).trimmingCharacters(in: .whitespacesAndNewlines)
            if !body.isEmpty { notes.append(Note(id: notes.count, kind: kind, content: body)) }
            cursor = m.range.upperBound
        }
        result += text[cursor...]
        return result
    }

    private static func strip(tag: String, from text: String) -> String {
        guard text.contains("<\(tag)") else { return text }
        let re = try! Regex(#"\s*<"# + tag + #"\b[^>]*>[\s\S]*?</"# + tag + #">\s*"#)
        return text.replacing(re, with: "\n")
    }

    private static func collapseBlankLines(_ s: String) -> String {
        s.replacing(try! Regex(#"\n{3,}"#), with: "\n\n")
    }

    /// `@[label](alma://kind/id)` mentions become chips; everything else is text.
    static func segments(of text: String) -> [Segment] {
        guard text.contains("](alma://") else { return text.isEmpty ? [] : [.text(text)] }
        let re = try! Regex(#"@\[([^\]\n]{1,200})\]\((alma://[^\s()]+)\)"#)
        var out: [Segment] = []
        var cursor = text.startIndex
        for m in text.matches(of: re) {
            if m.range.lowerBound > cursor { out.append(.text(String(text[cursor..<m.range.lowerBound]))) }
            out.append(.ref(label: String(text[m[1].range!]), uri: String(text[m[2].range!])))
            cursor = m.range.upperBound
        }
        if cursor < text.endIndex { out.append(.text(String(text[cursor...]))) }
        return out
    }

    /// Terminal colour codes leak into pasted tool output; drop them.
    static func stripANSI(_ s: String) -> String {
        guard s.contains("\u{1B}") || s.contains("\u{9B}") else { return s }
        return s.replacing(try! Regex(#"[\u{1B}\u{9B}][\[()#;?]*(?:[0-9]{1,4}(?:;[0-9]{0,4})*)?[0-9A-PR-TZcf-ntqry=><~]"#), with: "")
    }

    /// Some models narrate a tool call as a literal `*[Tool: bash]*` line
    /// instead of calling it. Real calls render as cards; the narration is noise.
    static func stripToolPlaceholderLines(_ text: String) -> String {
        guard text.contains("[Tool:") else { return text }
        let re = try! Regex(#"(?m)^[ \t]*\*?[ \t]*\[Tool:[ \t]*[\w.\- ]+\][ \t]*\*?[ \t]*$"#)
        return collapseBlankLines(text.replacing(re, with: ""))
    }
}
