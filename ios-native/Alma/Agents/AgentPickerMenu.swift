import SwiftUI

/// A chat's model and thinking level behind the brain button to the right
/// of +: a new chat's, picked for its start (WorktreeCreatingView), and a
/// running Claude Code chat's, switched with `/model` and `/effort`
/// (AgentComposer); one menu, whichever it is. The checks sit on what
/// runs: a pick, else what the agent starts on with no flags. A short list
/// is the menu's own rows; a long one (pi and omp list hundreds, by
/// provider) opens the searchable sheet. `extra` adds a running chat's own
/// rows (Compact context).
struct AgentPickerMenu<Extra: View>: View {
    let state: AgentPickerState
    /// What `extra` shows, for a running chat its permission mode: the
    /// menu redraws only when this or `state` changes (see PickerMenu).
    var extraKey: AnyHashable = 0
    var onModel: (_ model: String?, _ custom: Bool) -> Void
    var onEffort: (_ level: String?) -> Void
    @ViewBuilder var extra: () -> Extra
    @State private var choosingModel = false
    @State private var typing = false
    @State private var typed = ""
    @State private var actions = PickerActions()

    var body: some View {
        // Rows built on an earlier redraw call what the composer passes now.
        let _ = actions.set(onModel: onModel, onEffort: onEffort)
        PickerMenu(state: state, extraKey: extraKey, actions: actions,
                   choosingModel: $choosingModel, typing: $typing, typed: $typed, extra: extra)
            .equatable()
            .accessibilityLabel("Model and effort")
            .accessibilityValue(state.efforts.isEmpty ? state.modelName : "\(state.modelName) · \(state.effortName)")
            .accessibilityIdentifier("agentPicker")
            .sheet(isPresented: $choosingModel) {
                AgentModelSheet(state: state, onModel: onModel)
            }
            .alert("Custom model", isPresented: $typing) {
                TextField("Model ID", text: $typed)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                Button("Use") { onModel(HerdrAgentSettings.customModel(typed), true) }
                    .disabled(HerdrAgentSettings.customModel(typed).map(AgentLaunch.validModel) != true)
                Button("Cancel", role: .cancel) {}
            } message: {
                if let note = state.customNote { Text(note) }
            }
            #if DEBUG
            .onAppear {
                if ProcessInfo.processInfo.environment["ALMA_DEV_LAUNCH_MODELS"] != nil { choosingModel = true }
            }
            #endif
    }
}

/// The callbacks the menu's rows call, kept up to date by AgentPickerMenu
/// without redrawing the menu.
private final class PickerActions {
    var onModel: (_ model: String?, _ custom: Bool) -> Void = { _, _ in }
    var onEffort: (_ level: String?) -> Void = { _ in }

    func set(onModel: @escaping (_ model: String?, _ custom: Bool) -> Void, onEffort: @escaping (_ level: String?) -> Void) {
        self.onModel = onModel
        self.onEffort = onEffort
    }
}

/// The menu itself, redrawn only when what it shows changes. An agent at
/// work redraws its composer several times a second, and each redraw of a
/// Menu's content rebuilds the open menu: scrolled down a long one (the
/// keyboard up leaves it little room), it jumped back to its top.
private struct PickerMenu<Extra: View>: View, Equatable {
    let state: AgentPickerState
    let extraKey: AnyHashable
    let actions: PickerActions
    @Binding var choosingModel: Bool
    @Binding var typing: Bool
    @Binding var typed: String
    let extra: () -> Extra

    nonisolated static func == (a: Self, b: Self) -> Bool {
        MainActor.assumeIsolated { a.state == b.state && a.extraKey == b.extraKey && a.actions === b.actions }
    }

    /// The models fit in the menu: a short list in one group.
    private var inline: Bool {
        state.launch.models.count <= 10 && state.launch.sections.count <= 1
    }

    var body: some View {
        Menu {
            if state.showsModel {
                Section("Model") {
                    if inline { modelRows } else {
                        Button { choosingModel = true } label: {
                            Label(state.modelName, systemImage: "cpu")
                        }
                    }
                }
            }
            if !state.efforts.isEmpty {
                Section("Effort") {
                    ForEach(state.efforts, id: \.self) { level in
                        toggle(AgentLaunch.effortName(level), on: state.effort == level) { actions.onEffort(level) }
                    }
                }
            }
            extra()
            if state.stale {
                Section { Text("Update Alma on the computer to see which is in use") }
            }
        } label: {
            Image(systemName: "brain")
                .font(.body.weight(.medium))
                .foregroundStyle(Theme.Text.primary)
                .frame(width: ComposerRowLayout.control, height: ComposerRowLayout.control)
                .contentShape(Circle())
        }
        .menuOrder(.fixed)
        .floatingChrome(Circle())
        .buttonStyle(.pressable)
    }

    @ViewBuilder
    private var modelRows: some View {
        // A model in use that the list doesn't hold stays where it can be seen.
        if let m = state.unlisted {
            toggle(HerdrAgentSettings.displayName(m), on: true) {}
        }
        // Only a computer too old to name its default keeps the row.
        if state.offersDefault {
            toggle(state.defaultModelRow, on: state.model == nil && state.unlisted == nil) { actions.onModel(nil, false) }
        }
        ForEach(state.launch.models) { m in
            toggle(m.name, on: m.id == state.model) { actions.onModel(m.id, false) }
        }
        Button("Custom model…") {
            typed = ""
            typing = true
        }
    }

    /// Toggles, not buttons with a Label on the chosen one: a menu keeps
    /// one checkmark column for toggles, so every name starts at the same
    /// edge whether it is chosen or not.
    private func toggle(_ name: String, on: Bool, _ action: @escaping () -> Void) -> some View {
        Toggle(name, isOn: Binding(get: { on }, set: { _ in action() }))
    }
}

extension AgentPickerMenu where Extra == EmptyView {
    init(state: AgentPickerState, onModel: @escaping (_ model: String?, _ custom: Bool) -> Void, onEffort: @escaping (_ level: String?) -> Void) {
        self.init(state: state, onModel: onModel, onEffort: onEffort, extra: { EmptyView() })
    }
}

/// A new chat's brain button: the picks are kept for its start.
struct AgentLaunchMenu: View {
    let picker: AgentLaunchPicker

    var body: some View {
        AgentPickerMenu(state: picker.state, extraKey: picker.effectivePermissionMode, onModel: { model, custom in
            Haptics.selection()
            picker.choose(model: model, custom: custom)
        }, onEffort: { level in
            Haptics.selection()
            picker.choose(effort: level)
        }) {
            if picker.supportsPermissionMode {
                Section("Permission mode") {
                    let cur = picker.effectivePermissionMode
                    Toggle("Ask every time", isOn: Binding(get: { cur == "ask" }, set: { _ in
                        Haptics.selection()
                        picker.choose(permissionMode: "ask")
                    }))
                    Toggle("Full access", isOn: Binding(get: { cur == "bypass" }, set: { _ in
                        Haptics.selection()
                        picker.choose(permissionMode: "bypass")
                    }))
                }
            }
        }
    }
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
