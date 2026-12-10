import SwiftUI

/// The model and thinking level a new agent chat starts on, as two chips
/// over its composer until the first message goes (WorktreeCreatingView).
/// The model opens a sheet (pi and omp list hundreds, by provider); the
/// level is a menu of what the model takes, least to most.
struct AgentLaunchChips: View {
    let picker: AgentLaunchPicker
    @State private var choosingModel = false

    var body: some View {
        HStack(spacing: 8) {
            if picker.showsModel {
                Button {
                    Haptics.selection()
                    choosingModel = true
                } label: {
                    chip(icon: "cpu", text: picker.modelName, set: picker.pick.model != nil)
                }
                .buttonStyle(.pressable)
                .floatingChrome(Capsule())
                .accessibilityLabel("Model")
                .accessibilityValue(picker.modelName)
                .accessibilityIdentifier("launchModel")
            }
            if !picker.efforts.isEmpty {
                Menu {
                    Picker("Effort", selection: Binding(get: { picker.pick.effort }, set: { level in
                        Haptics.selection()
                        picker.choose(effort: level)
                    })) {
                        Text("Default").tag(String?.none)
                        ForEach(picker.efforts, id: \.self) { level in
                            Text(AgentLaunch.effortName(level)).tag(Optional(level))
                        }
                    }
                    .pickerStyle(.inline)
                } label: {
                    chip(icon: "brain", text: picker.effortName, set: picker.pick.effort != nil)
                }
                .menuOrder(.fixed)
                .fixedSize()
                .buttonStyle(.pressable)
                .floatingChrome(Capsule())
                .accessibilityLabel("Effort")
                .accessibilityValue(picker.effortName)
                .accessibilityIdentifier("launchEffort")
                .transition(.opacity)
            }
            Spacer(minLength: 0)
        }
        .animation(Motion.enter, value: picker.efforts.isEmpty)
        .sheet(isPresented: $choosingModel) {
            AgentModelSheet(picker: picker)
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
        .frame(height: 30)
        .contentShape(Capsule())
    }
}

/// The models a new chat can start on: the agent's default, then each
/// provider's, searchable once the list is long. Typing an id the host
/// doesn't list offers it as is.
struct AgentModelSheet: View {
    let picker: AgentLaunchPicker
    @Environment(\.dismiss) private var dismiss
    @State private var query = ""
    @State private var typing = false
    @State private var typed = ""

    private var launch: AgentLaunch { picker.launch ?? AgentLaunch() }
    private var long: Bool { launch.models.count > 12 }
    private var picked: String? { picker.pick.model }

    var body: some View {
        NavigationStack {
            ScrollViewReader { proxy in
                list
                    .onAppear {
                        // A long list opens where the pick is; a short one from its top.
                        if long, let picked { proxy.scrollTo(picked, anchor: .center) }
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
            if q.isEmpty {
                Section {
                    row(String(localized: "Default"), id: nil, description: nil, checked: picked == nil) { choose(nil) }
                    // A typed model the host doesn't list stays where it can be seen.
                    if let m = picked, launch.model(m) == nil {
                        row(m, id: nil, description: nil, checked: true, mono: true) { dismiss() }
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
        Haptics.selection()
        picker.choose(model: model, custom: custom)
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
