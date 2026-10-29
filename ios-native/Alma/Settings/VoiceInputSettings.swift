// Settings → Voice Input: which engine turns speech into words for the
// microphone in the agent chat and the screen pages (ScreenDictation.swift).

import SwiftUI

enum DictationEngine: String, CaseIterable, Identifiable {
    case apple
    case senseVoice
    case doubao

    static let defaultsKey = "dictation.engine"

    var id: String { rawValue }

    static var current: DictationEngine {
        UserDefaults.standard.string(forKey: defaultsKey).flatMap(DictationEngine.init(rawValue:)) ?? .apple
    }

    var title: String {
        switch self {
        case .apple: "Apple"
        case .senseVoice: "SenseVoice"
        case .doubao: "Doubao"
        }
    }

    var subtitle: String {
        switch self {
        case .apple: "On this device, in your phone's language. Nothing to set up."
        case .senseVoice: "On this device. Chinese, English, Japanese, Korean and Cantonese, mixed freely."
        case .doubao: "Volcengine's cloud recognizer, the one in the Doubao keyboard. Uses your own keys."
        }
    }
}

struct VoiceInputSettings: View {
    @AppStorage(DictationEngine.defaultsKey) private var raw = DictationEngine.apple.rawValue
    @State private var appID = ""
    @State private var accessToken = ""
    @State private var resourceID = ""
    @State private var removing = false
    private var model = SenseVoiceModel.shared
    private var selected: DictationEngine { DictationEngine(rawValue: raw) ?? .apple }

    var body: some View {
        List {
            Section {
                ForEach(DictationEngine.allCases) { engine in
                    Button {
                        Haptics.selection()
                        raw = engine.rawValue
                        if engine == .senseVoice, model.status == .missing { model.startDownload() }
                    } label: {
                        HStack(spacing: 12) {
                            VStack(alignment: .leading, spacing: 3) {
                                Text(engine.title)
                                    .font(.body)
                                    .foregroundStyle(Theme.Text.primary)
                                Text(engine.subtitle)
                                    .font(.footnote)
                                    .foregroundStyle(Theme.Text.secondary)
                                    .multilineTextAlignment(.leading)
                            }
                            Spacer(minLength: 8)
                            Image(systemName: "checkmark")
                                .font(.body.weight(.semibold))
                                .foregroundStyle(Theme.accent)
                                .opacity(engine == selected ? 1 : 0)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }

            if selected == .senseVoice {
                Section {
                    senseVoiceRow
                } header: {
                    Text("SenseVoice Model")
                } footer: {
                    Text("SenseVoice-Small runs entirely on this device; your voice never leaves it.")
                }
            }

            if selected == .doubao {
                Section {
                    TextField("App ID", text: $appID)
                        .textContentType(.username)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                    SecureField("Access Token", text: $accessToken)
                    TextField("Resource ID", text: $resourceID, prompt: Text(DoubaoKeys.defaultResource))
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                        .font(.callout.monospaced())
                } header: {
                    Text("Volcengine Keys")
                } footer: {
                    Text("From the Volcengine console → Doubao Speech → Streaming Speech Recognition (big model). Keys stay in this device's Keychain; audio goes to Volcengine while you dictate.")
                }
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.grouped)
        .listRowBackground(Theme.Surface.cell)
        .navigationTitle("Voice Input")
        .navigationBarTitleDisplayMode(.inline)
        .onAppear {
            let keys = DoubaoKeys.load()
            appID = keys?.appID ?? ""
            accessToken = keys?.accessToken ?? ""
            resourceID = keys.map { $0.resourceID == DoubaoKeys.defaultResource ? "" : $0.resourceID } ?? ""
        }
        .onChange(of: appID) { saveKeys() }
        .onChange(of: accessToken) { saveKeys() }
        .onChange(of: resourceID) { saveKeys() }
        .confirmationDialog("Remove the SenseVoice model?", isPresented: $removing, titleVisibility: .visible) {
            Button("Remove", role: .destructive) {
                model.remove()
                raw = DictationEngine.apple.rawValue
            }
        } message: {
            Text("Frees about 240 MB. Voice input switches back to Apple until you download it again.")
        }
    }

    @ViewBuilder private var senseVoiceRow: some View {
        switch model.status {
        case .missing:
            Button("Download (\(ByteCountFormatter.string(fromByteCount: SenseVoiceModel.downloadSize, countStyle: .file)))") {
                model.startDownload()
            }
        case .downloading(let fraction):
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Text("Downloading…")
                    Spacer()
                    Text(fraction, format: .percent.precision(.fractionLength(0)))
                        .monospacedDigit()
                        .foregroundStyle(Theme.Text.secondary)
                }
                ProgressView(value: fraction)
            }
            Button("Cancel", role: .cancel) { model.cancelDownload() }
        case .ready:
            LabeledContent("Status", value: "Ready")
            Button("Remove Model", role: .destructive) { removing = true }
        case .failed(let message):
            Text(message)
                .font(.footnote)
                .foregroundStyle(Theme.Text.destructive)
            Button("Try Again") { model.startDownload() }
        }
    }

    private func saveKeys() {
        DoubaoKeys.save(appID: appID, accessToken: accessToken, resourceID: resourceID)
    }
}
