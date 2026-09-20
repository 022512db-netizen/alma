// One rounded field, a + for photos and files, and a round send/stop
// button. Photos are downscaled and inlined as data URLs; other files are
// inlined as-is (text-like ones become text on the Mac side).

import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct ComposerView: View {
    @Bindable var model: ThreadModel
    @Environment(AppModel.self) private var app
    @State private var text = ""
    @State private var attachments: [ComposerAttachment] = []
    @State private var pickerItems: [PhotosPickerItem] = []
    @State private var showPhotos = false
    @State private var showCamera = false
    @State private var showFiles = false
    @State private var attachError: String?
    @FocusState private var focused: Bool

    /// Files bigger than this stay on the phone; the relay is not a file
    /// transfer channel.
    private static let maxFileBytes = 20 * 1024 * 1024

    struct ComposerAttachment: Identifiable {
        enum Kind { case image(UIImage), file(bytes: Int) }
        let id = UUID()
        let kind: Kind
        let dataURL: String
        let mediaType: String
        let filename: String
    }

    private var canSend: Bool { !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !attachments.isEmpty }
    private var currentModel: ModelInfo? { app.models.first { $0.id == (model.thread?.model ?? app.selectedModel) } }
    private var hasVision: Bool { currentModel?.vision ?? true }

    var body: some View {
        VStack(spacing: 8) {
            if let editing = model.editing {
                EditingStrip(text: editing.text) { cancelEdit() }
                    .transition(.move(edge: .bottom).combined(with: .opacity))
            }
            if !attachments.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(attachments) { a in
                            AttachmentThumb(attachment: a) { remove(a) }
                        }
                    }
                    .padding(.horizontal, Theme.Spacing.gutter)
                    .padding(.top, 4)
                }
            }
            HStack(alignment: .bottom, spacing: 8) {
                Menu {
                    Button { showPhotos = true } label: { Label("Photo Library", systemImage: "photo.on.rectangle") }
                        .disabled(!hasVision)
                    Button { showCamera = true } label: { Label("Take Photo", systemImage: "camera") }
                        .disabled(!hasVision)
                    Button { showFiles = true } label: { Label("Choose File", systemImage: "folder") }
                } label: {
                    Image(systemName: "plus")
                        .font(.body.weight(.medium))
                        .foregroundStyle(Theme.Text.primary)
                        .frame(width: 36, height: 36)
                        .contentShape(Circle())
                        .floatingChrome(Circle())
                }
                .buttonStyle(.pressable)

                // The model lives in the title; the field is just a field.
                TextField(model.editing == nil ? "Message" : "Edit message", text: $text, axis: .vertical)
                    .lineLimit(1...6)
                    .font(.message)
                    .focused($focused)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 8)
                    .floatingChrome(RoundedRectangle(cornerRadius: Theme.Radius.composer, style: .continuous), interactive: false)

                Button(action: primaryAction) {
                    Image(systemName: model.isGenerating ? "stop.fill" : "arrow.up")
                        .font(.body.weight(.bold))
                        .foregroundStyle(model.isGenerating || canSend ? Theme.Palette.primaryForeground : Theme.Text.secondary)
                        .frame(width: 36, height: 36)
                        .contentShape(Circle())
                        .floatingChrome(Circle(), tint: model.isGenerating || canSend ? Theme.accent : nil)
                        .contentTransition(.symbolEffect(.replace))
                }
                .buttonStyle(.pressable)
                .disabled(!model.isGenerating && !canSend)
                .animation(Motion.snappy, value: canSend)
                .animation(Motion.snappy, value: model.isGenerating)
            }
            .padding(.horizontal, Theme.Spacing.gutter)
            .padding(.bottom, 8)
            .padding(.top, attachments.isEmpty && model.editing == nil ? 6 : 0)
        }
        .animation(Motion.snappy, value: model.editing)
        .background { if #unavailable(iOS 26) { Rectangle().fill(.bar).ignoresSafeArea() } }
        .photosPicker(isPresented: $showPhotos, selection: $pickerItems, maxSelectionCount: 4, matching: .images)
        .onChange(of: pickerItems) { _, items in
            Task {
                for item in items {
                    if let data = try? await item.loadTransferable(type: Data.self), let ui = UIImage(data: data) { add(ui) }
                }
                pickerItems = []
            }
        }
        .fileImporter(isPresented: $showFiles, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            if case .success(let urls) = result { for url in urls { add(fileAt: url) } }
        }
        .fullScreenCover(isPresented: $showCamera) {
            CameraPicker { ui in if let ui { add(ui) } }.ignoresSafeArea()
        }
        .alert("Couldn't attach", isPresented: Binding(get: { attachError != nil }, set: { if !$0 { attachError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: { Text(attachError ?? "") }
        .onChange(of: model.editing) { _, editing in
            // Entering edit mode moves the message into the field.
            if let editing { text = editing.text; focused = true }
        }
        .task {
            #if DEBUG
            for url in DevFlags.attachFiles where attachments.isEmpty || !attachments.contains { $0.filename == url.lastPathComponent } { add(fileAt: url) }
            #endif
        }
    }

    private func add(_ ui: UIImage) {
        let scaled = ui.downscaled(maxDimension: 1600)
        guard let jpeg = scaled.jpegData(compressionQuality: 0.85) else { return }
        Haptics.selection()
        let n = attachments.count + 1
        attachments.append(ComposerAttachment(kind: .image(scaled), dataURL: "data:image/jpeg;base64," + jpeg.base64EncodedString(), mediaType: "image/jpeg", filename: "photo-\(n).jpg"))
    }

    private func add(fileAt url: URL) {
        let scoped = url.startAccessingSecurityScopedResource()
        defer { if scoped { url.stopAccessingSecurityScopedResource() } }
        guard let data = try? Data(contentsOf: url) else {
            attachError = "\(url.lastPathComponent) couldn't be read."
            return
        }
        guard data.count <= Self.maxFileBytes else {
            attachError = "\(url.lastPathComponent) is larger than 20 MB."
            return
        }
        let type = UTType(filenameExtension: url.pathExtension)
        let mime = type?.preferredMIMEType ?? (type?.conforms(to: .text) == true ? "text/plain" : "application/octet-stream")
        if mime.hasPrefix("image/"), let ui = UIImage(data: data) {
            add(ui)
            return
        }
        Haptics.selection()
        attachments.append(ComposerAttachment(kind: .file(bytes: data.count), dataURL: "data:\(mime);base64," + data.base64EncodedString(), mediaType: mime, filename: url.lastPathComponent))
    }

    private func remove(_ a: ComposerAttachment) {
        Haptics.selection()
        withAnimation(Motion.snappy) { attachments.removeAll { $0.id == a.id } }
    }

    private func cancelEdit() {
        Haptics.selection()
        model.cancelEdit()
        text = ""
        focused = false
    }

    private func primaryAction() {
        if model.isGenerating {
            Haptics.impact(.rigid)
            Task { await model.stop() }
            return
        }
        guard canSend else { return }
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let files = attachments.map { (mediaType: $0.mediaType, dataURL: $0.dataURL, filename: $0.filename) }
        text = ""
        attachments = []
        Haptics.impact(.light)
        Task { await model.send(text: t, files: files) }
    }
}

/// "Editing" banner above the field: what is being rewritten, and a way out.
private struct EditingStrip: View {
    let text: String
    let cancel: () -> Void
    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "pencil").font(.caption.weight(.semibold)).foregroundStyle(Theme.accent)
            VStack(alignment: .leading, spacing: 1) {
                Text("Editing").font(.caption.weight(.semibold)).foregroundStyle(Theme.accent)
                Text(text).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            Spacer(minLength: 0)
            Button(action: cancel) {
                Image(systemName: "xmark")
                    .font(.caption.weight(.bold))
                    .foregroundStyle(.secondary)
                    .frame(width: 28, height: 28)
                    .contentShape(Circle())
            }
            .buttonStyle(.pressable)
            .accessibilityLabel("Cancel editing")
        }
        .padding(.leading, 12)
        .padding(.trailing, 4)
        .padding(.vertical, 6)
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.top, 6)
    }
}

