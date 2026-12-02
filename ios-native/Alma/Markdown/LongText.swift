// A message of tens of thousands of characters: a chat row lays all of its
// blocks out at once, so entering a chat with a 13k- or 36k-character reply
// hung the phone, and then the app was killed (Discord: Taichi94). Past
// `cap` bytes a message shows its head and a note with Open full text,
// which reads the whole of it in a sheet that lays out only the pieces on
// screen — as the desktop does (msg_huge.go).

import SwiftUI

enum LongText {
    /// UTF-8 bytes shown in a chat row: some 8,000 CJK characters, 24,000
    /// Latin ones.
    static let cap = 24_000
    /// About the size of a piece in the full-text sheet.
    static let piece = 4_000

    /// The head of `text` shown in its row, or nil when all of it fits. It
    /// ends at a paragraph, else a line, past half the cap where it can.
    static func head(_ text: String, cap: Int = cap) -> String? {
        let u = text.utf8
        guard u.count > cap else { return nil }
        let end = u.index(u.startIndex, offsetBy: cap)
        let window = u[..<end]
        let half = u.index(u.startIndex, offsetBy: cap / 2)
        var cut = end
        if let nl = window.lastIndex(of: 0x0A), nl >= half {
            cut = nl
            // A blank line just before it: the paragraph's end.
            let prev = u.index(before: nl)
            if prev > half, u[prev] == 0x0A { cut = prev }
        } else {
            while cut > u.startIndex, u[cut] & 0xC0 == 0x80 { cut = u.index(before: cut) }
        }
        return String(text[..<cut]).trimmingCharacters(in: .newlines)
    }

    /// `text` in pieces of about `max` bytes for a lazy stack: split at blank
    /// lines outside fenced code; a long fence is closed and reopened, and a
    /// line longer than a piece is cut at a character.
    static func pieces(_ text: String, max: Int = piece) -> [String] {
        var out: [String] = []
        var cur = ""
        var fence: Substring? = nil
        var opener = ""
        func flush() {
            let t = cur.trimmingCharacters(in: .newlines)
            if !t.isEmpty { out.append(t) }
            cur = ""
        }
        for line in text.split(separator: "\n", omittingEmptySubsequences: false) {
            let mark = fenceMark(line)
            if let f = fence {
                if let m = mark, m.first == f.first, m.count >= f.count, line.drop(while: { $0 == " " }).count == m.count {
                    cur += line + "\n"
                    fence = nil
                    continue
                }
                if cur.utf8.count >= 4 * max {
                    cur += f + "\n"
                    flush()
                    cur = opener + "\n"
                }
                for part in split(line, max: max) {
                    if part.utf8.count >= max, cur.utf8.count > opener.utf8.count + 1 {
                        cur += f + "\n"
                        flush()
                        cur = opener + "\n"
                    }
                    cur += part + "\n"
                }
                continue
            }
            if let m = mark {
                fence = m
                opener = String(line)
                cur += line + "\n"
                continue
            }
            if line.allSatisfy({ $0 == " " || $0 == "\t" }) {
                if cur.utf8.count >= max { flush() } else { cur += "\n" }
                continue
            }
            if cur.utf8.count >= 2 * max { flush() }
            for part in split(line, max: max) {
                if cur.utf8.count + part.utf8.count > 3 * max { flush() }
                cur += part + "\n"
            }
        }
        if let f = fence, !cur.isEmpty { cur += f + "\n" }
        flush()
        return out
    }

    /// The run of ``` or ~~~ (three or more) that opens or closes a fence.
    static func fenceMark(_ line: Substring) -> Substring? {
        let t = line.drop(while: { $0 == " " })
        guard let c = t.first, c == "`" || c == "~" else { return nil }
        let run = t.prefix(while: { $0 == c })
        return run.count >= 3 ? run : nil
    }

    private static func split(_ line: Substring, max: Int) -> [Substring] {
        guard line.utf8.count > max else { return [line] }
        var parts: [Substring] = []
        var rest = line
        while rest.utf8.count > max {
            var i = rest.utf8.index(rest.startIndex, offsetBy: max)
            while i > rest.startIndex, rest.utf8[i] & 0xC0 == 0x80 { i = rest.utf8.index(before: i) }
            parts.append(rest[..<i])
            rest = rest[i...]
        }
        if !rest.isEmpty { parts.append(rest) }
        return parts
    }

    static func size(_ s: String) -> String {
        ByteCountFormatter.string(fromByteCount: Int64(s.utf8.count), countStyle: .file)
    }
}

/// The line under a message cut to its head.
struct LongTextNote: View {
    let full: String
    let shown: String
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("This message is long; showing the first \(LongText.size(shown)) of \(LongText.size(full)).")
                .font(.footnote)
                .foregroundStyle(.secondary)
            Button { open = true } label: { Text("Open full text").underline() }
                .font(.footnote.weight(.medium))
                .foregroundStyle(Theme.accent)
                .buttonStyle(.plain)
        }
        .sheet(isPresented: $open) { LongTextSheet(text: full) }
    }
}

/// All of a long message, laid out a piece at a time as it scrolls in.
struct LongTextSheet: View {
    let text: String
    private let pieces: [String]
    @Environment(\.dismiss) private var dismiss
    @State private var copied = false

    init(text: String) {
        self.text = text
        pieces = LongText.pieces(text)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 10) {
                    ForEach(pieces.indices, id: \.self) { i in
                        MarkdownText(text: pieces[i])
                    }
                }
                .padding(.horizontal, 18)
                .padding(.vertical, 12)
            }
            .navigationTitle(Text("Full text"))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        UIPasteboard.general.string = text
                        copied = true
                    } label: {
                        if copied {
                            Label("Copied", systemImage: "checkmark")
                        } else {
                            Label("Copy", systemImage: "doc.on.doc")
                        }
                    }
                }
            }
        }
    }
}
