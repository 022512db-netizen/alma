// The laptop layout's keyboard: a whole computer keyboard on the bottom
// half of a half-folded phone. Keys go over the moment they are touched
// (as a real key does), light up at once with no animation, and the held
// ones repeat. ⇧ ⌃ ⌥ ⌘ are the keyboard bar's sticky modifiers (one tap for
// the next key, a second to lock); fn works the same way and turns the
// number row into F1–F12, ⌫ into ⌦ and the arrows into Home/End/Page keys.

import SwiftUI
import UIKit

// MARK: - Keys

struct ScreenLaptopKey: Identifiable, Equatable {
    enum Action: Equatable {
        /// A key in the helper's spelling ("q", "Enter", "up").
        case send(String)
        case modifier(ScreenModifier)
        case fn
    }

    let id: String
    let label: String
    let action: Action
    var width: CGFloat = 1
    /// What the cap reads with ⇧ held.
    var shifted: String?
    var symbol: String?
    /// With fn held: what the key sends, and what it reads.
    var fnKey: String?
    var fnLabel: String?
    var fnSymbol: String?
    var repeats = false
    /// A word (esc, tab), set smaller than a character.
    var word = false

    /// What a press sends, or nil for a modifier.
    func name(fn: Bool) -> String? {
        guard case .send(let key) = action else { return nil }
        return fn ? (fnKey ?? key) : key
    }

    func caption(fn: Bool, shift: Bool) -> String {
        if fn, let fnLabel { return fnLabel }
        if shift, let shifted { return shifted }
        return label
    }

    /// The cap's symbol, if it shows one rather than words.
    func glyph(fn: Bool) -> String? {
        guard fn, fnKey != nil else { return symbol }
        return fnSymbol ?? (fnLabel == nil ? symbol : nil)
    }
}

enum ScreenLaptopKeys {
    /// Keys per row, in key widths: every row is this wide.
    static let rowUnits: CGFloat = 14.5

    private static func char(_ c: String, _ shifted: String? = nil, fn: Int? = nil) -> ScreenLaptopKey {
        ScreenLaptopKey(id: c, label: c.uppercased(), action: .send(c), shifted: shifted,
                        fnKey: fn.map { "f\($0)" }, fnLabel: fn.map { "F\($0)" })
    }

    private static func letters(_ s: String) -> [ScreenLaptopKey] { s.map { char(String($0)) } }

    private static func mod(_ m: ScreenModifier, _ id: String, width: CGFloat = 1) -> ScreenLaptopKey {
        ScreenLaptopKey(id: id, label: m.glyph, action: .modifier(m), width: width)
    }

    static let numbers: [ScreenLaptopKey] = {
        let digits = Array("1234567890").map(String.init)
        let shifts = Array("!@#$%^&*()").map(String.init)
        var row = [char("`", "~")]
        for (i, d) in digits.enumerated() { row.append(char(d, shifts[i], fn: i + 1)) }
        row.append(char("-", "_", fn: 11))
        row.append(char("=", "+", fn: 12))
        row.append(ScreenLaptopKey(id: "backspace", label: "delete", action: .send("Backspace"), width: 1.5,
                                   symbol: "delete.left", fnKey: "forwarddelete", fnSymbol: "delete.right", repeats: true))
        return row
    }()

    static let top: [ScreenLaptopKey] =
        [ScreenLaptopKey(id: "tab", label: "tab", action: .send("Tab"), width: 1.5, word: true)]
            + letters("qwertyuiop") + [char("[", "{"), char("]", "}"), char("\\", "|")]

    static let home: [ScreenLaptopKey] =
        [ScreenLaptopKey(id: "esc", label: "esc", action: .send("Escape"), width: 1.75, word: true)]
            + letters("asdfghjkl") + [char(";", ":"), char("'", "\"")]
            + [ScreenLaptopKey(id: "return", label: "return", action: .send("Enter"), width: 1.75, symbol: "return")]

    static let bottom: [ScreenLaptopKey] =
        [mod(.shift, "shift", width: 2.25)] + letters("zxcvbnm") + [char(",", "<"), char(".", ">"), char("/", "?")]
            + [mod(.shift, "shift.r", width: 2.25)]

    /// The last row up to the arrows, which take the last three widths.
    static let space: [ScreenLaptopKey] = [
        ScreenLaptopKey(id: "fn", label: "fn", action: .fn, word: true),
        mod(.ctrl, "ctrl"), mod(.opt, "opt"), mod(.cmd, "cmd", width: 1.25),
        ScreenLaptopKey(id: "space", label: "", action: .send("space"), width: 5, repeats: true),
        mod(.cmd, "cmd.r", width: 1.25), mod(.opt, "opt.r"),
    ]

    static func arrow(_ key: String, _ symbol: String, fn: String, fnLabel: String) -> ScreenLaptopKey {
        ScreenLaptopKey(id: key, label: key, action: .send(key), symbol: symbol, fnKey: fn, fnLabel: fnLabel, repeats: true)
    }

