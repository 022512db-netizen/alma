// Searchable, provider-grouped model sheet plus a thinking-effort row when
// the chosen model supports it.

import SwiftUI

struct ModelPickerView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    /// The open chat, when there is one: picking then switches that chat,
    /// not just the default for new chats.
    var threadId: String? = nil
    var threadModel: String? = nil
    @State private var query = ""

    private var grouped: [(provider: String, models: [ModelInfo])] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        let filtered = q.isEmpty ? app.models : app.models.filter { $0.name.lowercased().contains(q) || $0.modelId.lowercased().contains(q) || $0.providerName.lowercased().contains(q) }
        let dict = Dictionary(grouping: filtered, by: \.providerName)
        return dict.keys.sorted().map { ($0, dict[$0]!) }
    }

    private var currentId: String? { threadModel ?? app.selectedModel }
    private var selected: ModelInfo? { app.models.first { $0.id == currentId } }

    var body: some View {
        @Bindable var app = app
        NavigationStack {
            List {
                if let s = selected, s.reasoning {
                    Section("Thinking") {
                        Picker("Effort", selection: Binding(get: { app.reasoningEffort ?? "medium" }, set: { app.reasoningEffort = $0 })) {
                            ForEach(s.reasoningLevels.isEmpty ? ["low", "medium", "high"] : s.reasoningLevels, id: \.self) { level in
                                Text(level.capitalized).tag(level)
                            }
                        }
                        .pickerStyle(.segmented)
                    }
                }
                ForEach(grouped, id: \.provider) { group in
                    Section(group.provider) {
                        ForEach(group.models) { m in
                            Button {
                                app.selectedModel = m.id
                                if let threadId { Task { await app.setThreadModel(threadId, to: m.id) } }
                                Haptics.selection()
                                dismiss()
                            } label: {
                                HStack {
                                    VStack(alignment: .leading, spacing: 2) {
                                        Text(m.name).foregroundStyle(.primary)
                                        HStack(spacing: 6) {
                                            if m.reasoning { Tag("thinking") }
                                            if m.vision { Tag("vision") }
                                        }
                                    }
                                    Spacer()
                                    if m.id == currentId {
                                        Image(systemName: "checkmark").foregroundStyle(Theme.accent).fontWeight(.semibold)
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.grouped)
            .listRowBackground(Theme.Surface.cell)
            .searchable(text: $query, prompt: "Search models")
            .navigationTitle("Model")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        }
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
    }

    private func Tag(_ t: String) -> some View {
        Text(t).font(.caption2).foregroundStyle(.secondary)
            .padding(.horizontal, 6).padding(.vertical, 2)
            .background(Theme.Surface.code, in: Capsule())
    }
}
