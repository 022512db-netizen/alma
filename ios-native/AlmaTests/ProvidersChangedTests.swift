import XCTest
@testable import Alma

/// Discord (Blues): a model's context window set on the computer showed on
/// the phone only after the app was left and opened again.
@MainActor
final class ProvidersChangedTests: XCTestCase {
    func testAnOpenChatsRingAndTheModelListFollow() async throws {
        let app = AppModel()
        let backend = ProvidersBackend()
        app.useBackendForTesting(backend)
        let open = try chat("open", in: app)
        let noRing = try chat("no-ring", in: app)
        open.contextUsage = ContextUsage(percent: 50, totalTokens: 100_000, contextWindow: 200_000)

        app.handleForTesting(.local("providers_changed"))
        for _ in 0..<200 where open.contextUsage?.contextWindow != 1_000_000 || app.models.isEmpty {
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTAssertEqual(open.contextUsage?.contextWindow, 1_000_000)
        XCTAssertEqual(app.models.map(\.name), ["GPT-5.5"])
        XCTAssertNil(noRing.contextUsage)
        XCTAssertEqual(backend.gets.filter { $0.contains("/context-usage") },
                       ["/api/threads/open/context-usage?model=openai%3Agpt%2D5%2E5"],
                       "a chat that shows no ring isn't asked for one")
    }

    private func chat(_ id: String, in app: AppModel) throws -> ThreadModel {
        let m = app.threadModel(for: id)
        let at = "2026-12-25T10:00:00.000Z"
        let thread = try XCTUnwrap(ChatThread(["id": .string(id), "title": "Chat", "model": "openai:gpt-5.5",
                                               "createdAt": .string(at), "updatedAt": .string(at)]))
        let message = try XCTUnwrap(ChatMessage(["id": "m1", "threadId": .string(id), "createdAt": .string(at),
                                                 "message": ["role": "user", "parts": [["type": "text", "text": "hi"]]]]))
        m.devSeed(thread: thread, messages: [message], generating: false)
        return m
    }
}

private final class ProvidersBackend: Backend, @unchecked Sendable {
    private let lock = NSLock()
    private var asked: [String] = []
    var gets: [String] { lock.withLock { asked } }
    var displayName: String { "Test" }
    var isEncrypted: Bool { false }

    func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
        lock.withLock { asked.append(path) }
        let answer = if path == "/api/models" {
            #"{"data":[{"providerId":"openai","providerName":"OpenAI","providerType":"openai","id":"gpt-5.5","name":"GPT-5.5"}]}"#
        } else {
            #"{"usagePercent":10,"totalTokens":100000,"contextWindow":1000000}"#
        }
        return HTTPResponse(status: 200, headers: ["content-type": "application/json"], body: Data(answer.utf8))
    }

    func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
        throw URLError(.timedOut)
    }

    func socket(path: String) async throws -> any BackendSocket { throw URLError(.timedOut) }
    func shutdown() async {}
}
