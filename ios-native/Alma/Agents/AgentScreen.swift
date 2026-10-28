// What an agent pane shows on the Mac: its terminal screen with colors,
// and the numbered choices of a prompt waiting for an answer.

import SwiftUI

/// Turns terminal output with SGR escapes into styled text. Other escape
/// sequences (cursor moves, OSC titles) are dropped.
enum ANSIText {
    private struct Style: Equatable {
        var fg: Color?
        var bg: Color?
        var bold = false
        var dim = false
        var italic = false
        var underline = false
        var inverse = false
    }

    static func parse(_ input: String) -> AttributedString {
        var out = AttributedString()
        var style = Style()
        var run = ""
        let scalars = Array(input.unicodeScalars)
        var i = 0

        func flush() {
            guard !run.isEmpty else { return }
            var piece = AttributedString(run)
            var fg = style.fg
            var bg = style.bg
            if style.inverse { (fg, bg) = (bg ?? Theme.Surface.background, fg ?? Theme.Text.primary) }
            if let fg { piece.foregroundColor = style.dim ? fg.opacity(0.6) : fg } else if style.dim { piece.foregroundColor = Theme.Text.secondary }
            if let bg { piece.backgroundColor = bg }
            if style.bold { piece.inlinePresentationIntent = .stronglyEmphasized }
            if style.italic { piece.inlinePresentationIntent = (piece.inlinePresentationIntent ?? []).union(.emphasized) }
            if style.underline { piece.underlineStyle = .single }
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
                        params.unicodeScalars.append(scalars[j])
                        j += 1
                    }
                    if j < scalars.count, scalars[j] == "m" {
                        flush()
                        apply(params, to: &style)
                    }
                    i = j + 1
                    continue
                }
                if next == "]" {
                    // OSC: skip to BEL or ST.
                    var j = i + 2
                    while j < scalars.count, scalars[j] != "\u{07}", !(scalars[j] == "\u{1B}" && j + 1 < scalars.count && scalars[j + 1] == "\\") { j += 1 }
                    i = j < scalars.count && scalars[j] == "\u{07}" ? j + 1 : j + 2
                    continue
                }
                i += 2
                continue
            }
            if c == "\r" { i += 1; continue }
            run.unicodeScalars.append(c)
            i += 1
        }
        flush()
        return out
    }

    /// The text without any escape sequences.
    static func strip(_ input: String) -> String { String(parse(input).characters) }

    private static func apply(_ params: String, to s: inout Style) {
        let codes = params.isEmpty ? [0] : params.split(separator: ";", omittingEmptySubsequences: false).map { Int($0) ?? 0 }
        var k = 0
        while k < codes.count {
            let c = codes[k]
            switch c {
            case 0: s = Style()
            case 1: s.bold = true
            case 2: s.dim = true
            case 3: s.italic = true
            case 4: s.underline = true
            case 7: s.inverse = true
            case 22: s.bold = false; s.dim = false
            case 23: s.italic = false
            case 24: s.underline = false
            case 27: s.inverse = false
            case 30...37: s.fg = basic(c - 30, bright: false)
            case 90...97: s.fg = basic(c - 90, bright: true)
            case 39: s.fg = nil
            case 40...47: s.bg = basic(c - 40, bright: false)
            case 100...107: s.bg = basic(c - 100, bright: true)
            case 49: s.bg = nil
            case 38, 48:
                var color: Color?
                if k + 2 < codes.count, codes[k + 1] == 5 {
                    color = indexed(codes[k + 2])
                    k += 2
                } else if k + 4 < codes.count, codes[k + 1] == 2 {
                    color = Color(red: Double(codes[k + 2]) / 255, green: Double(codes[k + 3]) / 255, blue: Double(codes[k + 4]) / 255)
                    k += 4
                }
                if c == 38 { s.fg = color } else { s.bg = color }
            default: break
            }
            k += 1
        }
    }

    private static let palette: [(Double, Double, Double)] = [
        (0.0, 0.0, 0.0), (0.80, 0.24, 0.24), (0.30, 0.69, 0.31), (0.80, 0.65, 0.20),
        (0.25, 0.47, 0.85), (0.69, 0.35, 0.78), (0.24, 0.66, 0.73), (0.80, 0.80, 0.80),
    ]
    private static let brightPalette: [(Double, Double, Double)] = [
        (0.45, 0.45, 0.45), (0.95, 0.40, 0.40), (0.45, 0.85, 0.45), (0.95, 0.85, 0.40),
        (0.45, 0.65, 0.98), (0.85, 0.50, 0.92), (0.40, 0.85, 0.90), (1.0, 1.0, 1.0),
    ]

    private static func basic(_ n: Int, bright: Bool) -> Color {
        // Black and white follow the appearance, so text stays readable in both.
        if n == 7 && !bright { return Theme.Text.primary }
        if n == 0 && !bright { return Theme.Text.secondary }
        let (r, g, b) = (bright ? brightPalette : palette)[n]
        return Color(red: r, green: g, blue: b)
    }

    private static func indexed(_ n: Int) -> Color {
        switch n {
        case 0..<8: return basic(n, bright: false)
        case 8..<16: return basic(n - 8, bright: true)
        case 16..<232:
            let v = n - 16
            let steps = [0.0, 95, 135, 175, 215, 255].map { $0 / 255 }
            return Color(red: steps[v / 36], green: steps[(v / 6) % 6], blue: steps[v % 6])
        case 232..<256:
            return Color(white: Double(8 + (n - 232) * 10) / 255)
        default: return Theme.Text.primary
        }
    }
}

