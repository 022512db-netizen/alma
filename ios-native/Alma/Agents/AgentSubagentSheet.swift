// A Claude Code subagent (an Agent/Task tool call) in an agent pane: its own
// transcript, read from the file Claude Code writes beside the session,
// followed while it runs.

import SwiftUI

extension EnvironmentValues {
    /// The herdr pane whose chat is on screen, so a subagent's card can ask for its transcript.
    @Entry var herdrPaneID: String? = nil
}

@MainActor
@Observable
final class AgentSubagentModel {
    enum Phase: Equatable {
        case loading
        case ready
        case missing
        /// The Mac's Alma predates subagent transcripts.
        case outdated
        case failed(String)
    }

    let paneID: String
    let toolID: String
    private(set) var items: [HerdrChatItem] = []
    private(set) var phase: Phase = .loading
    private(set) var agentType: String?
    private(set) var finished = false

    init(paneID: String, toolID: String) {
        self.paneID = paneID
        self.toolID = toolID
    }

    /// Reloads the transcript every two seconds until the subagent finishes.
    func run(_ backend: any Backend) async {
        while !Task.isCancelled {
            await load(backend)
            if finished || phase == .missing || phase == .outdated { return }
            try? await Task.sleep(for: .seconds(2))
        }
    }

    private func load(_ backend: any Backend) async {
        var c = URLComponents()
        c.path = "/api/herdr/subagent"
        c.queryItems = [
            URLQueryItem(name: "pane", value: paneID),
            URLQueryItem(name: "tool", value: toolID),
            URLQueryItem(name: "limit", value: "400"),
        ]
        do {
            let r = try await backend.get(c.string ?? c.path)
            let json = r.json
            if let code = json?["error"]?["code"]?.string {
                // An older Claude Code keeps no file per subagent.
                if items.isEmpty { phase = code == "subagent_not_found" ? .missing : .failed(code) }
                return
            }
            guard let page = HerdrChatPage(json?["page"]) else {
                if items.isEmpty { phase = r.status == 404 ? .outdated : .failed("The computer answered with HTTP \(r.status).") }
                return
            }
            if page.items != items { items = page.items }
            agentType = json?["agent"]?["type"]?.string
            finished = json?["agent"]?["finished"]?.bool ?? false
            phase = .ready
        } catch {
            if items.isEmpty { phase = .failed(error.localizedDescription) }
        }
    }
}

struct AgentSubagentSheet: View {
    let paneID: String
    let tool: HerdrToolCall
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    @State private var model: AgentSubagentModel

    init(paneID: String, tool: HerdrToolCall) {
        self.paneID = paneID
        self.tool = tool
        _model = State(initialValue: AgentSubagentModel(paneID: paneID, toolID: tool.id))
    }

    private var running: Bool { !tool.done && !model.finished }

    var body: some View {
        NavigationStack {
            content
                .navigationTitle(model.agentType ?? tool.string("subagent_type") ?? "Subagent")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { dismiss() }
                    }
                }
        }
        .presentationDetents([.medium, .large])
        .task {
            guard let backend = app.backend else { return }
            await model.run(backend)
        }
    }

    @ViewBuilder private var content: some View {
        switch model.phase {
        case .loading:
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        case .missing, .outdated:
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    header
                    Text(model.phase == .outdated
                         ? "Update Alma on your computer to follow the subagent's own steps. Its result is below."
                         : "This Claude Code version keeps no transcript for the subagent.")
                        .font(.footnote)
                        .foregroundStyle(Theme.Text.secondary)
                    if let result = tool.result, !result.isEmpty { MarkdownText(text: result) }
                }
                .padding(Theme.Spacing.gutter)
            }
        case .failed(let message):
            ContentUnavailableView("Couldn't load the subagent", systemImage: "exclamationmark.triangle", description: Text(message))
        case .ready:
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 14) {
                    header
                    ForEach(model.items) { AgentChatItemView(item: $0).id($0.id) }
                    if running {
                        ProgressView().frame(maxWidth: .infinity).padding(.vertical, 8)
                    }
                }
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.vertical, 12)
            }
            .defaultScrollAnchor(running ? .bottom : .top)
            .scrollDismissesKeyboard(.interactively)
        }
    }

    private var header: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let description = tool.string("description") {
                Text(description).font(.title3.weight(.semibold))
            }
            HStack(spacing: 6) {
                if running {
                    Text("Working")
                } else if tool.isError {
                    Text("Failed")
                } else {
                    Text("Done")
                }
                let calls = model.items.filter { $0.kind == .tool }.count
                if calls > 0 { Text("· \(calls) tool call\(calls == 1 ? "" : "s")") }
            }
            .font(.footnote)
            .foregroundStyle(Theme.Text.secondary)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
