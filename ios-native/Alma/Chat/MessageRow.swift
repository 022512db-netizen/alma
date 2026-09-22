import SwiftUI

struct MessageRow: View {
    let message: ChatMessage
    let isLast: Bool
    let generating: Bool

    var body: some View {
        switch message.role {
        case .user: UserRow(message: message, generating: generating)
        case .assistant: AssistantRow(message: message, streaming: isLast && generating, generating: generating)
        case .system: EmptyView()
        }
    }
}

private struct UserRow: View {
    let message: ChatMessage
    let generating: Bool
    @Environment(ThreadModel.self) private var thread: ThreadModel?

    private var files: [Part] { message.parts.filter { $0.kind == .file } }

    var body: some View {
        let parsed = MessageText.parse(message.plainText)
        HStack(alignment: .bottom) {
            Spacer(minLength: 48)
            VStack(alignment: .trailing, spacing: 6) {
                ForEach(files.filter { ($0.mediaType ?? "").hasPrefix("image/") }) { p in
                    RemoteImage(url: p.url ?? "", maxHeight: 220)
                }
                ForEach(files.filter { !($0.mediaType ?? "").hasPrefix("image/") }) { p in
                    FileChip(name: p.filename ?? "file", mediaType: p.mediaType ?? "")
                }
                if let quote = parsed.quote {
                    QuoteCard(quote: quote)
                }
                ForEach(parsed.notes) { note in
                    NoteCard(note: note)
                }
                if !parsed.plain.isEmpty {
                    MentionText(segments: parsed.segments)
                        .font(.message)
                        .foregroundStyle(Theme.Bubble.userText)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 9)
                        .background(Theme.Bubble.user, in: RoundedRectangle(cornerRadius: Theme.Radius.bubble, style: .continuous))
                        .textSelection(.enabled)
                }
                if (message.metadata.versionCount ?? 1) > 1 {
                    VersionPager(message: message, locked: generating)
                }
            }
            .opacity(message.isOptimistic ? 0.7 : 1)
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .contextMenu {
            if let thread, !generating, !message.isOptimistic {
                Button {
                    Haptics.selection()
                    thread.beginEdit(message)
                } label: { Label("Edit", systemImage: "pencil") }
                Button {
                    Haptics.impact(.light)
                    Task { await thread.retry(afterUserMessageId: message.id) }
                } label: { Label("Retry", systemImage: "arrow.clockwise") }
                Divider()
            }
            MessageMenu(text: parsed.plain)
        }
    }
}

/// The typed text with `@[label](alma://…)` mentions set as `@label`.
private struct MentionText: View {
    let segments: [MessageText.Segment]

    var body: some View {
        segments.reduce(Text("")) { acc, seg in
            switch seg {
            case .text(let s): acc + Text(s)
            case .ref(let label, _): acc + Text("@" + label).fontWeight(.semibold)
            }
        }
    }
}

/// A hidden block the composer or server put in the message (a system
/// reminder, a picked element): one quiet line, the body on tap.
private struct NoteCard: View {
    let note: MessageText.Note
    @State private var open = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                Haptics.selection()
                withAnimation(Motion.snappy) { open.toggle() }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: note.symbol).font(.caption.weight(.medium))
                    Text(note.label).font(.caption.weight(.semibold))
                    if !open {
                        Text(note.summary).font(.caption).foregroundStyle(Theme.Text.tertiary).lineLimit(1)
                    }
                    Spacer(minLength: 4)
                    Image(systemName: "chevron.right")
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(Theme.Text.tertiary)
                        .rotationEffect(.degrees(open ? 90 : 0))
                }
                .foregroundStyle(Theme.Text.secondary)
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if open {
                Divider().overlay(Theme.Surface.separator)
                ScrollView {
                    Text(note.content)
                        .font(.system(.caption, design: .monospaced))
                        .foregroundStyle(Theme.Text.secondary)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                }
                .frame(maxHeight: 260)
            }
        }
        .frame(maxWidth: .infinity)
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous))
        .clipShape(RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous))
    }
}

/// Lines quoted from a file, sent ahead of the question about them.
private struct QuoteCard: View {
    let quote: MessageText.Quote