extension String {
    func trimmingTrailingBlankLines() -> String {
        var lines = components(separatedBy: "\n")
        while let last = lines.last, ANSIText.strip(last).trimmingCharacters(in: .whitespaces).isEmpty { lines.removeLast() }
        return lines.joined(separator: "\n")
    }

    /// Shortens runs of rule characters (───) so no line is wider than
    /// `columns`. A separator drawn across the Mac's pane would otherwise
    /// wrap onto a second line on the phone.
    func fittingRules(to columns: Int) -> String {
        components(separatedBy: "\n").map { line in
            var excess = ANSIText.strip(line).count - columns
            guard excess > 0 else { return line }
            var out = line
            for run in out.matches(of: /[─━═]{4,}/).reversed() where excess > 0 {
                let cut = min(excess, run.output.count - 1)
                out.replaceSubrange(run.range, with: String(repeating: run.output.first!, count: run.output.count - cut))
                excess -= cut
            }
            return out
        }.joined(separator: "\n")
    }
}

/// Terminal output laid out at the phone's width: long lines wrap instead
/// of scrolling sideways, and it reflows on rotation and pinch-to-zoom. The
/// pane on the Mac keeps its own width, so a TUI's own layout can't change.
struct TerminalText: View {
    let raw: String
    var fontSize: CGFloat = 12
    @State private var width: CGFloat = 0

    var body: some View {
        Text(ANSIText.parse(width > 0 ? raw.fittingRules(to: columns) : raw))
            .font(.terminalFace(size: fontSize))
            .textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: .leading)
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
    }

    private var columns: Int {
        let advance = ("0" as NSString).size(withAttributes: [.font: TerminalFont.current.uiFont(size: fontSize)]).width
        return max(1, Int(width / max(advance, 1)))
    }
}

/// The choices a blocked agent offers on screen, such as Claude Code's
/// permission prompt:
///
///     Do you want to proceed?
///     ❯ 1. Yes
///       2. Yes, and don't ask again for this command
///       3. No, and tell Claude what to do differently (esc)
struct PendingPrompt: Equatable, Sendable {
    struct Option: Equatable, Sendable, Identifiable {
        var number: String
        var label: String
        var selected: Bool
        var id: String { number }
    }

    var question: String?
    var options: [Option]

    private static let frame = CharacterSet(charactersIn: "│┃║ ").union(.whitespaces)

    /// The last numbered list (1, 2, …) on screen, and the line above it.
    static func parse(_ screen: String) -> PendingPrompt? {
        let lines = screen.components(separatedBy: "\n").suffix(40).map { $0.trimmingCharacters(in: frame) }
        let pattern = /^([❯›>]\s*)?(\d{1,2})[.)]\s+(.+)$/
        var best: (start: Int, options: [Option])?
        var current: [Option] = []
        var start = 0
        for (i, line) in lines.enumerated() {
            guard let m = line.wholeMatch(of: pattern) else { continue }
            let n = String(m.output.2)
            if n == "1" {
                current = []
                start = i
            } else if n != String(current.count + 1) {
                current = []
                continue
            }
            current.append(Option(number: n, label: String(m.output.3), selected: m.output.1 != nil))
            if current.count >= 2 { best = (start, current) }
        }
        guard let best else { return nil }
        let question = lines[..<best.start].reversed().first { line in
            !line.isEmpty && !line.allSatisfy { "─━═╭╮╰╯".contains($0) }
        }
        return PendingPrompt(question: question, options: best.options)
    }
}

