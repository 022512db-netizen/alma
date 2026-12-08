#if DEBUG
import Foundation

/// Lead links for the mockups (docs/lead.md), answered by the herdr
/// surface's backend and, on the chats surface, by `FakeLeadBackend`.
///
/// ALMA_DEV_LEAD=1: every chat leads five threads (one archived, one
/// waiting on the person). =child: every chat is led, and was handed off
/// from and to another one (the banners). =both: both.
/// ALMA_DEV_LEAD_SHEET=lead|handoff opens that sheet; ALMA_DEV_LEAD_NEW=1
/// opens a new lead on the chats surface.
enum DevLeadFixture {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var archived: Set<String> = ["alma:lead-c5"]
    nonisolated(unsafe) private static var goal = "Ship 0.4.1200: the iOS archive green on CI, the ledger tests in Go, release notes drafted."
    nonisolated(unsafe) private static var active = true
    nonisolated(unsafe) private static var revision = 1

    static var mode: String { ProcessInfo.processInfo.environment["ALMA_DEV_LEAD"] ?? "" }
    static var enabled: Bool { !mode.isEmpty }
    static var autoOpen: String { ProcessInfo.processInfo.environment["ALMA_DEV_LEAD_SHEET"] ?? "" }
    /// ALMA_DEV_LEAD_SWITCH=1: a herdr chat switches Lead mode on once
    /// shown, as its menu would (without ALMA_DEV_LEAD the routes 404, as an
    /// Alma from before Lead answers).
    static var switchesOn: Bool { ProcessInfo.processInfo.environment["ALMA_DEV_LEAD_SWITCH"] == "1" }
    static var opensNewLead: Bool { ProcessInfo.processInfo.environment["ALMA_DEV_LEAD_NEW"] == "1" }

    /// A computer of the user's that isn't paired with this phone.
    static let studio: JSONValue = ["id": "a1b2c3d4e5f60718", "label": "Studio"]

    static func handle(_ method: String, _ path: String, body: Data?) -> (status: Int, json: JSONValue) {
        let input = body.flatMap { JSONValue.parse($0) }
        let route = String(path.split(separator: "?").first ?? "")
        let query = URLComponents(string: path)?.queryItems ?? []
        func q(_ k: String) -> String? { query.first { $0.name == k }?.value }
        return lock.withLock {
            switch (method, route) {
            case ("GET", "/api/lead/links"):
                let ref = q("ref") ?? ""
                let etag = "\(revision)|\(ref)"
                if q("etag") == etag { return (200, ["unchanged": true]) }
                return (200, links(ref: ref, etag: etag))
            case ("POST", "/api/lead/archive"):
                let child = input?["child"]?.string ?? ""
                if input?["archived"]?.bool ?? true { archived.insert(child) } else { archived.remove(child) }
                revision += 1
                let c = children().first { $0["ref"]?.string == child } ?? .null
                return (200, c)
            case ("POST", "/api/lead/goal"):
                goal = input?["goal"]?.string ?? goal
                revision += 1
                return (200, info(ref: input?["ref"]?.string ?? ""))
            case ("POST", "/api/lead/start"), ("POST", "/api/lead/stop"):
                active = route.hasSuffix("start")
                revision += 1
                return (200, info(ref: input?["ref"]?.string ?? ""))
            case ("GET", "/api/lead/targets"):
                return (200, [
                    "agents": [["id": "alma", "label": "Alma", "installed": true], ["id": "claude", "label": "Claude Code", "installed": true],
                               ["id": "codex", "label": "Codex", "installed": true], ["id": "pi", "label": "pi", "installed": false],
                               ["id": "agy", "label": "Antigravity", "installed": true]],
                    "computers": [["id": "a1b2c3d4e5f60718", "label": "Studio", "state": "online"],
                                  ["id": "0f1e2d3c4b5a6978", "label": "Old iMac", "state": "offline"]],
                    "cwd": "/Users/me/alma", "projectId": .null, "defaultAgent": "claude",
                ])
            case ("POST", "/api/lead/handoff"):
                let agent = input?["to"]?["agent"]?.string ?? "alma"
                let target: JSONValue = agent == "alma"
                    ? ["ref": "alma:c2", "agent": "alma", "kind": "alma", "computer": .null, "title": "Handed off", "at": now(0), "open": ["threadId": "c2"]]
                    : ["ref": "herdr:p3", "agent": .string(agent), "kind": "herdr", "computer": .null, "title": "Handed off", "at": now(0), "open": ["pane": "p3"]]
                return (200, ["target": target, "child": .null])
            default:
                return (404, ["error": "Not found"])
            }
        }
    }

    private static func now(_ ago: TimeInterval) -> JSONValue { .number((Date.now.timeIntervalSince1970 - ago) * 1000) }

