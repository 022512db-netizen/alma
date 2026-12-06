// Quoting in an agent's chat. The agent takes only text, so a quote goes
// as a markdown blockquote on top of the message ("> …" lines, a blank
// line, then what was typed), the same as the desktop sends. The chat
// reads it back from that text alone: a quote whose passage is in an
// earlier agent message shows as that message's cite card, and the card
// jumps there; any other shows as a card with no source.

import SwiftUI

/// The passage a message being written quotes, over the composer.
struct AgentQuote: Equatable {
    var cite: Cite
    /// The whole passage, as it goes in the blockquote (the cite keeps at
    /// most `Cite.textMax`).
    var text: String
}

enum HerdrQuote {
    /// The message sent: the passage as a blockquote, a blank line, then
    /// what was typed.
    static func compose(_ quote: String, message: String) -> String {
        let lines = quote.trimmingCharacters(in: .whitespacesAndNewlines).components(separatedBy: .newlines)
        let block = lines.map { l in
            let t = l.trimmingCharacters(in: .whitespaces)
            return t.isEmpty ? ">" : "> " + t
        }.joined(separator: "\n")
        let m = message.trimmingCharacters(in: .whitespacesAndNewlines)
        return m.isEmpty ? block : block + "\n\n" + m
    }

    /// A message that opens with a blockquote: its passage, and the rest.
    static func split(_ text: String) -> (quote: String, rest: String)? {
        var lines = text.trimmingCharacters(in: .newlines).replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")[...]
        var quoted: [String] = []
        while let l = lines.first, l.hasPrefix(">") {
            var s = l.dropFirst()
            if s.hasPrefix(" ") { s = s.dropFirst() }
            quoted.append(String(s))
            lines = lines.dropFirst()
        }
        let quote = quoted.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        guard !quote.isEmpty else { return nil }
        return (quote, lines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines))
    }

    /// The cite of each message that quotes, by its id: from the latest
    /// earlier agent message holding the whole passage, with its context
    /// there; with no such message, a cite with no source (no jump).
    @MainActor static func cites(in items: [HerdrChatItem], paneID: String) -> [String: Cite] {
        var out: [String: Cite] = [:]
        var assistantCount = 0
        var lastAssistantId = ""
        var lastAssistantHash = 0
        for (i, item) in items.enumerated() {
            if item.kind == .assistant {
                if let t = item.text, !t.isEmpty {
                    assistantCount += 1
                    lastAssistantId = item.id
                    lastAssistantHash = t.hashValue
                }
                continue
            }
            guard item.kind == .user, let text = item.text, mayStartWithQuote(text), let q = split(text)?.quote else { continue }
            let key = "\(paneID)\0\(item.id)\0\(q)\0\(assistantCount)\0\(lastAssistantId)\0\(lastAssistantHash)" as NSString
            if let hit = citeCache.object(forKey: key) {
                out[item.id] = hit.cite
            } else {
                let resolved = cite(quote: q, in: items[..<i], paneID: paneID)
                citeCache.setObject(CiteBox(resolved), forKey: key)
                out[item.id] = resolved
            }
        }
        return out
    }

    private static func mayStartWithQuote(_ text: String) -> Bool {
        for c in text {
            if c.isNewline { continue }
            return c == ">"
        }
        return false
    }

    private final class CiteBox { let cite: Cite; init(_ c: Cite) { cite = c } }
    nonisolated(unsafe) private static let citeCache: NSCache<NSString, CiteBox> = {
        let c = NSCache<NSString, CiteBox>()
        c.countLimit = 512
        return c
    }()

    @MainActor static func cite(quote: String, in earlier: ArraySlice<HerdrChatItem>, paneID: String) -> Cite {
        let want = Cite.flat(quote)
        for item in earlier.reversed() where item.kind == .assistant {
            guard let text = item.text, !text.isEmpty else { continue }
            let entry = Self.shownEntry(text)
            guard entry.flat.contains(want) else { continue }
            if let c = Cite(quoting: quote, in: entry.shown, messageId: item.id, threadId: paneID) { return c }
        }
        return Cite(messageId: "", threadId: paneID, text: quote.count > Cite.textMax ? String(quote.prefix(Cite.textMax - 1)) + "…" : quote)
    }

    /// An agent message as the reader saw it (and selected from it), cached
    /// together with its whitespace-flattened form so repeated cite lookups
    /// never re-flatten the same message.
    private final class ShownEntry {
        let shown: String
        let flat: String
        init(_ s: String) {
            shown = s
            flat = Cite.flat(s)
        }
    }
    nonisolated(unsafe) private static let shownCache: NSCache<NSString, ShownEntry> = {
        let c = NSCache<NSString, ShownEntry>()
        c.countLimit = 512
        return c
    }()

    @MainActor private static func shownEntry(_ markdown: String) -> ShownEntry {
        let key = markdown as NSString
        if let hit = shownCache.object(forKey: key) { return hit }
        let entry = ShownEntry(SelectableText.styled(markdown).string)
        shownCache.setObject(entry, forKey: key)
        return entry
    }

    @MainActor static func shown(_ markdown: String) -> String {
        shownEntry(markdown).shown
    }
}

