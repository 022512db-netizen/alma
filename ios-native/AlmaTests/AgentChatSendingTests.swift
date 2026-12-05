import XCTest
@testable import Alma

/// A new chat's first message, sent from the phone just before its link
/// dropped: the bubble went after 20s while the chat had not read the
/// transcript yet, and the chat said "No conversation yet" under a working
/// agent — the message looked lost.
@MainActor
final class AgentChatSendingTests: XCTestCase {
    /// A Mac whose pane has no transcript (`code`) until `written` is set,
    /// then one holding the sent message; or no answer at all while `down`.
    private final class NewChatBackend: Backend, @unchecked Sendable {
        var code: String
        var written: String?
        var down = false
        init(code: String) { self.code = code }

        var displayName: String { "new chat" }
        var isEncrypted: Bool { true }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            if down { throw RelayError.notConnected }
            if path.hasPrefix("/api/herdr/chat/turns") {
                return HTTPResponse(status: 200, headers: [:], body: JSONValue.object(["turns": .array([])]).encoded())
            }
            guard let written else {
                return HTTPResponse(status: 200, headers: [:], body: JSONValue.object(["error": .object(["code": .string(code)])]).encoded())
            }
            let item: JSONValue = .object(["id": .string("u1"), "kind": .string("user"), "text": .string(written)])
            let json: JSONValue = .object([
                "session_id": .string("s1"),
                "page": .object(["items": .array([item]), "start": .number(0), "end": .number(100)]),
            ])
            return HTTPResponse(status: 200, headers: [:], body: json.encoded())
        }
        func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
            throw RelayError.notConnected
        }
        func socket(path: String) async throws -> any BackendSocket { throw RelayError.notConnected }
        func shutdown() async {}
    }

    private var runs: [Task<Void, Never>] = []
    private var hold = AgentChatModel.sentHold
    override func setUp() async throws {
        hold = AgentChatModel.sentHold
        AgentChatModel.sentHold = .milliseconds(100)
    }
    override func tearDown() async throws {
        runs.forEach { $0.cancel() }
        runs = []
        AgentChatModel.sentHold = hold
    }

    private func wait(_ timeout: TimeInterval = 5, until done: () -> Bool) async {
        let limit = Date().addingTimeInterval(timeout)
        while !done(), Date() < limit { try? await Task.sleep(for: .milliseconds(20)) }
    }

    func testTheFirstMessageStaysUntilTheTranscriptHasIt() async {
        let backend = NewChatBackend(code: "transcript_not_found")
        let model = AgentChatModel(paneID: "p1")
        runs.append(Task { await model.run(backend) })
        await wait { model.phase == .unavailable("transcript_not_found") }
        let id = model.send("hello")
        backend.down = true
        model.sent(id)
        try? await Task.sleep(for: .milliseconds(600))
        XCTAssertEqual(model.sending.map(\.id), [id], "the link is down and the chat has no transcript yet: the message stays")
        backend.down = false
        try? await Task.sleep(for: .milliseconds(400))
        XCTAssertEqual(model.sending.map(\.id), [id], "the agent hasn't written its session yet: still there")
        backend.written = "hello"
        model.nudge()
        await wait { model.phase == .ready }
        XCTAssertEqual(model.items.map(\.id), ["u1"])
        XCTAssertTrue(model.sending.isEmpty, "the transcript's own message takes its place")
    }

    func testALinkDropIsAskedAgainSoon() async {
        let backend = NewChatBackend(code: "transcript_not_found")
        let model = AgentChatModel(paneID: "p1")
        runs.append(Task { await model.run(backend) })
        await wait { model.phase == .unavailable("transcript_not_found") }
        // The phone loses its link, and the ask the agent's turn set off fails.
        backend.down = true
        model.nudge()
        try? await Task.sleep(for: .milliseconds(1_200))
        backend.down = false
        backend.written = "hello"
        // No nudge comes now: waiting 15s for one left the chat empty.
        await wait(4) { model.phase == .ready }
        XCTAssertEqual(model.phase, .ready)
    }

    func testAPaneThatNeverHasATranscriptLetsTheMessageGo() async {
        let backend = NewChatBackend(code: "unsupported_agent")
        let model = AgentChatModel(paneID: "p1")
        runs.append(Task { await model.run(backend) })
        await wait { model.phase == .unavailable("unsupported_agent") }
        let id = model.send("hello")
        model.sent(id)
        await wait { model.sending.isEmpty }
        XCTAssertTrue(model.sending.isEmpty)
    }
}