    private static func info(ref: String) -> JSONValue {
        ["ref": .string(ref), "title": "Ship 0.4.1200", "goal": .string(goal), "active": .bool(active), "createdAt": now(3600), "open": .object([:])]
    }

    private static func children() -> [JSONValue] {
        func child(_ n: Int, _ ref: String, _ agent: String, _ title: String, _ state: String, _ ago: TimeInterval,
                   computer: JSONValue = .null, reply: String?, open: JSONValue) -> JSONValue {
            ["ref": .string(ref), "n": .number(Double(n)), "agent": .string(agent), "kind": agent == "alma" ? "alma" : "herdr",
             "computer": computer, "title": .string(title), "origin": "spawn", "state": .string(state),
             "lastReply": reply.map(JSONValue.string) ?? .null, "updatedAt": now(ago), "archived": .bool(archived.contains(ref)), "open": open]
        }
        return [
            child(1, "herdr:p1", "claude", "Fix the iOS archive on CI", "needs_you", 120,
                  reply: "The archive step needs the App Store Connect key. Use the one in 1Password, or make a new one for CI?", open: ["pane": "p1"]),
            child(2, "herdr:a1b2c3d4e5f60718/p5", "codex", "Port the ledger tests to Go", "working", 40, computer: studio,
                  reply: "31 of 42 ledger tests pass in Go. The tombstone cases are next.", open: ["pane": "p5", "computer": studio]),
            child(3, "alma:c3", "alma", "Draft the release notes", "done", 900,
                  reply: "Drafted the notes for 0.4.1200: Lead, the herdr attention sort, and eleven fixes. They are in RELEASE.md.", open: ["threadId": "c3"]),
            child(4, "herdr:p4", "pi", "Profile the cold start", "starting", 8, reply: nil, open: ["pane": "p4"]),
            child(5, "alma:lead-c5", "alma", "Try the old relay route", "stopped", 7200,
                  reply: "The old route drops the socket after 60 s; not worth keeping.", open: ["threadId": "c5"]),
        ]
    }

    private static func links(ref: String, etag: String) -> JSONValue {
        // empty: Lead mode on, no thread started yet.
        let leads = mode == "1" || mode == "both" || mode == "empty"
        let led = mode == "child" || mode == "both"
        var o: [String: JSONValue] = ["etag": .string(etag), "ref": .string(ref), "lead": .null, "children": [],
                                      "ledBy": .null, "handoffFrom": .null, "handoffTo": []]
        if leads {
            o["lead"] = info(ref: ref)
            o["children"] = mode == "empty" ? [] : .array(children())
        }
        if led {
            o["ledBy"] = ["ref": "alma:c1", "title": "Ship 0.4.1200", "goal": .string(goal), "active": true, "createdAt": now(3600), "open": ["threadId": "c1"]]
            o["handoffFrom"] = ["ref": "herdr:p6", "agent": "claude", "kind": "herdr", "computer": .null, "title": "Draft notes for 0.4.670",
                                "at": now(5400), "open": ["pane": "p6"]]
            o["handoffTo"] = [["ref": "herdr:a1b2c3d4e5f60718/p2", "agent": "codex", "kind": "herdr", "computer": studio,
                               "title": "Pick the rollout region", "at": now(600), "open": ["pane": "p2", "computer": studio]]]
        }
        return .object(o)
    }
}

/// The chats surface's server, for its lead and legion endpoints only.
final class FakeLeadBackend: Backend, @unchecked Sendable {
    var displayName: String { "Mac mini" }
    var isEncrypted: Bool { true }

    func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
        try await Task.sleep(for: .milliseconds(120))
        // New lead: the chat's row, then the lead's start.
        if method == "POST", path == "/api/threads" {
            let now = JSONValue.string(ISO8601DateFormatter().string(from: Date()))
            let row: JSONValue = ["id": "lead-new", "title": "New chat", "createdAt": now, "updatedAt": now]
            return HTTPResponse(status: 200, headers: ["content-type": "application/json"], body: row.encoded())
        }
        if path.hasPrefix("/api/legion/") {
            let (status, json) = DevLegionFixture.handle(method, path, body: body)
            return HTTPResponse(status: status, headers: ["content-type": "application/json"], body: json.encoded())
        }
        guard path.hasPrefix("/api/lead/"), DevLeadFixture.enabled else {
            return HTTPResponse(status: 404, headers: [:], body: JSONValue.object(["error": "Not found"]).encoded())
        }
        let (status, json) = DevLeadFixture.handle(method, path, body: body)
        return HTTPResponse(status: status, headers: ["content-type": "application/json"], body: json.encoded())
    }

    func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
        throw URLError(.unsupportedURL)
    }

    func socket(path: String) async throws -> any BackendSocket { throw URLError(.unsupportedURL) }

    func shutdown() async {}
}
#endif