    private var lines: String {
        quote.startLine == quote.endLine ? "L\(quote.startLine)" : "L\(quote.startLine)-\(quote.endLine)"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "text.quote").font(.caption.weight(.medium))
                Text((quote.filePath as NSString).lastPathComponent)
                    .font(.caption.weight(.semibold))
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 4)
                Text(lines).font(.caption2.monospacedDigit()).foregroundStyle(Theme.Text.tertiary)
            }
            .foregroundStyle(Theme.Text.secondary)
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            Divider().overlay(Theme.Surface.separator)
            Text(quote.content)
                .font(.system(.caption, design: .monospaced))
                .foregroundStyle(Theme.Text.primary)
                .lineLimit(12)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(12)
        }
        .frame(maxWidth: .infinity)
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous))
    }
}

/// A document the user sent along: icon, name, and what kind of thing it is.
private struct FileChip: View {
    let name: String
    let mediaType: String

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: FileKind.of(name: name, isDirectory: false).symbol)
                .font(.body)
                .foregroundStyle(Theme.accent)
            VStack(alignment: .leading, spacing: 1) {
                Text(name).font(.subheadline.weight(.medium)).lineLimit(1).truncationMode(.middle)
                Text(Self.kindLabel(name: name, mediaType: mediaType)).font(.caption2).foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .frame(maxWidth: 240, alignment: .leading)
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: Theme.Radius.chip, style: .continuous))
    }

    static func kindLabel(name: String, mediaType: String) -> String {
        let ext = (name as NSString).pathExtension.uppercased()
        if !ext.isEmpty { return ext }
        return mediaType.split(separator: "/").last.map(String.init)?.uppercased() ?? "File"
    }
}

/// ‹ 1/2 › under a message that has sibling versions (retries and edits).
// Stays in the layout while a turn is running (merely locked): removing it
// and putting it back would move everything around it just as the reply
// finishes, which reads as the conversation jumping under the composer.
struct VersionPager: View {
    let message: ChatMessage
    var locked = false
    @Environment(ThreadModel.self) private var thread: ThreadModel?
    @State private var busy = false

    private var index: Int { (message.metadata.versionIndex ?? 0) + 1 }
    private var count: Int { message.metadata.versionCount ?? 1 }

    var body: some View {
        HStack(spacing: 2) {
            arrow("chevron.left", enabled: index > 1, direction: "prev")
            Text("\(index)/\(count)")
                .font(.caption.monospacedDigit())
                .foregroundStyle(.secondary)
                .contentTransition(.numericText())
            arrow("chevron.right", enabled: index < count, direction: "next")
        }
        .animation(Motion.snappy, value: index)
        .opacity(locked ? 0.45 : 1)
        .animation(Motion.snappy, value: locked)
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Version \(index) of \(count)")
    }

    private func arrow(_ symbol: String, enabled: Bool, direction: String) -> some View {
        Button {
            guard let thread, !busy, !locked else { return }
            Haptics.selection()
            busy = true
            Task { await thread.switchVersion(message.id, direction: direction); busy = false }
        } label: {
            Image(systemName: symbol)
                .font(.caption2.weight(.bold))
                .foregroundStyle(enabled ? Theme.Text.secondary : Theme.Text.tertiary)
                .frame(width: 28, height: 28)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled || busy || locked)
    }
}

