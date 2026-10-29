// What the Files views browse: a chat's project (WorkspaceModel) or the
// folder an agent works in (AgentFilesModel). Paths are relative to its root.

import Foundation

@MainActor
protocol FileSource: AnyObject {
    /// Nothing to browse at all, e.g. a chat outside any project.
    var hasNoFolder: Bool { get }
    var filesLoaded: Bool { get }
    var filesError: String? { get }
    func children(of path: String?) -> [FileNode]
    func loadFiles() async
    func fileContent(_ path: String) async throws -> FileContent
    func fileBytes(_ path: String) async throws -> Data
    /// Bumped when the file changes on the Mac, so an open preview reloads.
    func version(of path: String) -> Int?
}
