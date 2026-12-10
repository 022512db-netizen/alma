import SwiftUI

/// The model and thinking level a new agent chat starts on, as two chips
/// over its composer until the first message goes (WorktreeCreatingView).
struct AgentLaunchChips: View {
    let picker: AgentLaunchPicker

    var body: some View {
        HStack(spacing: 0) {
            AgentPickerChips(state: picker.state, onModel: { model, custom in
                Haptics.selection()
                picker.choose(model: model, custom: custom)
            }, onEffort: { level in
                Haptics.selection()
                picker.choose(effort: level)
            })
            Spacer(minLength: 0)
        }
    }
}

/// A chat's model and thinking level as two chips: a new chat's, picked
/// for its start, and a running Claude Code chat's, switched with `/model`
/// and `/effort` (AgentComposer). The model opens a sheet (pi and omp list
/// hundreds, by provider); the level is a menu of what the model takes,
/// least to most.
struct AgentPickerChips: View {
    let state: AgentPickerState
    var onModel: (_ model: String?, _ custom: Bool) -> Void
    var onEffort: (_ level: String?) -> Void
    @State private var choosingModel = false

    var body: some View {
        HStack(spacing: 8) {
            if state.showsModel {
                Button {
                    Haptics.selection()
                    choosingModel = true
                } label: {
                    chip(icon: "cpu", text: state.modelName, set: state.modelSet)
                }
                .buttonStyle(.pressable)
                .floatingChrome(Capsule())
                .accessibilityLabel("Model")
                .accessibilityValue(state.modelName)
                .accessibilityIdentifier("launchModel")
            }
            if !state.efforts.isEmpty {
                Menu {
                    Picker("Effort", selection: Binding(get: { state.effort }, set: { onEffort($0) })) {
                        Text(state.defaultEffortRow).tag(String?.none)
                        ForEach(state.efforts, id: \.self) { level in
                            Text(AgentLaunch.effortName(level)).tag(Optional(level))
                        }
                    }
                    .pickerStyle(.inline)
                    if state.stale {
                        Section { Text("Update Alma on the computer to see which is in use") }
                    }
                } label: {
                    chip(icon: "brain", text: state.effortName, set: state.effortSet)
                }
                .menuOrder(.fixed)
                .fixedSize()
                .buttonStyle(.pressable)
                .floatingChrome(Capsule())
                .accessibilityLabel("Effort")
                .accessibilityValue(state.effortName)
                .accessibilityIdentifier("launchEffort")
                .transition(.opacity)
            }
        }
        .animation(Motion.enter, value: state.efforts.isEmpty)
        .sheet(isPresented: $choosingModel) {
            AgentModelSheet(state: state, onModel: onModel)
        }
        #if DEBUG
        .onAppear {
            if ProcessInfo.processInfo.environment["ALMA_DEV_LAUNCH_MODELS"] != nil { choosingModel = true }
        }
        #endif
    }

    /// A pick reads in the primary ink; the agent's own default stays quiet.
    private func chip(icon: String, text: String, set: Bool) -> some View {
        HStack(spacing: 5) {
            Image(systemName: icon)
                .font(.caption.weight(.medium))
                .foregroundStyle(Theme.Text.secondary)
            Text(text)
                .font(.footnote.weight(.medium))
                .foregroundStyle(set ? Theme.Text.primary : Theme.Text.secondary)
                .lineLimit(1)
                .truncationMode(.middle)
            Image(systemName: "chevron.up.chevron.down")
                .font(.system(size: 9, weight: .semibold))
                .foregroundStyle(Theme.Text.tertiary)
        }
        .padding(.horizontal, 11)
        .frame(height: Self.height)
        .contentShape(Capsule())
        .animation(Motion.snappy, value: text)
    }

    static let height: CGFloat = 30
}

/// The models a chat can start on or switch to: the agent's default (a
/// new chat), then each provider's, searchable once the list is long.
/// Typing an id the host doesn't list offers it as is.
struct AgentModelSheet: View {
    let state: AgentPickerState
    var onModel: (_ model: String?, _ custom: Bool) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var typing = false
    @State private var typed = ""

    private var launch: AgentLaunch { state.launch }
    private var long: Bool { launch.models.count > 12 }
    private var picked: String? { state.model }