    static let left = arrow("left", "arrowtriangle.left.fill", fn: "home", fnLabel: "home")
    static let up = arrow("up", "arrowtriangle.up.fill", fn: "pageup", fnLabel: "pg up")
    static let down = arrow("down", "arrowtriangle.down.fill", fn: "pagedown", fnLabel: "pg dn")
    static let right = arrow("right", "arrowtriangle.right.fill", fn: "end", fnLabel: "end")
    static let arrowsWidth: CGFloat = 3

    static let rows: [[ScreenLaptopKey]] = [numbers, top, home, bottom, space]

    /// The row's width in key widths (the arrows counted on the last).
    static func units(_ row: [ScreenLaptopKey]) -> CGFloat {
        row.reduce(0) { $0 + $1.width } + (row == space ? arrowsWidth : 0)
    }
}

// MARK: - Metrics

/// How big the keys are in the bottom half, and whether a trackpad fits
/// under them.
struct ScreenLaptopMetrics: Equatable {
    var keyHeight: CGFloat
    var spacing: CGFloat
    /// One key width plus its spacing.
    var unit: CGFloat
    var keyboardWidth: CGFloat
    var top: CGFloat
    var gap: CGFloat
    var trackpad: CGSize?

    static let rows: CGFloat = 5

    init(size: CGSize) {
        let narrow = size.width < 500
        spacing = narrow ? 5 : 7
        let side: CGFloat = narrow ? 4 : 12
        keyboardWidth = max(0, min(size.width - 2 * side, ScreenLaptopKeys.rowUnits * 72))
        unit = (keyboardWidth + spacing) / ScreenLaptopKeys.rowUnits
        top = 8
        gap = 10
        let room = max(0, size.height - top - 8)
        let rowsSpacing = (Self.rows - 1) * spacing
        if room >= 250 {
            keyHeight = min(max((room * 0.66 - rowsSpacing) / Self.rows, 30), 54)
            let keys = keyHeight * Self.rows + rowsSpacing
            let left = room - keys - gap
            if left >= 56 {
                let width = min(keyboardWidth, max(220, keyboardWidth * 0.55))
                trackpad = CGSize(width: width, height: min(left, width * 0.62))
            }
        } else {
            keyHeight = min(max((room - rowsSpacing) / Self.rows, 20), 54)
        }
    }

    func width(_ units: CGFloat) -> CGFloat { units * unit - spacing }

    /// The room either side of the trackpad, within the keyboard's width.
    var padSide: CGFloat {
        trackpad.map { max(0, ((keyboardWidth - $0.width) / 2 - gap).rounded(.down)) } ?? 0
    }

    /// The least room beside the trackpad for the page's bar: two round
    /// buttons across and two down, 6 apart (a Duo's half leaves 88×95,
    /// 67 wide in the simulator's narrower window).
    static let barSide: CGFloat = 66

    /// The page's bar sits either side of the trackpad, off the lid.
    var holdsBar: Bool { padSide >= Self.barSide && (trackpad?.height ?? 0) >= Self.barSide }
}

// MARK: - Keyboard

struct ScreenLaptopKeyboard: View {
    let live: ScreenLiveModel
    let metrics: ScreenLaptopMetrics
    /// Lit up, row by row from the hinge (see ScreenLaptopBacklight).
    var lit = true

    /// fn, held the way the bar holds ⌘ ⌃ ⌥ ⇧.
    @State private var fn: ScreenModifiers.Hold?

    private static let haptic = UIImpactFeedbackGenerator(style: .light)

    var body: some View {
        let m = metrics
        VStack(spacing: m.spacing) {
            ForEach(Array(ScreenLaptopKeys.rows.enumerated()), id: \.offset) { i, row in
                HStack(spacing: m.spacing) {
                    ForEach(row) { k in cap(k, height: m.keyHeight) }
                    if i == ScreenLaptopKeys.rows.count - 1 { arrows }
                }
                .modifier(ScreenLaptopBacklight(lit: lit, order: i))
            }
        }
        .frame(width: m.keyboardWidth)
        .onAppear { Self.haptic.prepare() }
    }

    /// ◀ ▲▼ ▶: up and down share one key's height, as on a laptop.
    private var arrows: some View {
        let m = metrics
        let half = (m.keyHeight - 2) / 2
        return HStack(spacing: m.spacing) {
            cap(ScreenLaptopKeys.left, height: m.keyHeight)
            VStack(spacing: 2) {
                cap(ScreenLaptopKeys.up, height: half)
                cap(ScreenLaptopKeys.down, height: half)
            }
            cap(ScreenLaptopKeys.right, height: m.keyHeight)
        }
    }

