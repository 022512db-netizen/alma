// One pane: its chat when the agent keeps a transcript Alma can read, its
// screen otherwise. One button flips between the two.

import PhotosUI
import SwiftUI

struct AgentPaneView: View {
    @Environment(AppModel.self) private var app
    let paneID: String
    @State private var mode: Mode?

    enum Mode { case chat, screen }

    var body: some View {
        if let agents = app.agents, let pane = agents.snapshot.pane(paneID) {
            let current = mode ?? (pane.hasChat ? .chat : .screen)
            Group {
                switch current {
                case .chat: AgentChatView(agents: agents, pane: pane)
                case .screen: AgentScreenView(agents: agents, pane: pane)
                }
            }
            .background(Theme.Surface.background.ignoresSafeArea())
            .navigationTitle(agents.snapshot.name(of: pane))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    VStack(spacing: 1) {
                        Text(agents.snapshot.name(of: pane)).font(.subheadline.weight(.semibold)).lineLimit(1)
                        HStack(spacing: 4) {
                            AgentStatusDot(status: pane.agentStatus)
                            Text([agents.snapshot.workspace(pane.workspaceID)?.label, pane.agent == nil ? nil : pane.agentStatus.label, pane.shortCwd]
                                .compactMap { $0 }.joined(separator: " · "))
                                .font(.caption2)
                                .foregroundStyle(Theme.Text.secondary)
                                .lineLimit(1)
                        }
                    }
                }
                if pane.hasChat {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button {
                            Haptics.selection()
                            withAnimation(Motion.snappy) { mode = current == .chat ? .screen : .chat }
                        } label: {
                            Image(systemName: current == .chat ? "terminal" : "bubble.left.and.text.bubble.right")
                                .contentTransition(.symbolEffect(.replace))
                        }
                        .accessibilityLabel(current == .chat ? "Show screen" : "Show chat")
                    }
                }
            }
        } else if app.agents?.connected == false || app.agents == nil {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ContentUnavailableView("Pane closed", systemImage: "rectangle.slash", description: Text("This pane is no longer open on your Mac."))
        }
    }
}

struct AgentStatusDot: View {
    let status: AgentStatus

    var body: some View {
        Circle()
            .fill(status.color)
            .frame(width: 7, height: 7)
    }
}

extension AgentStatus {
    var color: Color {
        switch self {
        case .blocked: .orange
        case .working: Theme.Text.secondary
        case .done: Theme.accent
        case .idle, .unknown: .clear
        }
    }
}

// MARK: - Chat

private struct AgentChatView: View {
    @Environment(AppModel.self) private var app
    let agents: AgentsModel
    let pane: HerdrPane
    @State private var model: AgentChatModel
    @State private var atBottom = true

    init(agents: AgentsModel, pane: HerdrPane) {
        self.agents = agents
        self.pane = pane
        _model = State(initialValue: AgentChatModel(paneID: pane.id))
    }

    var body: some View {
        Group {
            switch model.phase {
            case .loading where model.items.isEmpty:
                ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
            case .unavailable(let code):
                ContentUnavailableView {
                    Label("No conversation yet", systemImage: "bubble.left.and.text.bubble.right")
                } description: {
                    Text(code == "transcript_not_found" ? "Claude hasn't written anything in this session yet." : "This pane's agent doesn't share a transcript. Use the screen view instead.")
                }
            case .failed(let message) where model.items.isEmpty:
                ContentUnavailableView("Couldn't load the chat", systemImage: "wifi.exclamationmark", description: Text(message))
            default:
                transcript
            }
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            VStack(spacing: 0) {
                if pane.agentStatus == .blocked { AgentPromptBanner(agents: agents, pane: pane) }
                if pane.agentStatus == .working { WorkingBar(agents: agents, pane: pane) }
                AgentComposer(agents: agents, pane: pane, placeholder: "Message \(pane.agent?.capitalized ?? "agent")")
            }
        }
        .task(id: app.connectionGeneration) {
            guard let backend = app.backend else { return }
            await model.run(backend)
        }
    }

