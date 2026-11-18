// New project from the phone: walk the computer's folders (GET
// /api/fs/browse, folders only) starting at its home folder, and make the
// one on screen a project (POST /api/workspaces). A folder that already is
// a project just opens it.

import SwiftUI

struct NewProjectSheet: View {
    @AppEnvironment private var app
    @Environment(\.dismiss) private var dismiss
    /// The project made (or found), once it is in the list.
    var onCreated: (Workspace) -> Void

    /// The folder the stack starts from: home at first, its parent after
    /// "Enclosing Folder" (above the start there is no back button).
    @State private var root: String? = {
        #if DEBUG
        // Headless screenshots: start somewhere other than home.
        if let p = ProcessInfo.processInfo.environment["ALMA_DEV_NEWPROJECT_PATH"], !p.isEmpty { return p }
        #endif
        return nil
    }()
    @State private var stack: [String] = []
    @AppStorage("newProject.showHidden") private var showHidden = false
    @State private var creating = false
    @State private var error: String?

    var body: some View {
        NavigationStack(path: $stack) {
            FolderPage(path: root, isRoot: true, showHidden: $showHidden, creating: creating, onUp: goUp, onHome: goHome, onPick: create)
                .id(root ?? "~")
                .navigationDestination(for: String.self) { p in
                    FolderPage(path: p, isRoot: false, showHidden: $showHidden, creating: creating, onUp: goUp, onHome: goHome, onPick: create)
                }
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                }
        }
        .tint(Theme.accent)
        .interactiveDismissDisabled(creating)
        .alert("Couldn't create the project", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(error ?? "")
        }
    }

    private func goUp(from listing: FolderListing) {
        guard let parent = listing.parent else { return }
        Haptics.selection()
        if stack.isEmpty {
            root = parent
        } else {
            stack.removeLast()
        }
    }

    private func goHome() {
        Haptics.selection()
        stack = []
        root = nil
    }

    private func create(_ path: String) {
        guard !creating else { return }
        creating = true
        Task {
            defer { creating = false }
            do {
                let ws = try await app.createProject(path: path)
                Haptics.notify(.success)
                dismiss()
                onCreated(ws)
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}

/// One folder: its subfolders to step into, and "Use This Folder".
private struct FolderPage: View {
    @AppEnvironment private var app
    /// Nil: the computer's home folder.
    let path: String?
    let isRoot: Bool
    @Binding var showHidden: Bool
    let creating: Bool
    var onUp: (FolderListing) -> Void
    var onHome: () -> Void
    var onPick: (String) -> Void

    @State private var listing: FolderListing?
    @State private var error: String?

    /// Shown as on the computer's own terminal: home as `~`.
    private func display(_ p: String, home: String) -> String {
        if p == home { return "~" }
        if p.hasPrefix(home + "/") || p.hasPrefix(home + "\\") { return "~" + p.dropFirst(home.count) }
        return p
    }

    /// A path's last name; a Windows computer's paths use `\` (`D:\` is "D:").
    private func lastComponent(_ p: String) -> String {
        var s = Substring(p)
        while let c = s.last, c == "/" || c == "\\" { s = s.dropLast() }
        if let i = s.lastIndex(where: { $0 == "/" || $0 == "\\" }) { s = s[s.index(after: i)...] }
        return String(s)
    }

    private var title: String {
        guard let listing else { return path.map(lastComponent) ?? String(localized: "Home") }
        if listing.path == listing.home { return String(localized: "Home") }
        let last = lastComponent(listing.path)
        return last.isEmpty ? listing.path : last
    }

    /// The project this folder already is, if any.
    private var existing: Workspace? {
        guard let p = listing?.path else { return nil }
        return app.projectWorkspaces.first { $0.path == p }
    }

    var body: some View {
        List {
            if let listing {
                Section {
                    if listing.entries.isEmpty {
                        Text(showHidden ? "No folders inside." : "No folders inside. Hidden folders aren't shown.")
                            .font(.subheadline)
                            .foregroundStyle(Theme.Text.secondary)
                            .listRowBackground(Theme.Surface.cell)
                    }
                    ForEach(listing.entries) { e in
                        NavigationLink(value: e.path) {
                            FolderRow(name: e.name, isProject: app.projectWorkspaces.contains { $0.path == e.path })
                        }
                        .listRowBackground(Theme.Surface.cell)
                    }
                } header: {
                    Text(display(listing.path, home: listing.home))
                        .font(.footnote.monospaced())
                        .textCase(nil)
                        .lineLimit(2)
                        .truncationMode(.head)
                } footer: {
                    if listing.truncated { Text("Only the first \(listing.entries.count) folders are shown.") }
                }
            } else if let error {
                ContentUnavailableView {
                    Label("Can't open this folder", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                } actions: {
                    Button("Try Again") { Task { await load() } }
                }
                .listRowBackground(Color.clear)
            } else {
                ProgressView()
                    .frame(maxWidth: .infinity)
                    .listRowBackground(Color.clear)
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.grouped)
        .navigationTitle(title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Menu {
                    if isRoot, let listing, listing.parent != nil {
                        Button { onUp(listing) } label: { Label("Enclosing Folder", systemImage: "arrow.up") }
                    }
                    Button { onHome() } label: { Label("Home", systemImage: "house") }
                    Toggle(isOn: $showHidden) { Label("Show Hidden Folders", systemImage: "eye") }
                } label: {
                    Image(systemName: "ellipsis")
                }
                .accessibilityLabel("Options")
            }
        }
        .safeAreaInset(edge: .bottom) {
            // A Windows computer's drive list is a place to pass through, not a folder.
            if let listing, !listing.drives {
                Button {
                    // An existing project goes through the same call: the server hands it back.
                    onPick(listing.path)
                } label: {
                    Group {
                        if creating {
                            ProgressView().tint(.white)
                        } else {
                            Text(existing == nil ? "Use This Folder" : "Open Project")
                        }
                    }
                    .font(.body.weight(.semibold))
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 6)
                }
                .buttonStyle(.borderedProminent)
                .disabled(creating)
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.bottom, 8)
                .padding(.top, 8)
                .frame(maxWidth: .infinity)
                .background(Theme.Surface.grouped.ignoresSafeArea(edges: .bottom))
            }
        }
        .task(id: showHidden) { await load() }
    }

    private func load() async {
        guard let api = app.api else {
            error = String(localized: "Not connected to your computer.")
            return
        }
        error = nil
        do {
            let l = try await api.browseFolders(listing?.path ?? path, showHidden: showHidden)
            listing = l
        } catch {
            if listing == nil { self.error = error.localizedDescription }
        }
    }
}

private struct FolderRow: View {
    let name: String
    let isProject: Bool

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: isProject ? "folder.fill" : "folder")
                .font(.system(size: 15))
                .foregroundStyle(isProject ? Theme.accent : Theme.Text.secondary)
                .frame(width: 22)
            Text(name)
                .foregroundStyle(Theme.Text.primary)
                .lineLimit(1)
                .frame(maxWidth: .infinity, alignment: .leading)
            if isProject {
                Text("Project")
                    .font(.caption)
                    .foregroundStyle(Theme.Text.secondary)
            }
        }
    }
}