    private func cap(_ k: ScreenLaptopKey, height: CGFloat) -> some View {
        let fnOn = fn != nil
        let shift = live.modifiers.held.contains(.shift)
        let hold: ScreenModifiers.Hold? = switch k.action {
        case .modifier(let mod): live.modifiers.hold(mod)
        case .fn: fn
        case .send: nil
        }
        let caption = k.caption(fn: fnOn, shift: shift)
        return ScreenLaptopKeyCap(width: metrics.width(k.width), height: height, hold: hold,
                                  repeats: k.repeats && k.name(fn: fnOn) != nil,
                                  onPress: { press(k) }, onRepeat: { repeatCombo(k) }) {
            if let glyph = k.glyph(fn: fnOn) {
                Image(systemName: glyph)
                    .font(.system(size: min(height * 0.36, 16), weight: .medium))
            } else {
                Text(caption)
                    .font(.system(size: Self.captionSize(caption, word: k.word, width: metrics.width(k.width), height: height),
                                  weight: k.word ? .medium : .regular))
                    .lineLimit(1)
                    .minimumScaleFactor(0.6)
            }
        }
        .accessibilityLabel(accessibilityName(k, caption: caption))
        .accessibilityValue(hold == .locked ? "Locked" : hold == .once ? "Held for the next key" : "")
        .accessibilityIdentifier("laptop.key.\(k.id)")
    }

    /// A character fills the cap; a word (esc, F10, home) is set smaller,
    /// and small enough to fit a narrow key whole.
    static func captionSize(_ caption: String, word: Bool, width: CGFloat, height: CGFloat) -> CGFloat {
        guard word || caption.count > 1 else { return min(height * 0.44, 20) }
        return min(height * 0.3, 14, (width - 4) / (CGFloat(caption.count) * 0.56))
    }

    private func accessibilityName(_ k: ScreenLaptopKey, caption: String) -> String {
        switch k.action {
        case .modifier(let mod): mod.name
        case .fn: "fn"
        case .send:
            switch k.id {
            case "space": String(localized: "Space")
            case "backspace": fn != nil ? String(localized: "Forward Delete") : String(localized: "Delete")
            case "return": String(localized: "Return")
            case "left", "right", "up", "down": k.name(fn: fn != nil) ?? k.id
            default: caption
            }
        }
    }

    private func press(_ k: ScreenLaptopKey) {
        Self.haptic.impactOccurred()
        switch k.action {
        case .modifier(let mod):
            live.modifiers.tap(mod)
        case .fn:
            fn = switch fn {
            case nil: .once
            case .once: .locked
            case .locked: nil
            }
        case .send:
            guard let name = k.name(fn: fn != nil) else { return }
            pending[k.id] = live.modifiers.isActive ? RemoteKeyMap.join(name, adding: live.modifiers.held) : name
            live.key(name)
            if fn == .once { fn = nil }
        }
    }

    /// The combo each repeating key sent when it went down: a held key
    /// repeats exactly that, though its one-shot modifiers let go.
    @State private var pending: [String: String] = [:]

    private func repeatCombo(_ k: ScreenLaptopKey) {
        guard let combo = pending[k.id] else { return }
        live.rawKey(combo)
    }
}

/// One key: goes over as the finger lands, lit at once while it is down,
/// and repeats if held. Modifiers show their hold the way the bar's do.
private struct ScreenLaptopKeyCap<Label: View>: View {
    let width: CGFloat
    let height: CGFloat
    let hold: ScreenModifiers.Hold?
    let repeats: Bool
    let onPress: () -> Void
    let onRepeat: () -> Void
    @ViewBuilder let label: () -> Label

    @State private var down = false
    @State private var repeater: Task<Void, Never>?

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: min(7, height * 0.2), style: .continuous)
        label()
            .foregroundStyle(hold == .locked ? Color.white : hold == .once ? Theme.accent : Theme.Text.primary)
            .frame(width: max(0, width), height: max(0, height))
            .background {
                shape.fill(fill)
            }
            .overlay {
                shape.strokeBorder(Theme.accent.opacity(hold == .once ? 0.6 : 0), lineWidth: 1)
            }
            .contentShape(shape)
            // Key feedback is instant: a press or a held modifier never
            // animates. Only those: a blanket `.transaction` here would also
            // stop the rows lighting up and going dark.
            .animation(nil, value: down)
            .animation(nil, value: hold)
            .gesture(
                DragGesture(minimumDistance: 0)
                    .onChanged { _ in
                        guard !down else { return }
                        down = true
                        onPress()
                        if repeats { startRepeat() }
                    }
                    .onEnded { _ in
                        down = false
                        repeater?.cancel()
                        repeater = nil
                    }
            )
            .onDisappear { repeater?.cancel() }
            .accessibilityElement(children: .ignore)
            .accessibilityAddTraits(.isButton)
            .accessibilityAction { onPress() }
    }

    private var fill: Color {
        if down { return Theme.Text.primary.opacity(0.32) }
        switch hold {
        case .locked: return Theme.accent
        case .once: return Theme.accent.opacity(0.16)
        case nil: return Theme.Surface.composer
        }
    }

    /// As a computer's keyboard does: a pause, then a steady stream.
    private func startRepeat() {
        repeater?.cancel()
        repeater = Task { @MainActor in
            try? await Task.sleep(for: .milliseconds(450))
            while !Task.isCancelled, down {
                onRepeat()
                try? await Task.sleep(for: .milliseconds(50))
            }
        }
    }
}
