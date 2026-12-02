// The replies a finished turn suggests, as a row of chips over the
// composer (Amp's): Claude Code's own next prompt, then what the agent
// offered to do in its last message ("我可以把…", "Want me to push it?"),
// each sent with one tap. The desktop's hdc_replies.go; Android's
// AgentReplies.kt.

import Foundation

enum AgentReplies {
    /// At most this many offers from one message: a row, not a list.
    static let limit = 3

    /// The chips for a turn: the suggestion first, then the offers in
    /// `text`, without repeats.
    static func chips(suggestion: String?, lastReply text: String?) -> [String] {
        var out: [String] = []
        for s in [suggestion].compactMap({ $0 }).map(stripCode) + offers(in: text ?? "") {
            let key = s.lowercased()
            if !out.contains(where: { $0.lowercased() == key }) { out.append(s) }
        }
        return out
    }

    /// What the agent offered to do next, as the person would ask for it.
    static func offers(in text: String) -> [String] {
        var out: [String] = []
        for sentence in sentences(of: stripCode(text)) {
            guard let offer = offer(in: sentence) else { continue }
            if !out.contains(offer) { out.append(offer) }
            if out.count == limit { break }
        }
        return out
    }

    // MARK: - Parsing

    /// Code says nothing about offers, and its "?" ends no sentence. A chip
    /// is plain text, sent as typed: an offer's **bold**, ~~strike~~ and
    /// [links](…) are their words alone (the chip read "顺手把 **TestFlight…").
    private static func stripCode(_ text: String) -> String {
        text.replacing(/```[\s\S]*?```/, with: "\n").replacing(/`([^`\n]*)`/) { String($0.output.1) }
            .replacing(/\[([^\]\n]*)\]\([^)\n]*\)/) { String($0.output.1) }
            .replacing(/\*\*(.+?)\*\*|__(.+?)__|~~(.+?)~~/) { String($0.output.1 ?? $0.output.2 ?? $0.output.3 ?? "") }
            .replacing(/(^|[^\w*])\*([^\s*][^*\n]*?)\*/) { String($0.output.1) + String($0.output.2) }
    }

    private static func sentences(of text: String) -> [String] {
        var out: [String] = []
        var cur = ""
        for ch in text {
            if ch == "\n" || ch == "。" || ch == "！" || ch == "？" || ch == "?" || ch == "!" {
                if ch == "？" || ch == "?" { cur.append("?") }
                out.append(cur)
                cur = ""
            } else if ch == ".", cur.last.map({ !$0.isNumber }) ?? true {
                // "0.4.1444" stays one word; ". " ends an English sentence.
                out.append(cur)
                cur = ""
            } else {
                cur.append(ch)
            }
        }
        out.append(cur)
        return out.map { $0.trimmingCharacters(in: .whitespaces).replacing(/^[-*•>\s]+|^\d+[.)、]\s*/, with: "") }
            .filter { !$0.isEmpty }
    }

    /// Chinese openers, longest first: what follows is the offer.
    private static let zhTriggers = ["需要的话我可以", "如果需要我可以", "我也可以", "我还可以", "我可以再", "要不要我", "需要我", "我可以", "要我", "要不要"]
    /// English openers, matched case-insensitively at a word's start.
    private static let enTriggers = ["would you like me to ", "do you want me to ", "let me know if you'd like me to ", "let me know if you want me to ",
                                     "if you'd like, i can ", "if you want, i can ", "if you like, i can ", "want me to ", "should i ", "shall i ",
                                     "i can also ", "i could also ", "i can ", "i could "]

    private static func offer(in sentence: String) -> String? {
        // The text after the last comma before the opener reads alone:
        // "如果你觉得不齐，我可以把…" offers "把…", an ask as it stands.
        if let r = zhTriggers.lazy.compactMap({ sentence.range(of: $0) }).first {
            var rest = String(sentence[r.upperBound...])
            for lead in ["再帮你", "帮你", "顺手", "顺便", "再", "直接", "接着", "继续"] where rest.hasPrefix(lead) && rest.count > lead.count + 3 {
                rest.removeFirst(lead.count)
                break
            }
            // "我可以确认…" reports, it doesn't offer.
            if ["确认", "肯定", "保证", "看到", "告诉你", "理解", "说"].contains(where: rest.hasPrefix) { return nil }
            rest = rest.replacing(/(吗|呢|吧|嘛)?\??$/, with: "")
                .replacing(/[，,]\s*(你看|你觉得|要不要|如何|怎么样|可以吗|好吗).*$/, with: "")
            return tidy(rest, zh: true)
        }
        let lower = sentence.lowercased()
        for t in enTriggers {
            guard let r = lower.range(of: t) else { continue }
            let start = lower.distance(from: lower.startIndex, to: r.lowerBound)
            if start > 0 {
                let before = lower[lower.index(lower.startIndex, offsetBy: start - 1)]
                guard before == " " || before == "," || before == "(" else { continue }
            }
            let at = sentence.index(sentence.startIndex, offsetBy: start + t.count)
            var rest = String(sentence[at...])
            if ["confirm", "see ", "tell ", "say ", "understand"].contains(where: rest.lowercased().hasPrefix) { return nil }
            rest = rest.replacing(/\s*\??$/, with: "")
                .replacing(/(?i)\s+(if you (like|want|'d like)|too|as well|next|for you|instead)\s*$/, with: "")
                .replacing(/(?i)\s*[,—–-]\s*(just )?let me know.*$/, with: "")
            return tidy(rest, zh: false)
        }
        return nil
    }

    private static func tidy(_ s: String, zh: Bool) -> String? {
        var t = s.trimmingCharacters(in: .whitespacesAndNewlines.union(.init(charactersIn: "，,：:；;")))
        // An offer to talk about it, not do it, isn't a reply to send.
        guard t.count >= (zh ? 2 : 4), t.count <= 120 else { return nil }
        if !zh, let f = t.first { t = f.uppercased() + t.dropFirst() }
        return t
    }
}
