// One file from the workspace. Text gets line numbers and highlighting,
// Markdown renders like a message (source one tap away), images open into
// the same lightbox as chat images, documents (PDF, Office, iWork) render
// natively from their bytes, HTML and SVG render as pages (source one tap
// away), audio and video play. Reloads itself when the Mac reports the
// file changed.

import AVKit
import PDFKit
import SwiftUI
import UIKit
import WebKit

struct FilePreviewView: View {
    let ws: any FileSource
    let path: String

    @State private var content: FileContent?
    @State private var image: UIImage?
    /// A PDF or Office/iWork file, copied to a temp file under its own name.
    /// These were read through the text endpoint and showed as mojibake.
    @State private var document: URL?
    /// Bumped per load so a rewritten document re-renders at the same temp URL.
    @State private var documentRevision = 0
    @State private var error: String?
    @State private var loading = true
    @State private var showSource = false
    @State private var copied = false
    /// In an agent's Files: a passage of this file for the agent's
    /// composer, picked in FileQuoteSheet.
    @Environment(\.herdrFileQuote) private var fileQuote
    @State private var quoting = false
    /// A temp copy under the file's own name, so the share sheet can hand
    /// it to another app (e.g. a `.conf` straight into Surge).
    @State private var shareURL: URL?
    @Environment(Lightbox.self) private var lightbox: Lightbox?
    /// In the workspace sheet: an HTML page opens in the computer's browser.
    @Environment(\.openPageInBrowser) private var openPageInBrowser
    @State private var openingInBrowser = false
    @State private var browserError: String?

    private var name: String { (path as NSString).lastPathComponent }
    private var isImage: Bool { FileKind.isImage(name) }
    private var isMarkdown: Bool { FileKind.isMarkdown(name) }
    private var isDocument: Bool { FileKind.isDocument(name) }
    private var isPage: Bool { FileKind.isPage(name) }
    private var isMedia: Bool { FileKind.isMedia(name) }
    /// Bumped per load so a rewritten page or clip loads again.
    @State private var pageRevision = 0
    /// HTML pages laid out as on a computer (WorkspacePageView.desktop);
    /// kept, so every page opens the way it was last read.
    @AppStorage("filePreview.desktopSite") private var desktopSite = false

