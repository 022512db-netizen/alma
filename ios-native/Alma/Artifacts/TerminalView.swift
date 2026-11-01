// The Terminal tab: the Mac's PTYs for this thread, mirrored on the phone.
// Each session is a socket to `/ws/terminal/<id>`; the Mac's output is fed
// to a SwiftTerm emulator and keystrokes go back as input. Sizing is tmux's:
// the phone reports the grid that fits its screen (`resize`), the server
// runs the PTY at the smallest grid any attached client asked for and tells
// everyone (`terminal_resize`), so lines wrap to the phone while it is
// looking and the Mac's own size comes back when it leaves. The emulator's
// grid is always the server's answer, never a guess from the phone's bounds.

import SwiftUI
import UIKit
import SwiftTerm

struct TerminalTabView: View {
    let ws: WorkspaceModel

    var body: some View {
        Group {
            if ws.workspaceMissing || ws.workspaceId == nil {
                ContentUnavailableView("No project", systemImage: "folder.badge.questionmark",
                                       description: Text("This chat isn't in a project, so there is nowhere to open a terminal."))
            } else if !ws.terminalsLoaded {
                ProgressView()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if ws.terminals.isEmpty {
                ContentUnavailableView {
                    Label("No terminals", systemImage: "terminal")
                } description: {
                    Text("Open one here and it opens on your computer too, in this project.")
                } actions: {
                    Button("New Terminal") {
                        Haptics.selection()
                        Task { await ws.createTerminal() }
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(Theme.accent)
                }
            } else {
                VStack(spacing: 0) {
                    WorkspaceTabStrip(
                        tabs: ws.terminals.map { StripTab(id: $0.id, title: $0.name, symbol: "terminal") },
                        activeId: ws.activeTerminal?.id ?? "",
                        onSelect: { ws.activeTerminalId = $0 },
                        onClose: { id in Task { await ws.closeTerminal(id) } },
                        onAdd: { Task { await ws.createTerminal() } }
                    )
                    Divider().overlay(Theme.Surface.separator)
                    if let session = ws.activeTerminal, let api = ws.api {
                        TerminalSessionView(session: session, api: api)
                            .id(session.id)
                    }
                }
            }
        }
        .background(Theme.Surface.background)
        .task(id: ws.workspaceId) { await ws.loadTerminals() }
    }
}

// MARK: - One session

struct TerminalSessionView: View {
    let session: TerminalSessionInfo
    let api: AlmaAPI
    @State private var state = TerminalSessionState()

    var body: some View {
        ZStack(alignment: .bottom) {
            // The host keeps its bounds under the keyboard and measures the
            // overlap itself (TerminalHostView.keyboardOverlap): the grid
            // stops above the keyboard without the sheet's content jumping.
            TerminalHost(session: session, api: api, state: state)
                .ignoresSafeArea(.keyboard, edges: .bottom)
            if let note = state.note {
                Text(note)
                    .font(.footnote)
                    .foregroundStyle(Theme.Text.secondary)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
                    .background(Theme.Surface.composer, in: Capsule())
                    .padding(.bottom, 12)
                    .transition(.opacity)
            }
        }
        .animation(.easeOut(duration: 0.2), value: state.note)
    }
}

@MainActor @Observable
final class TerminalSessionState {
    /// "Session ended" / "Reconnecting…" shown over the grid.
    var note: String?
}

/// Hosts the emulator in a scroll view. The grid is the server's (the
/// session's at first, then every `terminal_resize`); the host reports the
/// grid its bounds fit and pans only while the server's is still wider.
private struct TerminalHost: UIViewRepresentable {
    let session: TerminalSessionInfo
    let api: AlmaAPI
    let state: TerminalSessionState

    func makeUIView(context: Context) -> TerminalHostView {
        let v = TerminalHostView(cols: session.cols, rows: session.rows)
        v.terminal.terminalDelegate = context.coordinator
        context.coordinator.attach(v)
        context.coordinator.connect(sessionId: session.id, api: api, state: state)
        return v
    }

    func updateUIView(_ v: TerminalHostView, context: Context) {
        // The session snapshot's grid is only the first frame; the socket
        // has the live one.
    }

    static func dismantleUIView(_ v: TerminalHostView, coordinator: Coordinator) {
        coordinator.disconnect()
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    @MainActor
    final class Coordinator: NSObject, TerminalViewDelegate {
        private weak var host: TerminalHostView?
        private var terminal: MirrorTerminalView? { host?.terminal }
        private var socket: (any BackendSocket)?
        private var loop: Task<Void, Never>?
        private var ended = false
        /// The grid the phone fits, last reported (and re-sent on reconnect).
        private var fit: (cols: Int, rows: Int)?
        private var fitDebounce: Task<Void, Never>?

        func attach(_ v: TerminalHostView) {
            host = v
            v.onFit = { [weak self] cols, rows in self?.fitChanged(cols: cols, rows: rows) }
        }

        /// The bounds settled on a new grid (rotation, keyboard, font):
        /// report it once the layout passes stop, in the input order.
        private func fitChanged(cols: Int, rows: Int) {
            if let fit, fit.cols == cols, fit.rows == rows { return }
            fit = (cols, rows)
            fitDebounce?.cancel()
            fitDebounce = Task { [weak self] in
                try? await Task.sleep(for: .milliseconds(150))
                guard !Task.isCancelled, let self, let fit = self.fit else { return }
                self.sendResize(cols: fit.cols, rows: fit.rows)
            }
        }

        private func sendResize(cols: Int, rows: Int) {
            guard let socket, !ended else { return }
            let msg: JSONValue = ["type": "resize", "cols": .number(Double(cols)), "rows": .number(Double(rows))]
            let prev = sendChain
            sendChain = Task {
                await prev?.value
                try? await socket.send(text: msg.text)
            }
        }

        func connect(sessionId: String, api: AlmaAPI, state: TerminalSessionState) {
            loop = Task { [weak self] in
                var attempt = 0
                while !Task.isCancelled {
                    guard let self, !self.ended else { return }
                    do {
                        let s = try await api.backend.socket(path: "/ws/terminal/\(sessionId)")
                        self.socket = s
                        attempt = 0
                        if let fit = self.fit { self.sendResize(cols: fit.cols, rows: fit.rows) }
                        for await m in s.messages {
                            guard case .text(let text) = m, let json = JSONValue.parse(text) else { continue }
                            self.handle(json, state: state)
                            if self.ended { return }
                        }
                    } catch {
                        // fall through to the retry below
                    }
                    self.socket = nil
                    if Task.isCancelled || self.ended { return }
                    attempt += 1
                    state.note = "Reconnecting…"
                    try? await Task.sleep(for: .seconds(min(8, Double(attempt))))
                }
            }
        }

        func disconnect() {
            loop?.cancel()
            loop = nil
            if let s = socket { Task { await s.close() } }
            socket = nil
        }

        private func handle(_ json: JSONValue, state: TerminalSessionState) {
            switch json["type"]?.string {
            case "terminal_output":
                if let data = json["data"]?.string, !data.isEmpty {
                    terminal?.mirrorFeed(data)
                }
                if state.note != nil { state.note = nil }
            case "terminal_resize":
                if let cols = json["cols"]?.int, let rows = json["rows"]?.int, cols >= 2, rows >= 1 {
                    host?.setGrid(cols: cols, rows: rows)
                }
            case "terminal_exit":
                ended = true
                let code = json["exitCode"]?.int
                state.note = code.map { "Session ended (exit \($0))" } ?? "Session ended"
            case "terminal_killed":
                ended = true
                state.note = "Session ended"
            case "error":
                ended = true
                state.note = json["error"]?.string ?? "Terminal unavailable"
            default:
                break
            }
        }

        /// Keystrokes go out in the order they were typed: one chained
        /// task, never a task per key (those interleave).
        private var sendChain: Task<Void, Never>?
        /// Typed while a send was still going out; leaves as one message.
        private var pendingInput = ""
        private var flushingInput = false

        /// One message per key, each waiting for the last, paced typing at
        /// one key per round trip: on a slow link, five seconds of typing
        /// came out a character at a time long after (Discord: ylorn). Keys
        /// typed while a send is in flight now go together in the next one,
        /// still in order.
        private func sendInput(_ text: String) {
            guard socket != nil, !ended else { return }
            pendingInput += text
            guard !flushingInput else { return }
            flushingInput = true
            let prev = sendChain
            sendChain = Task { [weak self] in
                await prev?.value
                while let self, let socket = self.socket, !self.ended, !self.pendingInput.isEmpty {
                    let batch = self.pendingInput
                    self.pendingInput = ""
                    let msg: JSONValue = ["type": "input", "data": .string(batch)]
                    try? await socket.send(text: msg.text)
                }
                self?.flushingInput = false
            }
        }

        // MARK: TerminalViewDelegate

        nonisolated func send(source: TerminalView, data: ArraySlice<UInt8>) {
            let text = String(decoding: data, as: UTF8.self)
            Task { @MainActor in self.sendInput(text) }
        }

        nonisolated func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
            // The grid is the server's; the host view forces it back. What
            // the phone fits goes up through `onFit`, not from here.
        }

        nonisolated func setTerminalTitle(source: TerminalView, title: String) {}
        nonisolated func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
        nonisolated func scrolled(source: TerminalView, position: Double) {}

        nonisolated func requestOpenLink(source: TerminalView, link: String, params: [String: String]) {
            guard let url = URL(string: link) else { return }
            Task { @MainActor in UIApplication.shared.open(url) }
        }

        nonisolated func bell(source: TerminalView) {
            Task { @MainActor in Haptics.impact(.light) }
        }

        nonisolated func clipboardCopy(source: TerminalView, content: Data) {
            let s = String(decoding: content, as: UTF8.self)
            Task { @MainActor in UIPasteboard.general.string = s }
        }

        nonisolated func clipboardRead(source: TerminalView) -> Data? { nil }
        nonisolated func iTermContent(source: TerminalView, content: ArraySlice<UInt8>) {}
        nonisolated func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
    }
}

/// Lays the emulator out at the server's grid and reports the grid the
/// bounds fit. A server grid wider than the fit (the moment before the
/// server answers, or a Mac program that will not shrink) pans sideways.
final class TerminalHostView: UIScrollView {
    let terminal: MirrorTerminalView
    /// The grid the phone fits changed; the coordinator reports it.
    var onFit: ((Int, Int) -> Void)?
    private var cols: Int
    private var rows: Int
    private var face = TerminalFont.current
    private let inset: CGFloat = 8
    /// A phone-comfortable size; the grid adapts to the screen, not the font.
    private let fontSize: CGFloat = 13
    private var lastFit: (cols: Int, rows: Int)?
    /// Points of this view under the keyboard (or a hardware keyboard's
    /// accessory bar): the grid stops above it, so the rows being typed
    /// into are the rows on screen.
    private var keyboardOverlap: CGFloat = 0

    init(cols: Int, rows: Int) {
        self.cols = cols
        self.rows = rows
        terminal = MirrorTerminalView(cols: cols, rows: rows)
        super.init(frame: .zero)
        alwaysBounceVertical = false
        alwaysBounceHorizontal = false
        showsVerticalScrollIndicator = false
        keyboardDismissMode = .interactive
        contentInsetAdjustmentBehavior = .never
        addSubview(terminal)
        applyColors()
        NotificationCenter.default.addObserver(self, selector: #selector(fontChanged), name: TerminalFont.changed, object: nil)
        NotificationCenter.default.addObserver(self, selector: #selector(schemeChanged), name: TerminalScheme.changed, object: nil)
        NotificationCenter.default.addObserver(self, selector: #selector(keyboardChanged(_:)), name: UIResponder.keyboardWillChangeFrameNotification, object: nil)
        NotificationCenter.default.addObserver(self, selector: #selector(keyboardHidden), name: UIResponder.keyboardWillHideNotification, object: nil)
    }

    @objc private func keyboardChanged(_ n: Notification) {
        guard let window, let end = (n.userInfo?[UIResponder.keyboardFrameEndUserInfoKey] as? NSValue)?.cgRectValue else { return }
        let mine = convert(bounds, to: window)
        let kb = window.convert(end, from: nil)
        // Off the bottom of the screen means going away.
        let overlap = kb.minY >= window.bounds.maxY ? 0 : max(0, mine.maxY - max(kb.minY, mine.minY))
        setKeyboardOverlap(overlap)
    }

    @objc private func keyboardHidden() { setKeyboardOverlap(0) }

    private func setKeyboardOverlap(_ v: CGFloat) {
        guard v != keyboardOverlap else { return }
        keyboardOverlap = v
        setNeedsLayout()
    }

    @objc private func schemeChanged() { applyColors() }

    @objc private func fontChanged() {
        face = TerminalFont.current
        setNeedsLayout()
    }

    required init?(coder: NSCoder) { fatalError() }

    func setGrid(cols: Int, rows: Int) {
        guard cols != self.cols || rows != self.rows else { return }
        self.cols = cols
        self.rows = rows
        terminal.setGrid(cols: cols, rows: rows)
        setNeedsLayout()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        let availW = bounds.width - inset * 2
        let availH = bounds.height - inset * 2 - keyboardOverlap
        guard availW > 0, availH > 0 else { return }
        terminal.applyFont(size: fontSize, face: face)
        let cell = MirrorTerminalView.cell(for: fontSize, face: face)
        // What this screen fits, for the server to run the PTY at (or
        // smaller, if someone else attached fits less).
        let fit = (cols: max(2, Int(availW / cell.width)), rows: max(1, Int(availH / cell.height)))
        if lastFit == nil || lastFit! != fit {
            lastFit = fit
            onFit?(fit.cols, fit.rows)
        }
        // Half a point of slack so Int(width / cell) lands on the grid, not one short.
        let w = cell.width * CGFloat(cols) + 0.5
        let h = cell.height * CGFloat(rows) + 0.5
        let frame = CGRect(x: inset, y: inset, width: w, height: h)
        if terminal.frame != frame { terminal.frame = frame }
        contentSize = CGSize(width: max(bounds.width, w + inset * 2), height: max(bounds.height, h + inset * 2))
    }

    override func traitCollectionDidChange(_ previous: UITraitCollection?) {
        super.traitCollectionDidChange(previous)
        if previous?.userInterfaceStyle != traitCollection.userInterfaceStyle { applyColors() }
    }

    private func applyColors() {
        let scheme = TerminalScheme.resolved(dark: traitCollection.userInterfaceStyle == .dark)
        backgroundColor = scheme.backgroundColor
        terminal.apply(scheme)
    }
}

/// A SwiftTerm view pinned to the server's grid: whenever a layout pass
/// would pick another size from its bounds, it is put back.
final class MirrorTerminalView: TerminalView {
    private var wantedCols: Int
    private var wantedRows: Int
    private var fontKey = ""

    init(cols: Int, rows: Int) {
        wantedCols = cols
        wantedRows = rows
        super.init(frame: CGRect(x: 0, y: 0, width: 320, height: 200))
        autocorrectionType = .no
        autocapitalizationType = .none
        smartQuotesType = .no
        smartDashesType = .no
        smartInsertDeleteType = .no
    }

    required init?(coder: NSCoder) { fatalError() }

    func setGrid(cols: Int, rows: Int) {
        wantedCols = cols
        wantedRows = rows
        enforceGrid()
    }

    /// Feed Mac output through the view (which schedules SwiftTerm's
    /// repaint) and resync the scroll offset. `clear` (ESC[3J) trims the
    /// scrollback without a scroll event, so SwiftTerm leaves the
    /// UIScrollView offset pointing past the shrunken content and the screen
    /// goes blank until the user swipes. `scrolled` recomputes contentSize
    /// and re-pins the offset (it is what SwiftTerm itself calls after a
    /// real scroll, so following/frozen state is preserved).
    func mirrorFeed(_ text: String) {
        feed(text: text)
        let t = getTerminal()
        scrolled(source: t, yDisp: t.buffer.yDisp)
    }

    func applyFont(size: CGFloat, face: TerminalFont) {
        let key = "\(face.rawValue)@\(size)"
        guard key != fontKey else { return }
        fontKey = key
        font = face.uiFont(size: size)
    }

    private var schemeId = ""

    /// Paints the scheme: page colours, caret, selection and the 16-colour
    /// palette the Mac's terminal shows for the same theme.
    func apply(_ scheme: TerminalScheme) {
        guard scheme.id != schemeId else { return }
        schemeId = scheme.id
        nativeBackgroundColor = scheme.backgroundColor
        nativeForegroundColor = scheme.foregroundColor
        caretColor = scheme.foregroundColor
        caretTextColor = scheme.backgroundColor
        selectedTextBackgroundColor = scheme.selectionColor
        installColors(scheme.ansi.map { hex in
            SwiftTerm.Color(red8: UInt16((hex >> 16) & 0xff), green8: UInt16((hex >> 8) & 0xff), blue8: UInt16(hex & 0xff))
        })
        keyboardAppearance = scheme.isDark ? .dark : .light
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        enforceGrid()
    }

    /// Replies the emulator generates on its own (device attributes, XTVERSION,
    /// cursor reports, colour queries) are the Mac's xterm's to give. Mirrored
    /// here they would be typed into the shell as a second answer — the
    /// "|SwiftTerm 1.20.0" garbage on the prompt. Only keystrokes go up.
    override func send(source: Terminal, data: ArraySlice<UInt8>) {}

    private func enforceGrid() {
        let t = getTerminal()
        if t.cols != wantedCols || t.rows != wantedRows {
            // Not TerminalView.resize: that soft-resets the modes the Mac's
            // program set (cursor keys, alt screen); the PTY already got
            // the real resize from the server.
            t.resize(cols: wantedCols, rows: wantedRows)
            sizeChanged(source: t)
        }
    }

    /// The cell SwiftTerm will use for this font size (its own formula, so
    /// the host can size the grid before the view lays out).
    static func cell(for size: CGFloat, face: TerminalFont) -> CGSize {
        let f = face.uiFont(size: size)
        let scale = UIScreen.main.scale
        let width = "W".size(withAttributes: [.font: f]).width
        let height = ceil(f.ascender - f.descender + f.leading)
        return CGSize(width: max(1, (width * scale).rounded() / scale),
                      height: max(1, ceil(height * scale) / scale))
    }
}