private struct AssistantRow: View {
    let message: ChatMessage
    let streaming: Bool
    let generating: Bool
    @Environment(ThreadModel.self) private var thread: ThreadModel?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(groupedParts(), id: \.id) { group in
                switch group {
                case .text(let p):
                    MarkdownText(text: MessageText.stripToolPlaceholderLines(p.text), streaming: streaming && p.state == "streaming")
                case .reasoning(let parts):
                    let stamped = parts.compactMap(\.reasoningDuration)
                    ReasoningRow(parts: parts,
                                 streaming: streaming && parts.last?.state == "streaming",
                                 duration: stamped.isEmpty ? message.metadata.reasoningDuration : stamped.reduce(0, +))
                case .tools(let parts):
                    ToolGroupRow(parts: parts)
                case .completion(let p):
                    MarkdownText(text: p.completionResult ?? "", streaming: streaming && p.state == "input-streaming")
                case .question(let p):
                    QuestionCard(part: p.withThread(message.threadId))
                case .image(let p):
                    RemoteImage(url: p.url ?? "")
                }
            }
            if streaming, message.parts.isEmpty {
                ThinkingIndicator()
            }
            if (message.metadata.versionCount ?? 1) > 1 {
                VersionPager(message: message, locked: generating).padding(.leading, -8)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, Theme.Spacing.gutter)
        .contextMenu {
            if let thread, !generating {
                Button {
                    Haptics.impact(.light)
                    Task { await thread.retry(assistantMessageId: message.id) }
                } label: { Label("Retry", systemImage: "arrow.clockwise") }
                Divider()
            }
            MessageMenu(text: message.plainText)
        }
    }

    enum Group: Identifiable {
        case text(Part), reasoning([Part]), tools([Part]), image(Part), question(Part), completion(Part)
        var id: String {
            switch self {
            case .text(let p), .image(let p), .completion(let p): return "p\(p.index)"
            case .question(let p): return "q\(p.toolCallId ?? String(p.index))"
            case .reasoning(let ps): return "r\(ps.first?.index ?? 0)"
            case .tools(let ps): return "t\(ps.first?.index ?? 0)"
            }
        }
    }

    /// Adjacent reasoning parts fold into one row; adjacent tools into one stack.
    private func groupedParts() -> [Group] {
        var out: [Group] = []
        for p in message.parts {
            switch p.kind {
            case .text where !p.text.isEmpty:
                out.append(.text(p))
            case .reasoning:
                if case .reasoning(var ps) = out.last { ps.append(p); out[out.count - 1] = .reasoning(ps) } else { out.append(.reasoning([p])) }
            case .tool where p.isQuestion:
                out.append(.question(p))
            case .tool where p.isCompletion:
                // AttemptCompletion carries the turn's final answer (Gemini
                // delivers it this way): it is the reply, not a tool row.
                if p.completionResult != nil { out.append(.completion(p)) }
            case .tool:
                if case .tools(var ps) = out.last { ps.append(p); out[out.count - 1] = .tools(ps) } else { out.append(.tools([p])) }
            case .file where (p.mediaType ?? "").hasPrefix("image/"):
                out.append(.image(p))
            default:
                break
            }
        }
        return out
    }
}

struct MessageMenu: View {
    let text: String
    var body: some View {
        Button {
            UIPasteboard.general.string = text
            Haptics.impact(.light)
        } label: { Label("Copy", systemImage: "doc.on.doc") }
        ShareLink(item: text) { Label("Share", systemImage: "square.and.arrow.up") }
    }
}

// MARK: - Reasoning

struct ReasoningRow: View {
    let parts: [Part]
    let streaming: Bool
    let duration: Double?
    @State private var expanded = DevFlags.expandAll

    private var label: String {
        if streaming { return "Thinking…" }
        if let d = duration, d > 0 { return "Thought for \(Self.format(d))" }
        return "Thought"
    }

    static func format(_ seconds: Double) -> String {
        seconds < 60 ? "\(Int(seconds.rounded()))s" : "\(Int(seconds / 60))m \(Int(seconds.truncatingRemainder(dividingBy: 60)))s"
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                withAnimation(.snappy(duration: 0.22)) { expanded.toggle() }
                Haptics.selection()
            } label: {
                HStack(spacing: 6) {
                    Text(label)
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(.secondary)
                        .shimmer(active: streaming)
                    Image(systemName: "chevron.right")
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(.tertiary)
                        .rotationEffect(.degrees(expanded ? 90 : 0))
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if expanded {
                Text(parts.map(\.text).joined(separator: "\n\n"))
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .padding(.leading, 12)
                    .overlay(alignment: .leading) { Rectangle().fill(Theme.Surface.separator).frame(width: 2) }
                    .textSelection(.enabled)
            }
        }
    }
}

// MARK: - Tools

struct ToolGroupRow: View {
    let parts: [Part]
    @State private var selected: Part?
    @State private var autoOpened = false
    @Environment(WorkspaceModel.self) private var workspace: WorkspaceModel?

