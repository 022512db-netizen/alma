// REST calls behind the workspace panel. Paths are workspace-relative and
// percent-encoded one segment at a time, the way the desktop client does.

import Foundation

extension AlmaAPI {
    static func encodePath(_ relative: String) -> String {
        relative.split(separator: "/", omittingEmptySubsequences: true)
            .map { $0.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed.subtracting(CharacterSet(charactersIn: "/?#%"))) ?? String($0) }
            .joined(separator: "/")
    }

    func workspace(id: String) async throws -> Workspace {
        let r = try check(await backend.get("/api/workspaces/\(id)"))
        guard let w = r.json.flatMap(Workspace.init) else { throw APIError(status: r.status, message: "Bad workspace payload") }
        return w
    }

    func workspaceFiles(id: String, showHidden: Bool) async throws -> [FileNode] {
        let r = try check(await backend.get("/api/workspaces/\(id)/files?showHiddenFiles=\(showHidden)"))
        return FileNode.sorted((r.json?["files"]?.array ?? []).compactMap(FileNode.init))
    }

    func fileContent(workspaceId: String, path: String, maxBytes: Int = 400_000) async throws -> FileContent {
        let r = try check(await backend.get("/api/workspaces/\(workspaceId)/files/\(Self.encodePath(path))?maxBytes=\(maxBytes)"))
        guard let j = r.json else { throw APIError(status: r.status, message: "Bad file payload") }
        return FileContent(j)
    }

    func fileBytes(workspaceId: String, path: String) async throws -> Data {
        try check(await backend.get("/api/workspaces/\(workspaceId)/files-binary/\(Self.encodePath(path))")).body
    }

    func threadFileWrites(threadId: String) async throws -> [FileWrite] {
        let r = try check(await backend.get("/api/threads/\(threadId)/file-writes"))
        return (r.json?["fileWrites"]?.array ?? []).enumerated().compactMap { FileWrite($1, index: $0) }
    }

    func threadDiffStats(threadId: String) async throws -> DiffStats {
        let r = try check(await backend.get("/api/threads/\(threadId)/diff-stats"))
        guard let j = r.json else { throw APIError(status: r.status, message: "Bad stats payload") }
        return DiffStats(j)
    }
}