    private var transcript: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 14) {
                    if model.hasOlder {
                        Button {
                            guard let backend = app.backend else { return }
                            Task { await model.loadOlder(backend) }
                        } label: {
                            if model.loadingOlder { ProgressView() } else { Text("Load earlier messages").font(.footnote) }
                        }
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 6)
                    }
                    ForEach(model.items) { item in
                        AgentChatItemView(item: item).id(item.id)
                    }
                    // Seen means the end of the conversation is on screen.
                    Color.clear.frame(height: 1).id("bottom")
                        .onAppear { atBottom = true }
                        .onDisappear { atBottom = false }
                }
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.vertical, 12)
            }
            .defaultScrollAnchor(.bottom)
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: model.appendCount) { _, _ in
                if atBottom { withAnimation(Motion.snappy) { proxy.scrollTo("bottom", anchor: .bottom) } }
            }
            .overlay(alignment: .bottomTrailing) {
                if !atBottom && !model.items.isEmpty {
                    Button {
                        withAnimation(Motion.snappy) { proxy.scrollTo("bottom", anchor: .bottom) }
                    } label: {
                        Image(systemName: "arrow.down")
                            .font(.body.weight(.semibold))
                            .foregroundStyle(Theme.Text.primary)
                            .frame(width: 38, height: 38)
                            .floatingChrome(Circle())
                    }
                    .buttonStyle(.pressable)
                    .padding(16)
                    .transition(.scale.combined(with: .opacity))
                    .accessibilityLabel("Scroll to bottom")
                }
            }
        }
    }
}

/// Shown while the agent works: what it's doing, and a way to stop it.
private struct WorkingBar: View {
    let agents: AgentsModel
    let pane: HerdrPane

    var body: some View {
        HStack(spacing: 8) {
            ProgressView().controlSize(.small)
            Text(pane.title ?? "Working…").font(.footnote).foregroundStyle(Theme.Text.secondary).lineLimit(1)
            Spacer()
            Button {
                Haptics.impact(.light)
                Task { try? await agents.sendKeys(pane, ["esc"]) }
            } label: {
                Label("Stop", systemImage: "stop.fill")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Theme.Text.primary)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 5)
                    .background(Theme.Surface.composer, in: Capsule())
            }
            .buttonStyle(.pressable)
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.vertical, 8)
        .background(Theme.Surface.background)
    }
}

/// The agent's pending question and its choices, as buttons.
private struct AgentPromptBanner: View {
    let agents: AgentsModel
    let pane: HerdrPane
    @State private var prompt: PendingPrompt?
    @State private var screen = ""
    @State private var showScreen = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                AgentStatusDot(status: .blocked)
                Text(prompt?.question ?? "Waiting for you")
                    .font(.subheadline.weight(.semibold))
                    .lineLimit(3)
                Spacer()
                Button { showScreen = true } label: { Image(systemName: "rectangle.and.text.magnifyingglass") }
                    .buttonStyle(.plain)
                    .foregroundStyle(Theme.Text.secondary)
                    .accessibilityLabel("Show screen")
            }
            if let prompt {
                ForEach(prompt.options) { option in
                    Button {
                        Haptics.selection()
                        Task { try? await agents.sendText(pane, option.number) }
                    } label: {
                        HStack(alignment: .firstTextBaseline) {
                            Text(option.number).monospacedDigit().foregroundStyle(Theme.Text.secondary)
                            Text(option.label).multilineTextAlignment(.leading).foregroundStyle(Theme.Text.primary)
                            Spacer()
                        }
                        .font(.subheadline)
                        .padding(.horizontal, 12)
                        .padding(.vertical, 9)
                        .background(option.selected ? Theme.Palette.secondary : Theme.Surface.composer,
                                    in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }
                    .buttonStyle(.pressable)
                }
            }
        }
        .padding(14)
        .background(Theme.Surface.background)
        .overlay(alignment: .top) { Rectangle().fill(Theme.Surface.separator).frame(height: 0.5) }
        .sheet(isPresented: $showScreen) {
            NavigationStack {
                ScrollView(.vertical) {
                    TerminalText(raw: screen).padding()
                }
                .defaultScrollAnchor(.bottom)
                .navigationTitle("Screen")
                .navigationBarTitleDisplayMode(.inline)
            }
            .presentationDetents([.medium, .large])
        }
        .task(id: pane.agentStatus) {
            // The prompt may still be drawing when the status flips; read twice.
            for _ in 0..<2 {
                if let text = try? await agents.screen(pane, ansi: true) {
                    screen = text
                    withAnimation(Motion.snappy) { prompt = PendingPrompt.parse(ANSIText.strip(text)) }
                }
                try? await Task.sleep(for: .milliseconds(700))
            }
        }
    }
}

// MARK: - Composer

/// Text and photos for the agent.
private struct AgentComposer: View {
    let agents: AgentsModel
    let pane: HerdrPane
    var placeholder = "Message"

    @State private var text = ""
    @State private var picks: [PhotosPickerItem] = []
    @State private var attachments: [Attachment] = []
    @State private var sending = false
    @State private var error: String?
    @State private var showKeys = false

