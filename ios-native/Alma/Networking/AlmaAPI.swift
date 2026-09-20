// Typed REST surface over a Backend. Read/CRUD only: generation happens on
// the /ws/threads socket (see ThreadSocket).

import Foundation

struct AppSettings: Sendable, Equatable {
    var defaultModel: String?
    var theme: String
    var language: String

    init(_ json: JSONValue?) {
        defaultModel = json?["chat"]?["defaultModel"]?.string
        theme = json?["general"]?["theme"]?.string ?? "system"
        language = json?["general"]?["language"]?.string ?? "en"
    }
}

struct APIError: Error, LocalizedError, Sendable {
    let status: Int
    let message: String
    var errorDescription: String? { message }
}

final class AlmaAPI: Sendable {
    let backend: any Backend

    init(backend: any Backend) { self.backend = backend }

    func check(_ r: HTTPResponse) throws -> HTTPResponse {
        guard r.isOK else {
            let msg = r.json?["error"]?.string ?? "HTTP \(r.status)"
            throw APIError(status: r.status, message: msg)
        }
        return r
    }

    func health() async throws -> Bool {
        let r = try await backend.get("/api/health")
        return r.isOK && r.json?["status"]?.string == "ok"
    }

    func settings() async throws -> AppSettings {
        AppSettings(try check(await backend.get("/api/settings")).json)
    }

    func models() async throws -> [ModelInfo] {
        let r = try check(await backend.get("/api/models"))
        return (r.json?["data"]?.array ?? []).compactMap(ModelInfo.init)
    }

    func threads() async throws -> [ChatThread] {
        let r = try check(await backend.get("/api/threads"))
        return (r.json?.array ?? []).compactMap(ChatThread.init)
    }

    /// Worktrees are included so threads in them can be folded into their
    /// root project (the desktop sidebar does the same).
    func workspaces() async throws -> [Workspace] {
        let r = try check(await backend.get("/api/workspaces?includeWorktrees=true"))
        return (r.json?.array ?? []).compactMap(Workspace.init)
    }

    func thread(_ id: String) async throws -> (ChatThread, [ChatMessage]) {
        let r = try check(await backend.get("/api/threads/\(id)"))
        guard let json = r.json, let t = ChatThread(json) else { throw APIError(status: r.status, message: "Bad thread payload") }
        let messages = (json["messages"]?.array ?? []).compactMap(ChatMessage.init)
        return (t, messages)
    }

    func createThread(title: String, model: String?, workspaceId: String? = nil) async throws -> ChatThread {
        var body: [String: JSONValue] = ["title": .string(title)]
        if let model { body["model"] = .string(model) }
        if let workspaceId { body["workspaceId"] = .string(workspaceId) }
        let r = try check(await backend.post("/api/threads", json: .object(body)))
        guard let t = r.json.flatMap(ChatThread.init) else { throw APIError(status: r.status, message: "Bad thread payload") }
        return t
    }

    func deleteThread(_ id: String) async throws {
        _ = try check(await backend.delete("/api/threads/\(id)"))
    }

    func updateThread(_ id: String, fields: JSONValue) async throws {
        _ = try check(await backend.put("/api/threads/\(id)", json: fields))
    }

    func switchVersion(messageId: String, direction: String) async throws -> [String] {
        let r = try check(await backend.post("/api/messages/\(messageId)/switch-version", json: ["direction": .string(direction)]))
        return r.json?["activePath"]?.array?.compactMap(\.string) ?? []
    }

    /// Fetch bytes for an image URL the server handed us. Host-local gallery
    /// URLs are rewritten onto this backend so they resolve through the tunnel.
    func imageData(url: String) async throws -> Data {
        if url.hasPrefix("data:") {
            guard let comma = url.firstIndex(of: ","),
                  let data = Data(base64Encoded: String(url[url.index(after: comma)...])) else { throw APIError(status: 0, message: "Bad data URL") }
            return data
        }
        let path = Self.localPath(of: url) ?? url
        if path.hasPrefix("/") {
            return try check(await backend.get(path)).body
        }
        guard let u = URL(string: url) else { throw APIError(status: 0, message: "Bad URL") }
        let (data, _) = try await URLSession.shared.data(from: u)
        return data
    }

    /// `http://localhost:23001/api/gallery/cache/x.png` → `/api/gallery/cache/x.png`
    static func localPath(of url: String) -> String? {
        guard let u = URL(string: url), let host = u.host,
              ["localhost", "127.0.0.1", "[::1]", "::1"].contains(host) else { return nil }
        var path = u.path
        if let q = u.query { path += "?\(q)" }
        return path
    }
}
