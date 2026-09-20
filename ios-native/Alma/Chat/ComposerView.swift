// One rounded field, a + for attachments, a model chip, and a round
// send/stop button. Photos are downscaled and inlined as data URLs.

import PhotosUI
import SwiftUI
import UIKit

struct ComposerView: View {
    @Bindable var model: ThreadModel
    @Binding var showModelPicker: Bool
    @Environment(AppModel.self) private var app
    @State private var text = ""
    @State private var images: [ComposerImage] = []
    @State private var pickerItems: [PhotosPickerItem] = []
    @State private var showPhotos = false
    @State private var showCamera = false
    @FocusState private var focused: Bool

    struct ComposerImage: Identifiable {
        let id = UUID()
        let image: UIImage
        let dataURL: String
        let filename: String
    }

    private var canSend: Bool { !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !images.isEmpty }
    private var currentModel: ModelInfo? { app.models.first { $0.id == (model.thread?.model ?? app.selectedModel) } }

    var body: some View {
        VStack(spacing: 8) {
            if !images.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 8) {
                        ForEach(images) { img in
                            Image(uiImage: img.image)
                                .resizable().scaledToFill()
                                .frame(width: 64, height: 64)
                                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                                .overlay(alignment: .topTrailing) {
                                    Button { images.removeAll { $0.id == img.id } } label: {
                                        Image(systemName: "xmark.circle.fill").font(.body).foregroundStyle(.white, .black.opacity(0.6))
                                    }
                                    .offset(x: 6, y: -6)
                                }
                        }
                    }
                    .padding(.horizontal, Theme.Spacing.gutter)
                    .padding(.top, 4)
                }
            }
            HStack(alignment: .bottom, spacing: 8) {
                Menu {
                    Button { showPhotos = true } label: { Label("Photo Library", systemImage: "photo.on.rectangle") }
                    Button { showCamera = true } label: { Label("Take Photo", systemImage: "camera") }
                } label: {
                    Image(systemName: "plus")
                        .font(.body.weight(.medium))
                        .foregroundStyle(Theme.Text.primary)
                        .frame(width: 36, height: 36)
                        .contentShape(Circle())
                        .floatingChrome(Circle())
                }
                .buttonStyle(.pressable)
                .disabled(!(currentModel?.vision ?? true))

                HStack(alignment: .bottom, spacing: 6) {
                    TextField("Message", text: $text, axis: .vertical)
                        .lineLimit(1...6)
                        .font(.message)
                        .focused($focused)
                        .padding(.leading, 14)
                        .padding(.vertical, 8)
                    Button { showModelPicker = true; Haptics.selection() } label: {
                        Text(currentModel?.name ?? "Model")
                            .font(.caption.weight(.medium))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                            .padding(.horizontal, 8)
                            .padding(.vertical, 5)
                            .background(Theme.Surface.code, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .padding(.trailing, 6)
                    .padding(.bottom, 5)
                }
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
            .padding(.top, images.isEmpty ? 6 : 0)
        }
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
        .fullScreenCover(isPresented: $showCamera) {
            CameraPicker { ui in if let ui { add(ui) } }.ignoresSafeArea()
        }
    }

    private func add(_ ui: UIImage) {
        let scaled = ui.downscaled(maxDimension: 1600)
        guard let jpeg = scaled.jpegData(compressionQuality: 0.85) else { return }
        images.append(ComposerImage(image: scaled, dataURL: "data:image/jpeg;base64," + jpeg.base64EncodedString(), filename: "photo-\(images.count + 1).jpg"))
    }

    private func primaryAction() {
        if model.isGenerating {
            Haptics.impact(.rigid)
            Task { await model.stop() }
            return
        }
        guard canSend else { return }
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        let imgs = images.map { (mediaType: "image/jpeg", dataURL: $0.dataURL, filename: $0.filename) }
        text = ""
        images = []
        Haptics.impact(.light)
        Task { await model.send(text: t, images: imgs) }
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