    var body: some View {
        NavigationStack {
            ScrollViewReader { proxy in
                list
                    .onAppear {
                        // A long list opens where the pick is; a short one from its top.
                        if long, let picked = picked ?? state.unlisted { proxy.scrollTo(picked, anchor: .center) }
                    }
            }
            .navigationTitle("Model")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button { dismiss() } label: { Image(systemName: "xmark") }
                        .accessibilityLabel("Close")
                }
            }
        }
        .presentationDetents(long ? [.large] : [.medium, .large])
        .presentationContentInteraction(.resizes)
        .presentationDragIndicator(.visible)
        .alert("Custom model", isPresented: $typing) {
            TextField("Model ID", text: $typed)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
            Button("Use") { choose(HerdrAgentSettings.customModel(typed), custom: true) }
                .disabled(HerdrAgentSettings.customModel(typed).map(AgentLaunch.validModel) != true)
            Button("Cancel", role: .cancel) {}
        } message: {
            if let note = state.customNote { Text(note) }
        }
    }

    @ViewBuilder
    private var list: some View {
        let q = query.trimmingCharacters(in: .whitespaces)
        let sections = launch.sections.compactMap { s -> (group: String?, models: [AgentLaunchModel])? in
            let ms = s.models.filter { AgentLaunch.matches($0, q) }
            return ms.isEmpty ? nil : (s.group, ms)
        }
        let typedID = q.isEmpty || launch.model(q) != nil || !AgentLaunch.validModel(q) ? nil : q
        let rows = List {
            if q.isEmpty, state.offersDefault || state.unlisted != nil {
                Section {
                    if state.offersDefault {
                        row(state.defaultModelRow, id: nil, description: nil, checked: picked == nil && state.unlisted == nil) { choose(nil) }
                    }
                    // A model in use, or typed, that the host doesn't list stays where it can be seen.
                    if let m = state.unlisted {
                        let name = HerdrAgentSettings.displayName(m)
                        row(name, id: name == m ? nil : m, description: nil, checked: true, mono: name == m) { dismiss() }
                            .id(m)
                    }
                }
            }
            ForEach(sections, id: \.group) { s in
                Section {
                    ForEach(s.models) { m in
                        row(m.name, id: m.label == nil || m.label == m.id ? nil : m.id, description: m.description, checked: m.id == picked) { choose(m.id) }
                            .id(m.id)
                    }
                } header: {
                    if let g = s.group {
                        Text(g)
                            .font(.footnote.weight(.medium))
                            .foregroundStyle(Theme.Text.secondary)
                            .textCase(nil)
                    }
                }
            }
            if let typedID {
                Section {
                    row(String(localized: "Use “\(typedID)”"), id: nil, description: nil, checked: false) { choose(typedID, custom: true) }
                }
            } else if !long {
                Section {
                    row(String(localized: "Custom model…"), id: nil, description: nil, checked: false) {
                        typed = ""
                        typing = true
                    }
                }
            }
            if state.stale, q.isEmpty {
                Section {
                    Text("Update Alma on the computer to see which is in use")
                        .font(.footnote)
                        .foregroundStyle(Theme.Text.secondary)
                        .padding(.horizontal, 14)
                        .listRowInsets(EdgeInsets(top: 8, leading: 8, bottom: 8, trailing: 8))
                        .listRowSeparator(.hidden)
                        .listRowBackground(Color.clear)
                }
            }
        }
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.background)
        .contentMargins(.top, 4, for: .scrollContent)
        if long {
            rows.searchable(text: $query, placement: .navigationBarDrawer(displayMode: .always), prompt: "Search models")
        } else {
            rows
        }
    }

    private func choose(_ model: String?, custom: Bool = false) {
        onModel(model, custom)
        dismiss()
    }

    /// A model: its name, its id in mono where the name isn't it, and what
    /// its catalog says; a check on the one picked.
    private func row(_ name: String, id: String?, description: String?, checked: Bool, mono: Bool = false, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(name)
                        .font(mono ? .body.monospaced() : .body)
                        .foregroundStyle(Theme.Text.primary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    if let id {
                        Text(id)
                            .font(.caption.monospaced())
                            .foregroundStyle(Theme.Text.secondary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                    if let description {
                        Text(description)
                            .font(.footnote)
                            .foregroundStyle(Theme.Text.secondary)
                            .lineLimit(2)
                    }
                }
                Spacer(minLength: 8)
                if checked {
                    Image(systemName: "checkmark")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(Theme.Text.primary)
                        .transition(.opacity)
                }
            }
            .padding(.vertical, 6)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 14)
        .listRowInsets(EdgeInsets(top: 1, leading: 8, bottom: 1, trailing: 8))
        .listRowSeparator(.hidden)
        .listRowBackground(Color.clear)
        .accessibilityAddTraits(checked ? .isSelected : [])
    }
}
