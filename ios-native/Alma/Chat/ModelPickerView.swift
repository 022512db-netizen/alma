// Searchable, provider-grouped model sheet plus a thinking-effort row when
// the chosen model supports it.

import SwiftUI

struct ModelPickerView: View {
    @AppEnvironment private var app
    @Environment(\.dismiss) private var dismiss
    /// The open chat, when there is one: picking then switches that chat,
    /// not just the default for new chats.
    var threadId: String? = nil
    var threadModel: String? = nil
    /// The open chat's own thinking level; picking one switches that chat.
    var threadEffort: String? = nil
    @State private var query = ""

    /// Favorites first (as starred on the Mac), then providers A→Z. A starred
    /// model also stays in its provider's section, like the Mac picker.
    private var grouped: [(key: String, title: String, models: [ModelInfo])] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        let filtered = q.isEmpty ? app.models : app.models.filter { $0.name.lowercased().contains(q) || $0.modelId.lowercased().contains(q) || $0.providerName.lowercased().contains(q) }
        let byId = Dictionary(filtered.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        let favorites = app.settings.favoriteModels.compactMap { byId[$0] }
        let dict = Dictionary(grouping: filtered, by: \.providerName)
        let providers = dict.keys.sorted().map { (key: "provider:\($0)", title: $0, models: dict[$0]!) }
        return favorites.isEmpty ? providers : [(key: "favorites", title: String(localized: "Favorites"), models: favorites)] + providers
    }

    private var currentId: String? { threadModel ?? app.selectedModel }
    private var selected: ModelInfo? { app.models.first { $0.id == currentId } }

    var body: some View {
        @Bindable var app = app
        NavigationStack {
            List {
                if let s = selected, s.reasoning {
                    Section("Thinking") {
                        Picker("Effort", selection: Binding(get: { threadEffort ?? app.reasoningEffort ?? "medium" }, set: { effort in
                            app.reasoningEffort = effort
                            if let threadId { Task { await app.setThreadEffort(threadId, to: effort) } }
                        })) {
                            ForEach(s.reasoningLevels.isEmpty ? ["low", "medium", "high"] : s.reasoningLevels, id: \.self) { level in
                                Text(level.capitalized).tag(level)
                            }
                        }
                        .pickerStyle(.segmented)
                    }
                }
                ForEach(grouped, id: \.key) { group in
                    Section(group.title) {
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
        .task {
            await app.refreshModels()
            await app.refreshSettings()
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
