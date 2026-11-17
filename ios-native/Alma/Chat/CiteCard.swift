import SwiftUI

// Cite: Quote on a selection puts that passage on the next turn, as the
// desktop does (desktop-native/internal/app/ct_cite.go).
//
// It rides a reply: metadata.replyTo points at the source message with the
// passage as its excerpt, so clients that know nothing of cites show an
// ordinary reply quote. metadata.cite adds what the card needs: the passage
// as selected and a little of the text either side of it.
//
// The card is an inset block in the bubble: "…context" muted, the passage
// at full contrast on a soft highlight, "context…" muted, two lines at most.
// A tap scrolls to the source and lights it up for a moment.

/// `metadata.cite`, field for field the desktop's `msgCite`.
struct Cite: Sendable, Equatable {
    var messageId: String
    var threadId: String
    var text: String
    /// The text before and after the passage in its paragraph, whitespace
    /// collapsed, with "…" where it was cut.
    var prefix: String
    var suffix: String

    /// Characters of context kept either side of the passage.
    static let contextChars = 40
    /// Characters of the passage kept.
    static let textMax = 2000

    init(messageId: String, threadId: String, text: String, prefix: String = "", suffix: String = "") {
        self.messageId = messageId
        self.threadId = threadId
        self.text = text
        self.prefix = prefix
        self.suffix = suffix
    }

    /// Tolerant: nil when absent or not well formed (no id, a blank passage).
    init?(_ json: JSONValue?) {
        guard let j = json,
              let id = j["messageId"]?.string?.trimmingCharacters(in: .whitespacesAndNewlines),
              !id.isEmpty, id.count <= 200,
              let text = j["text"]?.string,
              !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        else { return nil }
        self.init(messageId: id, threadId: j["threadId"]?.string ?? "", text: text,
                  prefix: j["prefix"]?.string ?? "", suffix: j["suffix"]?.string ?? "")
    }

    var json: JSONValue {
        var o: [String: JSONValue] = ["messageId": .string(messageId), "text": .string(text)]
        if !threadId.isEmpty { o["threadId"] = .string(threadId) }
        if !prefix.isEmpty { o["prefix"] = .string(prefix) }
        if !suffix.isEmpty { o["suffix"] = .string(suffix) }
        return .object(o)
    }

    /// The cite a Quote of `passage`, selected in `shown` (the message's
    /// text as the reader saw it), makes: its context is the text before
    /// it in its first paragraph and after it in its last. A passage that
    /// can't be found again keeps no context.
    init?(quoting passage: String, in shown: String, messageId: String, threadId: String) {
        let text = passage.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return nil }
        var pre = "", suf = ""
        if let r = shown.range(of: text) {
            let before = shown[..<r.lowerBound]
            let after = shown[r.upperBound...]
            let paraStart = before.lastIndex(where: \.isNewline).map { before.index(after: $0) } ?? before.startIndex
            let paraEnd = after.firstIndex(where: \.isNewline) ?? after.endIndex
            pre = Self.prefix(String(before[paraStart...]))
            suf = Self.suffix(String(after[..<paraEnd]))
        }
        let kept = text.count > Self.textMax ? String(text.prefix(Self.textMax - 1)) + "…" : text
        self.init(messageId: messageId, threadId: threadId, text: kept, prefix: pre, suffix: suf)
    }

    /// The passage on one line, as the card shows it.
    var shownText: String { Self.flat(text.trimmingCharacters(in: .whitespacesAndNewlines)) }

    // MARK: Context

    /// `s` on one line, runs of whitespace as one space.
    static func flat(_ s: String) -> String {
        var out = ""
        var space = false
        for c in s {
            if c.isWhitespace {
                if !space { out.append(" ") }
                space = true
            } else {
                space = false
                out.append(c)
            }
        }
        return out
    }

    /// A character a cut must not split: letters and digits of the scripts
    /// that space their words (CJK text breaks anywhere).
    static func isWordChar(_ c: Character) -> Bool {
        guard let u = c.unicodeScalars.first?.value else { return false }
        switch u {
        case 0x1100...0x11FF, 0x2E80...0x2FFF, 0x3040...0x30FF, 0x3130...0x318F, 0x31F0...0x31FF,
             0x3400...0x4DBF, 0x4E00...0x9FFF, 0xAC00...0xD7AF, 0xF900...0xFAFF, 0xFF66...0xFF9F,
             0x20000...0x3FFFF:
            return false
        default:
            return c.isLetter || c.isNumber || c == "_"
        }
    }

    /// The last `n` characters or so of `before`, from a word's start,
    /// led by "…" when cut.
    static func prefix(_ before: String, _ n: Int = contextChars) -> String {
        let r = Array(flat(before))
        if r.count <= n { return String(String(r).drop { $0 == " " }) }
        var cut = r.count - n
        if isWordChar(r[cut - 1]), isWordChar(r[cut]), let space = r[cut...].firstIndex(of: " ") {
            cut = space + 1
        }
        var s = String(String(r[cut...]).drop { $0 == " " })
        if s.isEmpty { s = String(String(r[(r.count - n)...]).drop { $0 == " " }) } // one long word
        return s.isEmpty ? "" : "…" + s
    }

    /// The first `n` characters or so of `after`, to a word's end, ended by
    /// "…" when cut.
    static func suffix(_ after: String, _ n: Int = contextChars) -> String {
        let r = Array(flat(after))
        if r.count <= n { return trimTrailingSpaces(String(r)) }
        var cut = n
        if isWordChar(r[cut - 1]), isWordChar(r[cut]), let space = r[1..<cut].lastIndex(of: " ") {
            cut = space
        }
        var s = trimTrailingSpaces(String(r[..<cut]))
        if s.isEmpty { s = trimTrailingSpaces(String(r[..<n])) } // one long word
        return s.isEmpty ? "" : s + "…"
    }

    private static func trimTrailingSpaces(_ s: String) -> String {
        var s = s
        while s.last == " " { s.removeLast() }
        return s
    }
}

