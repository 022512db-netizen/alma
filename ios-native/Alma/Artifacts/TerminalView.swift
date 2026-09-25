// The Terminal tab: the Mac's PTYs for this thread, mirrored on the phone.
// Each session is a socket to `/ws/terminal/<id>`; the Mac's output is fed
// to a SwiftTerm emulator laid out at the Mac's own grid (cols × rows), and
// keystrokes go back as input. The phone never resizes the PTY: the grid
// belongs to the Mac's own terminal, so a phone attaching must not reflow
// what the desktop user is looking at.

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
                    Text("Open one here and it opens on your Mac too, in this project.")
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

/// Hosts the emulator in a scroll view so a Mac grid wider than the phone
/// pans sideways instead of reflowing. The grid is laid out at exactly the
/// Mac's cols × rows in the chosen monospaced face, sized to fit the width
/// when it can.
private struct TerminalHost: UIViewRepresentable {
    let session: TerminalSessionInfo
    let api: AlmaAPI
    let state: TerminalSessionState

    func makeUIView(context: Context) -> TerminalHostView {
        let v = TerminalHostView(cols: session.cols, rows: session.rows)
        v.terminal.terminalDelegate = context.coordinator
        context.coordinator.attach(v.terminal)
        context.coordinator.connect(sessionId: session.id, api: api, state: state)
        return v
    }

    func updateUIView(_ v: TerminalHostView, context: Context) {
        v.setGrid(cols: session.cols, rows: session.rows)
    }

    static func dismantleUIView(_ v: TerminalHostView, coordinator: Coordinator) {
        coordinator.disconnect()
    }

    func makeCoordinator() -> Coordinator { Coordinator() }

    @MainActor
    final class Coordinator: NSObject, TerminalViewDelegate {
        private weak var terminal: MirrorTerminalView?
        private var socket: (any BackendSocket)?
        private var loop: Task<Void, Never>?
        private var ended = false

        func attach(_ t: MirrorTerminalView) { terminal = t }

        func connect(sessionId: String, api: AlmaAPI, state: TerminalSessionState) {
            loop = Task { [weak self] in
                var attempt = 0
                while !Task.isCancelled {
                    guard let self, !self.ended else { return }
                    do {
                        let s = try await api.backend.socket(path: "/ws/terminal/\(sessionId)")
                        self.socket = s
                        attempt = 0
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
                    terminal?.feed(text: data)
                }
                if state.note != nil { state.note = nil }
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

        private func sendInput(_ text: String) {
            guard let socket, !ended else { return }
            let msg: JSONValue = ["type": "input", "data": .string(text)]
            let prev = sendChain
            sendChain = Task {
                await prev?.value
                try? await socket.send(text: msg.text)
            }
        }

        // MARK: TerminalViewDelegate

        nonisolated func send(source: TerminalView, data: ArraySlice<UInt8>) {
            let text = String(decoding: data, as: UTF8.self)
            Task { @MainActor in self.sendInput(text) }
        }

        nonisolated func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
            // Never: the grid is the Mac's. The host view forces it back.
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

/// Pans a grid that does not fit; sizes the font so it fits when it can.
final class TerminalHostView: UIScrollView {
    let terminal: MirrorTerminalView
    private var cols: Int
    private var rows: Int
    private var face = TerminalFont.current
    private let inset: CGFloat = 8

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
        let avail = bounds.width - inset * 2
        guard avail > 0 else { return }
        // Largest size whose grid fits the width; floor at 10 pt and pan.
        var size: CGFloat = 15
        while size > 10, MirrorTerminalView.cell(for: size, face: face).width * CGFloat(cols) > avail { size -= 0.5 }
        terminal.applyFont(size: size, face: face)
        let cell = MirrorTerminalView.cell(for: size, face: face)
        // Half a point of slack so Int(width / cell) lands on the grid, not one short.
        let w = cell.width * CGFloat(cols) + 0.5
        let h = cell.height * CGFloat(rows) + 0.5
        let x = max(inset, (bounds.width - w) / 2)
        let frame = CGRect(x: x, y: inset, width: w, height: h)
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

/// A SwiftTerm view pinned to the Mac's grid: whenever a layout pass would
/// pick another size from its bounds, it is put back.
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
            // program set (cursor keys, alt screen), and this is only a grid fix.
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