extension Font {
    /// The terminal face chosen in Settings, so prompt icons and powerline
    /// glyphs from the Mac draw instead of boxing out.
    static func terminalFace(size: CGFloat) -> Font { Font(TerminalFont.current.uiFont(size: size)) }
}

/// What a pane shows, refreshed while on screen. For shells and agents
/// without a transcript.
struct AgentScreenView: View {
    let agents: AgentsModel
    let pane: HerdrPane
    @State private var text = ""
    @State private var fontSize: CGFloat = 12
    @State private var pinchBase: CGFloat?
    @State private var line = ""

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.vertical) {
                TerminalText(raw: text, fontSize: fontSize)
                    .padding(12)
                Color.clear.frame(height: 1).id("end")
            }
            .defaultScrollAnchor(.bottom)
            .onChange(of: text) { _, _ in proxy.scrollTo("end", anchor: .bottom) }
            .background(Theme.Surface.background)
            .gesture(
                MagnifyGesture()
                    .onChanged { value in
                        let base = pinchBase ?? fontSize
                        pinchBase = base
                        fontSize = min(22, max(7, base * value.magnification))
                    }
                    .onEnded { _ in pinchBase = nil }
            )
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            VStack(spacing: 8) {
                AgentKeyStrip { keys in Task { try? await agents.sendKeys(pane, keys) } }
                HStack(spacing: 8) {
                    TextField("Type a command", text: $line)
                        .font(.body.monospaced())
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .submitLabel(.send)
                        .onSubmit(send)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 9)
                        .background(Theme.Surface.composer, in: RoundedRectangle(cornerRadius: Theme.Radius.composer, style: .continuous))
                    Button(action: send) {
                        Image(systemName: "return")
                            .font(.body.weight(.semibold))
                            .foregroundStyle(Theme.Palette.primaryForeground)
                            .frame(width: 36, height: 36)
                            .background(Theme.accent, in: Circle())
                    }
                    .buttonStyle(.pressable)
                    .accessibilityLabel("Send")
                }
                .padding(.horizontal, 12)
            }
            .padding(.vertical, 8)
            .background(Theme.Surface.background)
            .overlay(alignment: .top) { Rectangle().fill(Theme.Surface.separator).frame(height: 0.5) }
        }
        .task(id: pane.id) {
            while !Task.isCancelled {
                if let raw = try? await agents.screen(pane, ansi: true) {
                    let trimmed = raw.trimmingTrailingBlankLines()
                    if trimmed != text { text = trimmed }
                }
                try? await Task.sleep(for: .milliseconds(agents.snapshot.pane(pane.id)?.agentStatus == .working ? 700 : 1400))
            }
        }
    }

    private func send() {
        let typed = line
        line = ""
        Task {
            if !typed.isEmpty { try? await agents.sendText(pane, typed) }
            try? await agents.sendKeys(pane, ["enter"])
        }
    }
}

/// Keys a terminal agent needs that a phone keyboard lacks.
struct AgentKeyStrip: View {
    let send: ([String]) -> Void

    private static let keys: [(label: String, keys: [String])] = [
        ("esc", ["esc"]), ("⌃C", ["ctrl+c"]), ("⇧⇥", ["shift+tab"]), ("⇥", ["tab"]),
        ("↑", ["up"]), ("↓", ["down"]), ("←", ["left"]), ("→", ["right"]), ("⏎", ["enter"]), ("⌫", ["backspace"]),
    ]

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                ForEach(Self.keys, id: \.label) { key in
                    Button {
                        Haptics.impact(.light)
                        send(key.keys)
                    } label: {
                        Text(key.label)
                            .font(.footnote.monospaced().weight(.medium))
                            .foregroundStyle(Theme.Text.primary)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 7)
                            .background(Theme.Surface.composer, in: Capsule())
                    }
                    .buttonStyle(.pressable)
                }
            }
            .padding(.horizontal, 12)
        }
    }
}