extension MessageMetadata {
    /// The cite a user row shows in its bubble: its own, when the reply it
    /// makes (if any) points at the same message.
    var userCite: Cite? {
        guard let c = cite else { return nil }
        if let r = replyTo, r.messageId != c.messageId { return nil }
        return c
    }
}

/// The cite's words: context muted, the passage at full contrast on a
/// soft highlight.
struct CiteText: View {
    let cite: Cite
    var lineLimit = 2
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        Text(attributed)
            .font(.footnote)
            .lineLimit(lineLimit)
            .multilineTextAlignment(.leading)
    }

    private var attributed: AttributedString {
        var out = AttributedString()
        if !cite.prefix.isEmpty {
            var a = AttributedString(cite.prefix)
            a.foregroundColor = Theme.Personal.muted
            out += a
        }
        var p = AttributedString(cite.shownText)
        p.foregroundColor = Theme.Personal.ink
        p.backgroundColor = Theme.Personal.ink.opacity(scheme == .dark ? 0.13 : 0.09)
        out += p
        if !cite.suffix.isEmpty {
            var a = AttributedString(cite.suffix)
            a.foregroundColor = Theme.Personal.muted
            out += a
        }
        return out
    }
}

/// The inset card a cite makes in the bubble. Tapping it goes to the source
/// while it is in the list; otherwise it is just the quote.
struct CiteCard: View {
    let cite: Cite
    @Environment(ThreadModel.self) private var thread: ThreadModel?

    /// A shade darker than the bubble it sits in: a plain fill, not glass.
    static let fill = Theme.dynA(0x000000, 0.055, 0x000000, 0.22)

    var body: some View {
        let listed = thread?.isListed(cite.messageId) ?? false
        Button {
            Haptics.selection()
            thread?.jump(to: cite.messageId)
        } label: {
            CiteText(cite: cite)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(Self.fill, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .contentShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
        }
        .buttonStyle(PressableStyle(scale: 0.97, dim: 0.8))
        .disabled(!listed)
        .accessibilityIdentifier("citeCard")
        .accessibilityLabel("Quote: \(cite.shownText)")
        .accessibilityHint(listed ? "Shows the original message" : "")
    }
}

extension View {
    /// The bubble's content with the cite's card above it, inside the
    /// bubble's padding (nil: unchanged). `hasText` false: the card alone.
    @ViewBuilder
    func citeInset(_ cite: Cite?, hasText: Bool = true) -> some View {
        if let cite {
            CiteBubbleStack(spacing: 6) {
                CiteCard(cite: cite)
                    .padding(.horizontal, -7)
                    .padding(.top, -4)
                if hasText { self }
            }
        } else {
            self
        }
    }
}

/// The bubble's column with a cite on top: as wide as the wider of the
/// card's words and the message (up to what is offered), the card filling
/// it, so a short reply under a long quote doesn't leave a ragged card and
/// a short quote doesn't stretch the bubble across the screen.
struct CiteBubbleStack: Layout {
    var spacing: CGFloat

    private func width(_ proposal: ProposedViewSize, _ subviews: Subviews) -> CGFloat {
        let ideal = subviews.map { $0.sizeThatFits(.unspecified).width }.max() ?? 0
        return min(ideal, proposal.width ?? ideal)
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let w = width(proposal, subviews)
        let heights = subviews.map { $0.sizeThatFits(ProposedViewSize(width: w, height: nil)).height }
        return CGSize(width: w, height: heights.reduce(0, +) + spacing * CGFloat(max(0, subviews.count - 1)))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var y = bounds.minY
        for v in subviews {
            let p = ProposedViewSize(width: bounds.width, height: nil)
            let h = v.sizeThatFits(p).height
            v.place(at: CGPoint(x: bounds.minX, y: y), anchor: .topLeading, proposal: p)
            y += h + spacing
        }
    }
}