    /// A finished Write/Edit whose file the panel knows about opens its
    /// diff there instead of the raw tool sheet.
    private func changesRoute(for p: Part) -> WorkspaceRoute? {
        guard ["Write", "Edit", "MultiEdit"].contains(p.toolName ?? ""), p.state == "output-available",
              let path = p.input["file_path"]?.string ?? p.input["path"]?.string,
              let workspace, workspace.hasWrites(for: path) else { return nil }
        return .changes(path)
    }

    private func open(_ p: Part) {
        Haptics.selection()
        if let route = changesRoute(for: p), let workspace {
            workspace.openRequest = route
        } else {
            selected = p
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(parts) { p in
                Button { open(p) } label: { ToolLine(part: p) }
                    .buttonStyle(.pressableRow)
                if p.id != parts.last?.id { Divider().padding(.leading, 30) }
            }
        }
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .sheet(item: $selected) { p in ToolDetailSheet(part: p) }
        .task {
            #if DEBUG
            if DevFlags.openFirstTool, !autoOpened, let first = parts.first { autoOpened = true; selected = first }
            #endif
        }
    }
}

struct ToolLine: View {
    let part: Part

    private var icon: String {
        switch part.toolName ?? "" {
        case "Bash", "run_script": return "terminal"
        case "Read": return "doc.text"
        case "Write", "Edit", "MultiEdit": return "pencil"
        case "Grep", "Glob", "WebSearch": return "magnifyingglass"
        case "WebFetch": return "globe"
        case "Task", "Agent": return "person.2"
        case "TodoWrite": return "checklist"
        default: return "wrench"
        }
    }

    private var summary: String {
        let i = part.input
        if let cmd = i["command"]?.string { return cmd }
        if let p = i["file_path"]?.string ?? i["path"]?.string { return (p as NSString).lastPathComponent }
        if let q = i["query"]?.string ?? i["pattern"]?.string { return q }
        if let d = i["description"]?.string ?? i["prompt"]?.string { return d }
        if let u = i["url"]?.string { return u }
        return ""
    }

    private var status: (String, Color)? {
        switch part.state {
        case "output-error": return ("xmark.circle.fill", Theme.Text.destructive)
        case "output-available": return ("checkmark.circle.fill", .secondary)
        case "approval-requested": return ("hand.raised.fill", .orange)
        default: return nil
        }
    }

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: icon)
                .font(.footnote)
                .foregroundStyle(.secondary)
                .frame(width: 18)
            Text(part.toolName ?? "tool")
                .font(.subheadline.weight(.medium))
                .lineLimit(1)
                .layoutPriority(1)
            Text(summary)
                .font(.subheadline.monospaced())
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer(minLength: 4)
            if let s = status {
                Image(systemName: s.0).font(.footnote).foregroundStyle(s.1)
            } else {
                ProgressView().controlSize(.mini)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 9)
        .contentShape(Rectangle())
    }
}

struct ToolDetailSheet: View {
    let part: Part
    @Environment(\.dismiss) private var dismiss

    /// Shell-style outputs ({stdout, stderr, exitCode}) read as a terminal
    /// transcript; anything else falls back to JSON.
    private struct ShellResult {
        var stdout: String
        var stderr: String
        var exitCode: Int?
        var durationMs: Double?
        var timedOut: Bool
    }

    private var shell: ShellResult? {
        if let so = part.streamingOutput, part.output.isNull {
            return ShellResult(stdout: so.stdout, stderr: so.stderr, exitCode: nil, durationMs: nil, timedOut: false)
        }
        guard let o = part.output.object, o["stdout"] != nil || o["stderr"] != nil else { return nil }
        return ShellResult(stdout: o["stdout"]?.string ?? "",
                           stderr: o["stderr"]?.string ?? "",
                           exitCode: o["exitCode"]?.int,
                           durationMs: o["durationMs"]?.double,
                           timedOut: o["timedOut"]?.bool ?? false)
    }

    private var outputText: String {
        if let s = part.output.string { return s }
        if part.output.isNull { return "" }
        return part.output.prettyText
    }

    /// The one input that matters gets the code box; the rest are a quiet key/value list.
    private var primaryInput: (key: String, value: String)? {
        for key in ["command", "code", "content", "new_string", "query", "pattern", "prompt", "url", "file_path", "path"] {
            if let v = part.input[key]?.string, !v.isEmpty { return (key, v) }
        }
        return nil
    }