    struct Attachment: Identifiable {
        let id = UUID()
        var thumbnail: UIImage
        var path: String?
    }

    private var canSend: Bool {
        !sending && attachments.allSatisfy { $0.path != nil }
            && (!text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !attachments.isEmpty)
    }

    var body: some View {
        VStack(spacing: 8) {
            if showKeys { AgentKeyStrip { keys in Task { try? await agents.sendKeys(pane, keys) } } }
            if let error {
                Text(error).font(.caption).foregroundStyle(Theme.Text.destructive)
                    .frame(maxWidth: .infinity, alignment: .leading).padding(.horizontal, Theme.Spacing.gutter)
            }
            if !attachments.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack {
                        ForEach(attachments) { a in
                            Image(uiImage: a.thumbnail)
                                .resizable()
                                .scaledToFill()
                                .frame(width: 64, height: 64)
                                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                                .overlay { if a.path == nil { ProgressView() } }
                                .overlay(alignment: .topTrailing) {
                                    Button { attachments.removeAll { $0.id == a.id } } label: {
                                        Image(systemName: "xmark.circle.fill").symbolRenderingMode(.palette).foregroundStyle(.white, .black.opacity(0.6))
                                    }
                                    .offset(x: 6, y: -6)
                                    .accessibilityLabel("Remove photo")
                                }
                        }
                    }
                    .padding(.horizontal, Theme.Spacing.gutter)
                    .padding(.top, 6)
                }
            }
            HStack(alignment: .bottom, spacing: 6) {
                PhotosPicker(selection: $picks, maxSelectionCount: 6, matching: .images) {
                    Image(systemName: "photo")
                        .font(.body.weight(.medium))
                        .foregroundStyle(Theme.Text.secondary)
                        .frame(width: 36, height: 36)
                }
                .accessibilityLabel("Add photos")
                Button {
                    withAnimation(Motion.snappy) { showKeys.toggle() }
                } label: {
                    Image(systemName: showKeys ? "keyboard.chevron.compact.down" : "command")
                        .font(.body.weight(.medium))
                        .foregroundStyle(Theme.Text.secondary)
                        .frame(width: 36, height: 36)
                }
                .accessibilityLabel(showKeys ? "Hide keys" : "Show keys")
                TextField(placeholder, text: $text, axis: .vertical)
                    .lineLimit(1...8)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 9)
                    .background(Theme.Surface.composer, in: RoundedRectangle(cornerRadius: Theme.Radius.composer, style: .continuous))
                Button(action: submit) {
                    Image(systemName: "arrow.up")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(canSend ? Theme.Palette.primaryForeground : Theme.Text.tertiary)
                        .frame(width: 36, height: 36)
                        .background(canSend ? Theme.accent : Theme.Surface.composer, in: Circle())
                        .symbolEffect(.pulse, isActive: sending)
                }
                .buttonStyle(.pressable)
                .disabled(!canSend)
                .accessibilityLabel("Send")
            }
            .padding(.horizontal, 10)
        }
        .padding(.vertical, 8)
        .background(Theme.Surface.background)
        .onChange(of: picks) { _, items in
            guard !items.isEmpty else { return }
            picks = []
            for item in items { Task { await attach(item) } }
        }
    }

    private func attach(_ item: PhotosPickerItem) async {
        guard let data = try? await item.loadTransferable(type: Data.self), let image = UIImage(data: data) else { return }
        let thumb = image.preparingThumbnail(of: CGSize(width: 192, height: 192)) ?? image
        let attachment = Attachment(thumbnail: thumb)
        attachments.append(attachment)
        // HEIC from the library goes up as JPEG, which every agent can read.
        let (body, mime): (Data, String) = item.supportedContentTypes.contains(.png)
            ? (data, "image/png") : (image.jpegData(compressionQuality: 0.85) ?? data, "image/jpeg")
        do {
            let path = try await agents.upload(body, mimeType: mime)
            if let i = attachments.firstIndex(where: { $0.id == attachment.id }) { attachments[i].path = path }
        } catch {
            attachments.removeAll { $0.id == attachment.id }
            self.error = error.localizedDescription
        }
    }

    private func submit() {
        let paths = attachments.compactMap(\.path)
        var message = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if !paths.isEmpty { message = (paths + [message]).filter { !$0.isEmpty }.joined(separator: " ") }
        guard !message.isEmpty else { return }
        sending = true
        error = nil
        Task {
            defer { sending = false }
            do {
                try await agents.prompt(pane, message)
                text = ""
                attachments = []
                Haptics.notify(.success)
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