/// A pending attachment: a photo thumbnail or a document chip, with a
/// remove button in the corner.
private struct AttachmentThumb: View {
    let attachment: ComposerView.ComposerAttachment
    let remove: () -> Void

    var body: some View {
        Group {
            switch attachment.kind {
            case .image(let ui):
                Image(uiImage: ui)
                    .resizable().scaledToFill()
                    .frame(width: 64, height: 64)
                    .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
            case .file(let bytes):
                HStack(spacing: 8) {
                    Image(systemName: FileKind.of(name: attachment.filename, isDirectory: false).symbol)
                        .font(.title3)
                        .foregroundStyle(Theme.accent)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(attachment.filename).font(.caption.weight(.medium)).lineLimit(1)
                        Text(ByteCountFormatter.string(fromByteCount: Int64(bytes), countStyle: .file))
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
                .padding(.horizontal, 10)
                .frame(height: 64)
                .frame(maxWidth: 200, alignment: .leading)
                .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            }
        }
        .overlay(alignment: .topTrailing) {
            Button(action: remove) {
                Image(systemName: "xmark.circle.fill")
                    .font(.body)
                    .foregroundStyle(.white, .black.opacity(0.6))
            }
            .offset(x: 6, y: -6)
            .accessibilityLabel("Remove attachment")
        }
    }
}

extension UIImage {
    func downscaled(maxDimension: CGFloat) -> UIImage {
        let longest = max(size.width, size.height)
        guard longest > maxDimension else { return self }
        let scale = maxDimension / longest
        let target = CGSize(width: size.width * scale, height: size.height * scale)
        return UIGraphicsImageRenderer(size: target).image { _ in draw(in: CGRect(origin: .zero, size: target)) }
    }
}

struct CameraPicker: UIViewControllerRepresentable {
    let onImage: (UIImage?) -> Void
    @Environment(\.dismiss) private var dismiss

    func makeCoordinator() -> Coordinator { Coordinator(self) }
    func makeUIViewController(context: Context) -> UIImagePickerController {
        let c = UIImagePickerController()
        c.sourceType = UIImagePickerController.isSourceTypeAvailable(.camera) ? .camera : .photoLibrary
        c.delegate = context.coordinator
        return c
    }
    func updateUIViewController(_ uiViewController: UIImagePickerController, context: Context) {}

    final class Coordinator: NSObject, UIImagePickerControllerDelegate, UINavigationControllerDelegate {
        let parent: CameraPicker
        init(_ p: CameraPicker) { parent = p }
        func imagePickerController(_ picker: UIImagePickerController, didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
            parent.onImage(info[.originalImage] as? UIImage)
            parent.dismiss()
        }
        func imagePickerControllerDidCancel(_ picker: UIImagePickerController) {
            parent.onImage(nil)
            parent.dismiss()
        }
    }
}