/// A passage picked in the pane's Files preview (FileQuoteSheet), on its
/// way to the pane's composer, as the desktop's dock sends it: Quote goes
/// over the composer and on top of the message as a blockquote ending with
/// where it is from; Add as Reference is a `path:line` file tile, sent in
/// front of the message like the composer's other files (the agent works
/// in that folder and reads the lines itself).
struct AgentFileQuote: Equatable {
    /// mention: the Files list's Add to Chat, "@path " where the caret
    /// would end, as the desktop dock's Mention in chat.
    enum Kind: Equatable { case quote, reference, mention }
    let token = UUID()
    var kind: Kind
    /// The file, relative to the pane's folder.
    var path: String
    /// 1-based, inclusive.
    var start: Int
    var end: Int
    var text: String

    /// Add to Chat from the Files list: a file, or a folder ("src/").
    static func mention(path: String, isDirectory: Bool) -> AgentFileQuote {
        AgentFileQuote(kind: .mention, path: isDirectory && !path.hasSuffix("/") ? path + "/" : path, start: 0, end: 0, text: "")
    }

    /// The desktop's outMention: "@path " after what is typed, quoted when
    /// the path has a space, so it stays one path.
    static func mentioning(_ path: String, after text: String) -> String {
        let p = path.contains(" ") || path.contains("\t") ? "\"" + path + "\"" : path
        var m = "@" + p + " "
        if !text.isEmpty, !text.hasSuffix(" "), !text.hasSuffix("\n") { m = " " + m }
        return text + m
    }

    /// "NOTES.md:3", "NOTES.md:3-5".
    var place: String { start > 0 ? path + ":" + (end > start ? "\(start)-\(end)" : "\(start)") : path }
    /// A reference tile's name: "NOTES.md L5", "SKILL.md L158-160".
    var tileName: String {
        let n = (path as NSString).lastPathComponent
        return start > 0 ? n + " L" + (end > start ? "\(start)-\(end)" : "\(start)") : n
    }

    /// The quote over the composer. Its text ends with where it is from,
    /// so the message reads "> passage", ">", "> — NOTES.md:3", then what
    /// was typed: the desktop's hdQuoteSend.
    func agentQuote(paneID: String) -> AgentQuote {
        let passage = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let shown = passage.count > Cite.textMax ? String(passage.prefix(Cite.textMax - 1)) + "…" : passage
        return AgentQuote(cite: Cite(messageId: "", threadId: paneID, text: shown), text: passage + "\n\n— " + place)
    }

    /// The lines a selection (UTF-16, in `text`) covers: 1-based, a
    /// trailing line break not counted as the next line.
    static func lines(of range: NSRange, in text: String) -> (start: Int, end: Int) {
        let ns = text as NSString
        let loc = min(max(range.location, 0), ns.length)
        var endLoc = min(loc + max(range.length, 0), ns.length)
        while endLoc > loc, ns.character(at: endLoc - 1) == 10 { endLoc -= 1 }
        func line(_ at: Int) -> Int {
            var n = 1
            var i = 0
            while i < at { if ns.character(at: i) == 10 { n += 1 }; i += 1 }
            return n
        }
        let start = line(loc)
        return (start, endLoc > loc ? line(endLoc - 1) : start)
    }
}

/// A cite's jump in an agent's chat: the cite, and a token so the same
/// card tapped twice jumps again.
struct AgentCiteJump: Equatable {
    let cite: Cite
    let token = UUID()
}

extension EnvironmentValues {
    /// Quote a passage of an agent message (from Select Text).
    @Entry var herdrQuote: ((AgentQuote) -> Void)? = nil
    /// The cite of each message in the chat that quotes, by its id.
    @Entry var herdrCites: [String: Cite] = [:]
    /// Quote a passage of a file in the pane's folder, or add it as a
    /// reference (the Files sheet's preview); nil where there is no pane
    /// composer, and the preview offers neither.
    @Entry var herdrFileQuote: ((AgentFileQuote) -> Void)? = nil
}