    private var secondaryInputs: [(String, String)] {
        guard let o = part.input.object else { return [] }
        return o.keys.sorted().compactMap { k in
            if k == primaryInput?.key { return nil }
            let v = o[k]!
            let text = v.string ?? (v.isNull ? "" : v.prettyText)
            return text.isEmpty ? nil : (k, text)
        }
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    statusLine
                    if let e = part.errorText {
                        Text(e).font(.callout).foregroundStyle(Theme.Text.destructive)
                    }
                    if let p = primaryInput {
                        codeSection(p.key.replacingOccurrences(of: "_", with: " ").capitalized, p.value)
                    } else if !part.input.isNull, part.input.object == nil {
                        codeSection("Input", part.input.string ?? part.input.prettyText)
                    }
                    let extras = secondaryInputs
                    if !extras.isEmpty {
                        VStack(alignment: .leading, spacing: 6) {
                            ForEach(extras, id: \.0) { k, v in
                                HStack(alignment: .firstTextBaseline, spacing: 8) {
                                    Text(k).font(.caption.weight(.semibold)).foregroundStyle(.secondary).frame(width: 96, alignment: .leading)
                                    Text(v).font(.callout).textSelection(.enabled)
                                }
                            }
                        }
                    }
                    if let sh = shell {
                        if !sh.stdout.isEmpty { codeSection("Output", sh.stdout) }
                        if !sh.stderr.isEmpty { codeSection("Errors", sh.stderr, tint: Theme.Text.destructive) }
                        if sh.stdout.isEmpty, sh.stderr.isEmpty, part.state == "output-available" {
                            Text("No output").font(.callout).foregroundStyle(.tertiary)
                        }
                    } else {
                        codeSection("Output", outputText)
                    }
                }
                .padding(Theme.Spacing.gutter)
            }
            .navigationTitle(part.toolName ?? "Tool")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }

    @ViewBuilder
    private var statusLine: some View {
        let sh = shell
        HStack(spacing: 6) {
            switch part.state {
            case "output-error":
                Image(systemName: "xmark.circle.fill").foregroundStyle(Theme.Text.destructive)
                Text("Failed")
            case "output-available":
                if let sh, let code = sh.exitCode, code != 0 {
                    Image(systemName: "exclamationmark.circle.fill").foregroundStyle(.orange)
                    Text(sh.timedOut ? "Timed out" : "Exit \(code)")
                } else {
                    Image(systemName: "checkmark.circle.fill").foregroundStyle(Theme.accent)
                    Text("Done")
                }
            case "approval-requested":
                Image(systemName: "hand.raised.fill").foregroundStyle(.orange)
                Text("Waiting for approval on your Mac")
            default:
                ProgressView().controlSize(.small)
                Text("Running")
            }
            if let ms = sh?.durationMs {
                Text("·").foregroundStyle(.tertiary)
                Text(ms < 1000 ? "\(Int(ms)) ms" : String(format: "%.1f s", ms / 1000))
            }
        }
        .font(.subheadline)
        .foregroundStyle(.secondary)
    }

    @ViewBuilder
    private func codeSection(_ title: String, _ text: String, tint: Color? = nil) -> some View {
        if !text.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                ScrollView(.horizontal, showsIndicators: false) {
                    Text(text.count > 40_000 ? String(text.prefix(40_000)) + "\n…" : text)
                        .font(.code)
                        .foregroundStyle(tint ?? .primary)
                        .textSelection(.enabled)
                        .padding(12)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous))
            }
        }
    }
}

// MARK: - Shimmer

private struct Shimmer: ViewModifier {
    let active: Bool
    @State private var x: CGFloat = -1
    func body(content: Content) -> some View {
        if active {
            content
                .overlay {
                    LinearGradient(colors: [.clear, .primary.opacity(0.35), .clear], startPoint: .leading, endPoint: .trailing)
                        .frame(width: 60)
                        .offset(x: x * 80)
                        .mask(content)
                }
                .onAppear { withAnimation(.linear(duration: 1.1).repeatForever(autoreverses: false)) { x = 1.5 } }
        } else {
            content
        }
    }
}

extension View {
    func shimmer(active: Bool) -> some View { modifier(Shimmer(active: active)) }
}
