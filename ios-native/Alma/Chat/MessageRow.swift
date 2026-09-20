import SwiftUI

struct MessageRow: View {
    let message: ChatMessage
    let isLast: Bool
    let generating: Bool

    var body: some View {
        switch message.role {
        case .user: UserRow(message: message)
        case .assistant: AssistantRow(message: message, streaming: isLast && generating)
        case .system: EmptyView()
        }
    }
}

private struct UserRow: View {
    let message: ChatMessage

    var body: some View {
        HStack(alignment: .bottom) {
            Spacer(minLength: 48)
            VStack(alignment: .trailing, spacing: 6) {
                ForEach(message.parts.filter { $0.kind == .file && ($0.mediaType ?? "").hasPrefix("image/") }) { p in
                    RemoteImage(url: p.url ?? "", maxHeight: 220)
                }
                let text = message.plainText
                if !text.isEmpty {
                    Text(text)
                        .font(.message)
                        .foregroundStyle(Theme.Bubble.userText)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 9)
                        .background(Theme.Bubble.user, in: RoundedRectangle(cornerRadius: Theme.Radius.bubble, style: .continuous))
                        .textSelection(.enabled)
                }
            }
            .opacity(message.isOptimistic ? 0.7 : 1)
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .contextMenu { MessageMenu(text: message.plainText) }
    }
}

private struct AssistantRow: View {
    let message: ChatMessage
    let streaming: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(groupedParts(), id: \.id) { group in
                switch group {
                case .text(let p):
                    MarkdownText(text: p.text, streaming: streaming && p.state == "streaming")
                case .reasoning(let parts):
                    ReasoningRow(parts: parts, streaming: streaming && parts.last?.state == "streaming", duration: message.metadata.reasoningDuration)
                case .tools(let parts):
                    ToolGroupRow(parts: parts)
                case .image(let p):
                    RemoteImage(url: p.url ?? "")
                }
            }
            if streaming, message.parts.isEmpty {
                ThinkingIndicator()
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, Theme.Spacing.gutter)
        .contextMenu { MessageMenu(text: message.plainText) }
    }

    enum Group: Identifiable {
        case text(Part), reasoning([Part]), tools([Part]), image(Part)
        var id: String {
            switch self {
            case .text(let p), .image(let p): return "p\(p.index)"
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
    @State private var expanded = false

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

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(parts) { p in
                Button { selected = p; Haptics.selection() } label: { ToolLine(part: p) }
                    .buttonStyle(.plain)
                if p.id != parts.last?.id { Divider().padding(.leading, 30) }
            }
        }
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .sheet(item: $selected) { p in ToolDetailSheet(part: p) }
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
        case "output-error": return ("xmark.circle.fill", .red)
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

    private var outputText: String {
        if let so = part.streamingOutput, part.output.isNull, !(so.stdout + so.stderr).isEmpty {
            return so.stdout + (so.stderr.isEmpty ? "" : "\n" + so.stderr)
        }
        if let s = part.output.string { return s }
        if part.output.isNull { return "" }
        return part.output.prettyText
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    if let e = part.errorText {
                        Text(e).font(.callout).foregroundStyle(.red)
                    }
                    section("Input", part.input.isNull ? "" : (part.input.string ?? part.input.prettyText))
                    section("Output", outputText)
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
    private func section(_ title: String, _ text: String) -> some View {
        if !text.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                Text(title).font(.caption.weight(.semibold)).foregroundStyle(.secondary)
                ScrollView(.horizontal, showsIndicators: false) {
                    Text(text.count > 40_000 ? String(text.prefix(40_000)) + "\n…" : text)
                        .font(.code)
                        .textSelection(.enabled)
                        .padding(12)
                }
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
