// One file from the workspace. Text gets line numbers and highlighting,
// Markdown renders like a message (source one tap away), images open into
// the same lightbox as chat images. Reloads itself when the Mac reports
// the file changed.

import SwiftUI
import UIKit

struct FilePreviewView: View {
    let ws: WorkspaceModel
    let path: String

    @State private var content: FileContent?
    @State private var image: UIImage?
    @State private var error: String?
    @State private var loading = true
    @State private var showSource = false
    @State private var copied = false
    @Environment(Lightbox.self) private var lightbox

    private var name: String { (path as NSString).lastPathComponent }
    private var isImage: Bool { FileKind.isImage(name) }
    private var isMarkdown: Bool { FileKind.isMarkdown(name) }

    var body: some View {
        Group {
            if loading, content == nil, image == nil {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let error {
                ContentUnavailableView {
                    Label("Couldn't open", systemImage: "doc.questionmark")
                } description: { Text(error) } actions: {
                    Button("Try Again") { Task { await load() } }
                }
            } else if let image {
                imageBody(image)
            } else if let content {
                if content.tooLarge {
                    ContentUnavailableView("Too large to preview", systemImage: "doc.zipper",
                                           description: Text(ByteCountFormatter.string(fromByteCount: Int64(content.size), countStyle: .file)))
                } else if isMarkdown && !showSource {
                    ScrollView {
                        MarkdownText(text: content.content)
                            .padding(.horizontal, Theme.Spacing.gutter)
                            .padding(.vertical, 12)
                    }
                } else {
                    SourceView(text: content.content, language: content.language, truncated: content.truncated)
                }
            }
        }
        .background(Theme.Surface.background.ignoresSafeArea())
        .navigationTitle(name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                if isMarkdown, content != nil {
                    Button {
                        Haptics.selection()
                        withAnimation(Motion.snappy) { showSource.toggle() }
                    } label: {
                        Image(systemName: showSource ? "doc.richtext" : "chevron.left.forwardslash.chevron.right")
                    }
                    .accessibilityLabel(showSource ? "Show rendered" : "Show source")
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                if let content, !content.tooLarge {
                    Button {
                        UIPasteboard.general.string = content.content
                        Haptics.impact(.light)
                        copied = true
                        Task { try? await Task.sleep(for: .seconds(1.2)); copied = false }
                    } label: { Image(systemName: copied ? "checkmark" : "doc.on.doc") }
                    .contentTransition(.symbolEffect(.replace))
                    .accessibilityLabel("Copy contents")
                } else if let image {
                    ShareLink(item: Image(uiImage: image), preview: SharePreview(name, image: Image(uiImage: image))) {
                        Image(systemName: "square.and.arrow.up")
                    }
                }
            }
        }
        .task(id: path) { await load() }
        .onChange(of: ws.fileVersions[path]) { _, _ in Task { await load(quiet: true) } }
    }

    private func imageBody(_ image: UIImage) -> some View {
        GeometryReader { geo in
            Button {
                lightbox.show(image, url: path)
            } label: {
                Image(uiImage: image)
                    .resizable()
                    .scaledToFit()
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .frame(maxWidth: geo.size.width - Theme.Spacing.gutter * 2, maxHeight: geo.size.height - 32)
                    .frame(width: geo.size.width, height: geo.size.height)
            }
            .buttonStyle(.pressable)
        }
    }

    private func load(quiet: Bool = false) async {
        guard let api = ws.api, let wid = ws.workspaceId else {
            error = "No workspace."; loading = false; return
        }
        if !quiet { loading = true }
        do {
            if isImage {
                let data = try await api.fileBytes(workspaceId: wid, path: path)
                guard let img = UIImage(data: data) else { throw APIError(status: 0, message: "Not a readable image.") }
                image = img
            } else {
                content = try await api.fileContent(workspaceId: wid, path: path)
            }
            error = nil
        } catch {
            if !quiet { self.error = error.localizedDescription }
        }
        loading = false
    }
}

/// Monospaced source with a line-number gutter; scrolls both ways so long
/// lines never wrap into soup.
struct SourceView: View {
    let text: String
    let language: String
    var truncated = false
    @Environment(\.colorScheme) private var scheme

    /// Same font the highlighter stamps on its output, so the gutter lines up.
    private static let font = Font.code

    private var lines: [Substring] { LineDiff.lines(text) }

    private var body_: AttributedString {
        if text.count > 40_000 { return AttributedString(text) }
        return Highlighter.shared.attributed(text, language: language, dark: scheme == .dark)
    }

    var body: some View {
        GeometryReader { geo in
        ScrollView([.vertical, .horizontal]) {
            VStack(alignment: .leading, spacing: 0) {
                HStack(alignment: .top, spacing: 0) {
                    Text(lines.indices.map { String($0 + 1) }.joined(separator: "\n"))
                        .font(Self.font)
                        .foregroundStyle(.tertiary)
                        .multilineTextAlignment(.trailing)
                        .padding(.trailing, 12)
                        .padding(.leading, Theme.Spacing.gutter)
                    Text(body_)
                        .font(Self.font)
                        .textSelection(.enabled)
                        .padding(.trailing, Theme.Spacing.gutter)
                }
                .padding(.vertical, 12)
                if truncated {
                    Text("Truncated — the file is longer than this preview.")
                        .font(.caption).foregroundStyle(.secondary)
                        .padding(.horizontal, Theme.Spacing.gutter).padding(.bottom, 12)
                }
            }
            .fixedSize(horizontal: true, vertical: false)
            .frame(minWidth: geo.size.width, minHeight: geo.size.height, alignment: .topLeading)
        }
        }
    }
}
