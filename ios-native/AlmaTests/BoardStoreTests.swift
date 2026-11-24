import XCTest
@testable import Alma

/// Boards (docs/board.md): what a card shows of its chat, an older Mac
/// read as "no boards", and a move shown at once and taken back when the
/// Mac refuses it.
@MainActor
final class BoardStoreTests: XCTestCase {
    /// Answers each path from `routes`; anything else is an old Mac's 404.
    private final class Scripted: Backend, @unchecked Sendable {
        var routes: [String: (Int, JSONValue)] = [:]
        private(set) var calls: [String] = []
        var displayName: String { "test" }
        var isEncrypted: Bool { false }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            calls.append("\(method) \(path)")
            guard let route = routes["\(method) \(path)"] else {
                return HTTPResponse(status: 404, headers: [:], body: Data("Cannot \(method) \(path)".utf8))
            }
            return HTTPResponse(status: route.0, headers: ["content-type": "application/json"], body: route.1.encoded())
        }
        func stream(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> (RelayResponseHead, AsyncThrowingStream<Data, Error>) {
            throw URLError(.unsupportedURL)
        }
        func socket(path: String) async throws -> any BackendSocket { throw URLError(.unsupportedURL) }
        func shutdown() async {}
    }

    private static func card(_ id: String, _ column: String, status: String? = nil, needsYou: Bool = false) -> JSONValue {
        var c: [String: JSONValue] = ["id": .string(id), "boardId": "b1", "title": .string(id), "body": "", "column": .string(column), "needsYou": .bool(needsYou)]
        if let status { c["chat"] = ["paneId": "p1", "workspaceId": "w1", "workspace": "alma", "agent": "claude", "status": .string(status)] }
        return .object(c)
    }

    private static let board: JSONValue = ["id": "b1", "name": "Alma", "parallel": 0, "follow": false,
                                           "counts": ["todo": 2, "doing": 0, "review": 0, "done": 0, "needsYou": 0]]

    func testChatState() {
        func state(_ status: String?, needsYou: Bool = false) -> BoardChatState? {
            BoardCard(Self.card("c", "doing", status: status, needsYou: needsYou))?.chatState
        }
        XCTAssertEqual(state(nil), BoardChatState.none)
        XCTAssertEqual(state("working"), .working)
        XCTAssertEqual(state("blocked"), .waiting)
        XCTAssertEqual(state("working", needsYou: true), .waiting)
        XCTAssertEqual(state("done"), .stopped)
        XCTAssertEqual(state("idle"), .stopped)
        XCTAssertEqual(state("gone"), .closed)
    }

    func testOldMacHasNoBoards() async {
        let store = BoardStore()
        await store.refreshList(api: AlmaAPI(backend: Scripted()))
        XCTAssertEqual(store.available, false)
    }

    func testListAndOpen() async {
        let mac = Scripted()
        mac.routes["GET /api/boards"] = (200, ["boards": [Self.board]])
        mac.routes["GET /api/boards/b1"] = (200, ["board": Self.board, "cards": [Self.card("c1", "todo"), Self.card("c2", "todo")]])
        let store = BoardStore()
        let api = AlmaAPI(backend: mac)
        await store.refreshList(api: api)
        XCTAssertEqual(store.available, true)
        XCTAssertEqual(store.boards.map(\.name), ["Alma"])
        await store.open("b1", api: api)
        XCTAssertEqual(store.cards(in: .todo).map(\.id), ["c1", "c2"])
    }

    func testMoveIsShownAtOnceAndUndoneOnRefusal() async throws {
        let mac = Scripted()
        mac.routes["GET /api/boards"] = (200, ["boards": [Self.board]])
        mac.routes["GET /api/boards/b1"] = (200, ["board": Self.board, "cards": [Self.card("c1", "todo"), Self.card("c2", "todo")]])
        let store = BoardStore()
        let api = AlmaAPI(backend: mac)
        await store.refreshList(api: api)
        await store.open("b1", api: api)

        // The Mac started it: the card comes back in progress, working.
        mac.routes["PATCH /api/boards/cards/c2"] = (200, ["card": Self.card("c2", "doing", status: "working")])
        let why = try await store.move("c2", to: .doing, api: api)
        XCTAssertNil(why)
        XCTAssertEqual(store.card("c2")?.column, .doing)
        XCTAssertEqual(store.card("c2")?.chatState, .working)

        // It couldn't start: back in To do, and why.
        mac.routes["PATCH /api/boards/cards/c1"] = (200, ["card": Self.card("c1", "todo"), "error": "herdr isn’t running"])
        let refused = try await store.move("c1", to: .doing, api: api)
        XCTAssertEqual(refused, "herdr isn’t running")
        XCTAssertEqual(store.card("c1")?.column, .todo)

        // A failed call: the card goes back where it was.
        mac.routes["PATCH /api/boards/cards/c2"] = (400, ["error": ["code": "bad_request", "message": "column is todo, doing, review or done"]])
        do {
            _ = try await store.move("c2", to: .review, api: api)
            XCTFail("the move didn't fail")
        } catch let e as BoardError {
            XCTAssertEqual(e.code, "bad_request")
            XCTAssertFalse(e.unsupported)
        }
        XCTAssertEqual(store.card("c2")?.column, .doing)
    }

    func testMoveToAPlaceInTheColumn() async throws {
        let mac = Scripted()
        mac.routes["GET /api/boards"] = (200, ["boards": [Self.board]])
        mac.routes["GET /api/boards/b1"] = (200, ["board": Self.board, "cards": [Self.card("c1", "todo"), Self.card("c2", "todo"), Self.card("c3", "review")]])
        mac.routes["PATCH /api/boards/cards/c3"] = (200, ["card": Self.card("c3", "todo")])
        let store = BoardStore()
        let api = AlmaAPI(backend: mac)
        await store.refreshList(api: api)
        await store.open("b1", api: api)
        // The answer is the card alone; where it went is the phone's.
        _ = try await store.move("c3", to: .todo, index: 1, api: api)
        XCTAssertEqual(store.cards(in: .todo).map(\.id), ["c1", "c3", "c2"])
    }
}
