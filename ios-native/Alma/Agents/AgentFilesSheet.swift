// The folder an agent works in, browsed from the phone: read-only, through
// the same Files list and preview as a chat's project. The Mac serves only
// what is inside the pane's working directory.

import SwiftUI

@MainActor
@Observable
final class AgentFilesModel: FileSource, Identifiable {
    let paneID: String
    nonisolated var id: String { paneID }
    @ObservationIgnored private let backend: any Backend

    private(set) var files: [FileNode] = []
    private(set) var filesLoaded = false
    private(set) var filesError: String?

    var showHidden: Bool = UserDefaults.standard.bool(forKey: "agentFiles.showHidden") {
        didSet {
            guard oldValue != showHidden else { return }
            UserDefaults.standard.set(showHidden, forKey: "agentFiles.showHidden")
            Task { await loadFiles() }
        }
    }

    init(paneID: String, backend: any Backend) {
        self.paneID = paneID
        self.backend = backend
    }

    var hasNoFolder: Bool { false }

    private func path(_ endpoint: String, _ items: [URLQueryItem]) -> String {
        var c = URLComponents()
        c.path = endpoint
        c.queryItems = [URLQueryItem(name: "pane", value: paneID)] + items
        return c.string ?? c.path
    }

    /// An older Alma on the Mac has no such route: its catch-all answers
    /// 404 "Route not found".
    private func checked(_ r: HTTPResponse) throws -> HTTPResponse {
        if r.isOK { return r }
        if r.status == 404, (r.json?["error"]?.string ?? "Route not found") == "Route not found" {
            throw APIError(status: 404, message: String(localized: "Update Alma on your computer to browse an agent's files."))
        }
        throw APIError(status: r.status, message: r.json?["error"]?.string ?? "HTTP \(r.status)")
    }

    func loadFiles() async {
        do {
            let r = try checked(await backend.get(path("/api/herdr/files", [URLQueryItem(name: "showHiddenFiles", value: String(showHidden))])))
            guard let list = r.json?["files"]?.array else {
                throw APIError(status: r.status, message: "Bad file list payload (\(r.body.count) bytes)")
            }
            files = FileNode.sorted(list.compactMap(FileNode.init))
            filesError = nil
        } catch {
            if error.isCancellation { return }
            if files.isEmpty { filesError = error.localizedDescription }
        }
        filesLoaded = true
    }

    func children(of path: String?) -> [FileNode] {
        guard let path, !path.isEmpty else { return files }
        return FileNode.find(path, in: files)?.children ?? []
    }

    func fileContent(_ file: String) async throws -> FileContent {
        let r = try checked(await backend.get(path("/api/herdr/files/content", [
            URLQueryItem(name: "path", value: file),
            URLQueryItem(name: "maxBytes", value: "400000"),
        ])))
        guard let j = r.json else { throw APIError(status: r.status, message: "Bad file payload") }
        return FileContent(j)
    }

    func fileBytes(_ file: String) async throws -> Data {
        try checked(await backend.get(path("/api/herdr/files/binary", [URLQueryItem(name: "path", value: file)]))).body
    }

    /// No live updates: pull to refresh, or reopen the file.
    func version(of path: String) -> Int? { nil }
}

struct AgentFilesSheet: View {
    @Bindable var model: AgentFilesModel
    /// The folder's name, for the root's title.
    let title: String
    @Environment(\.dismiss) private var dismiss
    @State private var lightbox = Lightbox()

    var body: some View {
        NavigationStack {
            FolderView(ws: model, folder: nil)
                .navigationTitle(title)
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) {
                        Menu {
                            Toggle("Show Hidden Files", isOn: $model.showHidden)
                            Button {
                                Task { await model.loadFiles() }
                            } label: { Label("Refresh", systemImage: "arrow.clockwise") }
                        } label: { Image(systemName: "ellipsis.circle") }
                    }
                    ToolbarItem(placement: .topBarTrailing) {
                        Button("Done") { dismiss() }.fontWeight(.semibold)
                    }
                }
                .navigationDestination(for: WorkspaceRoute.self) { route in
                    switch route {
                    case .folder(let p): FolderView(ws: model, folder: p)
                    case .file(let p), .changes(let p): FilePreviewView(ws: model, path: p)
                    }
                }
        }
        .tint(Theme.accent)
        .environment(lightbox)
        .fullScreenCover(item: $lightbox.item) { item in
            ImageLightboxView(item: item, dismiss: { lightbox.item = nil })
                .presentationBackground(.clear)
        }
        .presentationDragIndicator(.visible)
        .task { await model.loadFiles() }
    }
}