    var body: some View {
        Group {
            if loading, content == nil, image == nil, document == nil {
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let error {
                ContentUnavailableView {
                    Label("Couldn't open", systemImage: "doc.questionmark")
                } description: { Text(error) } actions: {
                    Button("Try Again") { Task { await load() } }
                }
            } else if let image {
                imageBody(image)
            } else if let document {
                if isMedia {
                    MediaPlayerView(url: document)
                        .id(documentRevision)
                        .ignoresSafeArea(edges: .bottom)
                } else if FileKind.isPDF(name) {
                    PDFDocumentView(url: document)
                        .id(documentRevision)
                        .ignoresSafeArea(edges: .bottom)
                } else {
                    OfficeDocumentView(url: document)
                        .id(documentRevision)
                        .ignoresSafeArea(edges: .bottom)
                }
            } else if let content {
                // The page reads its own bytes (whole, with its assets),
                // so a file too large for the text preview still renders.
                if isPage && !showSource {
                    WorkspacePageView(source: ws, path: path, desktop: desktopSite && FileKind.isHTML(name))
                        .id("\(pageRevision)-\(desktopSite)")
                        .ignoresSafeArea(edges: .bottom)
                } else if content.tooLarge {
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
        .alert("Couldn't open in the browser", isPresented: Binding(get: { browserError != nil }, set: { if !$0 { browserError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: { Text(browserError ?? "") }
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                if fileQuote != nil, let content, !content.tooLarge, !content.content.isEmpty {
                    Button {
                        Haptics.selection()
                        quoting = true
                    } label: { Image(systemName: "text.quote") }
                    .accessibilityLabel("Quote selection")
                    .accessibilityIdentifier("fileQuote.open")
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                if FileKind.isHTML(name), content != nil, !showSource {
                    Button {
                        Haptics.selection()
                        desktopSite.toggle()
                    } label: { Image(systemName: desktopSite ? "iphone" : "desktopcomputer") }
                    .contentTransition(.symbolEffect(.replace))
                    .accessibilityLabel(desktopSite ? "Mobile Layout" : "Desktop Layout")
                    .accessibilityIdentifier("filePreview.desktopSite")
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                if let openPageInBrowser, FileKind.isHTML(name), content != nil {
                    Button {
                        Haptics.selection()
                        openingInBrowser = true
                        Task {
                            do { try await openPageInBrowser(path) } catch { browserError = error.localizedDescription }
                            openingInBrowser = false
                        }
                    } label: {
                        if openingInBrowser { ProgressView() } else { Image(systemName: "safari") }
                    }
                    .disabled(openingInBrowser)
                    .accessibilityLabel("Open in built-in browser")
                    .accessibilityIdentifier("filePreview.openInBrowser")
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                if isMarkdown || isPage, content != nil {
                    Button {
                        Haptics.selection()
                        withAnimation(Motion.snappy) { showSource.toggle() }
                    } label: {
                        Image(systemName: !showSource ? "chevron.left.forwardslash.chevron.right"
                              : FileKind.isHTML(name) ? "globe" : FileKind.isSVG(name) ? "photo" : "doc.richtext")
                    }
                    .accessibilityLabel(showSource ? (isPage ? "Show page" : "Show rendered") : "Show source")
                }
            }
            ToolbarItem(placement: .topBarTrailing) {
                if let shareURL, content?.tooLarge == false || document != nil {
                    ShareLink(item: shareURL) {
                        Image(systemName: "square.and.arrow.up")
                    }
                    .accessibilityLabel("Share file")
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
        .onChange(of: ws.version(of: path)) { _, _ in Task { await load(quiet: true) } }
        .sheet(isPresented: $quoting) {
            if let fileQuote, let content {
                FileQuoteSheet(text: content.content, path: path, onPick: fileQuote)
            }
        }
    }

    private func imageBody(_ image: UIImage) -> some View {
        GeometryReader { geo in
            Button {
                lightbox?.show(image, url: path)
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

    private static func shareCopy(_ text: String, name: String) -> URL? {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("share", isDirectory: true)
        let url = dir.appendingPathComponent(name)
        do {
            try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try text.write(to: url, atomically: true, encoding: .utf8)
            return url
        } catch {
            // No share button rather than a broken one; copy still works.
            return nil
        }
    }

    /// The bytes under the file's own name: PDFKit and WebKit pick the
    /// renderer from the extension, and the share sheet reuses the copy.
    private static func documentCopy(_ data: Data, name: String) throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("documents", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let url = dir.appendingPathComponent(name)
        try data.write(to: url, options: .atomic)
        return url
    }

    private func load(quiet: Bool = false) async {
        if !quiet { loading = true }
        do {
            if isImage {
                let data = try await ws.fileBytes(path)
                guard let img = UIImage(data: data) else { throw APIError(status: 0, message: String(localized: "Not a readable image.")) }
                image = img
            } else if isDocument || isMedia {
                let data = try await ws.fileBytes(path)
                let url = try Self.documentCopy(data, name: name)
                document = url
                documentRevision += 1
                shareURL = url
            } else {
                let c = try await ws.fileContent(path)
                content = c
                if isPage { pageRevision += 1 }
                shareURL = c.tooLarge || c.truncated ? nil : Self.shareCopy(c.content, name: name)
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
///
/// Each line is its own lazily built row. The whole file used to be one
/// `Text`, and a big file with a long line (a Surge config's base64 cert)
/// grew that text past what Core Animation will draw: the body went blank
/// while copy still worked (Discord report). Lines longer than
/// `wrapColumn` continue on rows with an empty gutter for the same reason.
struct SourceView: View {
    let text: String
    let language: String
    var truncated = false
    @Environment(\.colorScheme) private var scheme
    @State private var rows: [Row] = []
    @State private var columns = 0

    struct Row: Identifiable {
        let id: Int
        let number: Int?
        let text: AttributedString
    }

    private static let wrapColumn = 160

    /// Same font the highlighter stamps on its output, so the gutter lines up.
    private static let font = Font.code
    private static var charWidth: CGFloat {
        let size = UIFont.preferredFont(forTextStyle: .callout).pointSize
        let f = UIFont.monospacedSystemFont(ofSize: size, weight: .regular)
        return ("0" as NSString).size(withAttributes: [.font: f]).width
    }

    var body: some View {
        let cw = Self.charWidth
        let lineCount = rows.last(where: { $0.number != nil })?.number ?? 0
        let gutter = CGFloat(max(String(lineCount).count, 2)) * cw
        GeometryReader { geo in
            ScrollView([.vertical, .horizontal]) {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(rows) { row in
                        HStack(alignment: .firstTextBaseline, spacing: 12) {
                            Text(row.number.map(String.init) ?? "")
                                .foregroundStyle(.tertiary)
                                .frame(width: gutter, alignment: .trailing)
                            Text(row.text)
                                .fixedSize(horizontal: true, vertical: false)
                        }
                        .font(Self.font)
                    }
                    if truncated {
                        Text("Truncated — the file is longer than this preview.")
                            .font(.caption).foregroundStyle(.secondary)
                            .padding(.top, 12)
                    }
                }
                .textSelection(.enabled)
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.vertical, 12)
                .frame(
                    width: max(geo.size.width, gutter + 12 + CGFloat(columns) * cw + Theme.Spacing.gutter * 2 + 4),
                    alignment: .topLeading
                )
                .frame(minHeight: geo.size.height, alignment: .top)
            }
        }
        .task(id: TaskKey(text: text, language: language, dark: scheme == .dark)) {
            let (r, c) = Self.buildRows(text, language: language, dark: scheme == .dark)
            rows = r
            columns = c
        }
    }

    private struct TaskKey: Equatable {
        let text: String
        let language: String
        let dark: Bool
    }

    private static func buildRows(_ text: String, language: String, dark: Bool) -> ([Row], Int) {
        let attr = text.count > 40_000
            ? AttributedString(text)
            : Highlighter.shared.attributed(text, language: language, dark: dark)
        var rows: [Row] = []
        var widest = 0
        var number = 0
        func emit(_ line: AttributedSubstring) {
            number += 1
            let chars = line.characters
            var start = chars.startIndex
            var first = true
            repeat {
                let end = chars.index(start, offsetBy: wrapColumn, limitedBy: chars.endIndex) ?? chars.endIndex
                let piece = AttributedString(line[start..<end])
                widest = max(widest, chars.distance(from: start, to: end))
                rows.append(Row(id: rows.count, number: first ? number : nil, text: piece))
                first = false
                start = end
            } while start < chars.endIndex
        }
        let chars = attr.characters
        var lineStart = chars.startIndex
        var i = chars.startIndex
        while i < chars.endIndex {
            if chars[i].isNewline {
                emit(attr[lineStart..<i])
                lineStart = chars.index(after: i)
            }
            i = chars.index(after: i)
        }
        if lineStart < chars.endIndex || rows.isEmpty { emit(attr[lineStart..<chars.endIndex]) }
        return (rows, widest)
    }
}

/// A PDF from the workspace, paged continuously and zoomable.
private struct PDFDocumentView: UIViewRepresentable {
    let url: URL

    func makeUIView(context: Context) -> PDFView {
        let view = PDFView()
        view.autoScales = true
        view.displayMode = .singlePageContinuous
        view.displayDirection = .vertical
        view.backgroundColor = .secondarySystemBackground
        view.document = PDFDocument(url: url)
        return view
    }

    func updateUIView(_ view: PDFView, context: Context) {
        // The caller swaps identity (`.id`) when the Mac rewrites the file.
    }
}

/// Audio or video from the workspace, played by AVKit from its temp copy.
private struct MediaPlayerView: View {
    let url: URL
    @State private var player: AVPlayer?

    var body: some View {
        VideoPlayer(player: player)
            .background(Color.black)
            .onAppear { player = AVPlayer(url: url) }
            .onDisappear { player?.pause() }
    }
}

/// Office and iWork documents through WebKit, which renders them natively.
/// An embedded `QLPreviewController` traps (Swift fatal error) wherever the
/// QuickLook UI extension is missing, so it is not used here.
private struct OfficeDocumentView: UIViewRepresentable {
    let url: URL

    func makeUIView(context: Context) -> WKWebView {
        let view = WKWebView(frame: .zero, configuration: WKWebViewConfiguration())
        // A document is a white page, as Quick Look shows it: WebKit writes
        // its text in the document's own (black) colours, so the transparent
        // view over the dark-mode background read black on black
        // (Discord: Been).
        view.overrideUserInterfaceStyle = .light
        view.isOpaque = true
        view.backgroundColor = .white
        view.scrollView.backgroundColor = .white
        view.loadFileURL(url, allowingReadAccessTo: url.deletingLastPathComponent())
        return view
    }

    func updateUIView(_ view: WKWebView, context: Context) {
        // The caller swaps identity (`.id`) when the Mac rewrites the file.
    }
}
