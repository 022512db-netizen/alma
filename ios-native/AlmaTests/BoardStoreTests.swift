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
        /// Each call's JSON body, by "METHOD path" (the last one sent).
        private(set) var bodies: [String: JSONValue] = [:]
        var displayName: String { "test" }
        var isEncrypted: Bool { false }
        func request(_ method: String, _ path: String, headers: [String: String], body: Data?) async throws -> HTTPResponse {
            calls.append("\(method) \(path)")
            if let body, let j = JSONValue.parse(body) { bodies["\(method) \(path)"] = j }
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

    /// A board kept in its project names the folder; one from an older
    /// Mac, or kept in Alma's own file, has none.
    func testBoardProjectDirDecode() throws {
        guard case .object(var b) = Self.board else { return XCTFail() }
        XCTAssertNil(Board(.object(b))?.projectDir)
        b["projectDir"] = ""
        XCTAssertNil(Board(.object(b))?.projectDir)
        b["projectDir"] = "/Users/me/alma"
        XCTAssertEqual(try XCTUnwrap(Board(.object(b))).projectDir, "/Users/me/alma")
    }

    /// A card's files decode with their kind and size; a Mac whose Alma
    /// predates them sends none, which is an empty list.
    func testAttachmentsDecode() throws {
        guard case .object(var c) = Self.card("c", "todo") else { return XCTFail() }
        XCTAssertEqual(BoardCard(.object(c))?.attachments, [])
        c["attachments"] = [
            ["id": "a_1", "name": "shot.png", "path": "/u/boards/b1/attachments/c/shot.png", "kind": "image", "bytes": 1_234_567, "mime": "image/png", "addedAt": "2026-11-29T09:00:00.000Z"],
            ["id": "a_2", "name": "spec.pdf", "path": "/u/boards/b1/attachments/c/spec.pdf", "kind": "file", "bytes": 2048, "addedAt": "2026-11-29T09:01:00.000Z"],
            ["name": "no id"],
        ]
        let card = try XCTUnwrap(BoardCard(.object(c)))
        XCTAssertEqual(card.attachments.map(\.id), ["a_1", "a_2"])
        let shot = card.attachments[0], spec = card.attachments[1]
        XCTAssertTrue(shot.isImage)
        XCTAssertEqual(shot.name, "shot.png")
        XCTAssertEqual(shot.path, "/u/boards/b1/attachments/c/shot.png")
        XCTAssertEqual(shot.bytes, 1_234_567)
        XCTAssertEqual(shot.mime, "image/png")
        XCTAssertFalse(spec.isImage)
        XCTAssertNil(spec.mime)
        XCTAssertEqual(spec.size, ByteCountFormatter.string(fromByteCount: 2048, countStyle: .file))
        XCTAssertEqual(BoardAPI.attachmentPath(card: "c_1", "a_1", thumb: 512), "/api/boards/cards/c_1/attachments/a_1?thumb=512")
        XCTAssertEqual(BoardAPI.attachmentPath(card: "c_1", "a_1"), "/api/boards/cards/c_1/attachments/a_1")
    }

    /// What Alma adds under a card's task splits off at the marker, and a
    /// message without it stays whole.
    func testBoardContextSplit() {
        let task = "Fix the archive.\n\n---\nA rule the person typed stays."
        let context = " Added by Alma; the task is everything above the line.\nYou are the chat of card c4 \"Fix\" on the board \"Alma\" (b1), in the column In progress (doing)."
        let split = BoardContext.split(task + "\n\n---\n[Board context]" + context)
        XCTAssertEqual(split.text, task)
        XCTAssertEqual(split.context, context.trimmingCharacters(in: .whitespaces))
        XCTAssertTrue(split.context?.contains("(b1)") == true)
        // A follow-up from `alma board send`: the note, then one line.
        let send = BoardContext.split("Also run the UI tests.\n\n---\n[Board context] Card c4 \"Fix\" is back In progress.")
        XCTAssertEqual(send.text, "Also run the UI tests.")
        XCTAssertEqual(send.context, "Card c4 \"Fix\" is back In progress.")
        // No marker, or the words without its blank line and rule: untouched.
        for plain in ["Just a message", "Talk about [Board context] here", "a\n---\n[Board context] b", ""] {
            XCTAssertEqual(BoardContext.split(plain).text, plain)
            XCTAssertNil(BoardContext.split(plain).context)
        }
    }

    func testByPane() async throws {
        let mac = Scripted()
        mac.routes["GET /api/boards/by-pane/p1"] = (200, ["card": Self.card("c1", "doing", status: "working"), "board": Self.board])
        mac.routes["GET /api/boards/by-pane/p9"] = (200, ["card": .null, "board": .null])
        let api = AlmaAPI(backend: mac)
        let store = BoardStore()
        await store.lookUp(pane: "p1", api: api)
        XCTAssertEqual(store.panes["p1"]?.board.name, "Alma")
        XCTAssertEqual(store.panes["p1"]?.card.column, .doing)
        await store.lookUp(pane: "p9", api: api)
        XCTAssertNil(store.panes["p9"])
        // An older Mac has no lookup (404): no board, no error.
        let old = try await BoardAPI(backend: Scripted()).byPane("p1")
        XCTAssertNil(old)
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

    // MARK: Board issue sync (X: @JonahFu)

    private static let remote: JSONValue = ["provider": "github", "host": "github.com", "repo": "me/app"]

    /// A board with a repo has `issueRemote`; one that syncs has `issues`
    /// (close on unless false) and, while the CLI fails, `issuesError`. An
    /// older Mac sends none of them.
    func testIssueFieldsDecode() throws {
        guard case .object(var b) = Self.board else { return XCTFail() }
        let old = try XCTUnwrap(Board(.object(b)))
        XCTAssertNil(old.issues)
        XCTAssertNil(old.issueRemote)
        XCTAssertNil(old.issuesError)

        b["issueRemote"] = Self.remote
        b["issues"] = ["provider": "gitea", "host": "git.example.com", "repo": "me/app", "label": "alma", "close": false, "skip": [3, 7]]
        b["issuesError"] = "`gh` is not logged in to github.com: run `gh auth login --hostname github.com`"
        let board = try XCTUnwrap(Board(.object(b)))
        XCTAssertEqual(board.issueRemote?.repo, "me/app")
        XCTAssertEqual(board.issueRemote?.provider, "github")
        XCTAssertEqual(board.issues?.remote.provider, "gitea")
        XCTAssertEqual(board.issues?.remote.host, "git.example.com")
        XCTAssertEqual(board.issues?.label, "alma")
        XCTAssertEqual(board.issues?.close, false)
        XCTAssertEqual(board.issues?.skip, [3, 7])
        XCTAssertTrue(board.issuesError?.hasPrefix("`gh` is not logged in") == true)

        // close absent = on; a label of "" = every issue; no repo = no sync.
        b["issues"] = ["provider": "github", "host": "github.com", "repo": "me/app", "label": ""]
        b["issuesError"] = .null
        let plain = try XCTUnwrap(Board(.object(b)))
        XCTAssertEqual(plain.issues?.close, true)
        XCTAssertNil(plain.issues?.label)
        XCTAssertNil(plain.issuesError)
        b["issues"] = ["provider": "github"]
        b["issueRemote"] = "nonsense"
        let broken = try XCTUnwrap(Board(.object(b)))
        XCTAssertNil(broken.issues)
        XCTAssertNil(broken.issueRemote)

        guard case .object(var c) = Self.card("c", "todo") else { return XCTFail() }
        XCTAssertNil(BoardCard(.object(c))?.issue)
        c["issue"] = ["provider": "github", "host": "github.com", "repo": "me/app", "number": 123, "url": "https://github.com/me/app/issues/123", "sig": "abc", "closed": true]
        let issue = try XCTUnwrap(BoardCard(.object(c))?.issue)
        XCTAssertEqual(issue.number, 123)
        XCTAssertEqual(issue.tag, "#123")
        XCTAssertEqual(issue.url?.absoluteString, "https://github.com/me/app/issues/123")
        XCTAssertEqual(issue.sig, "abc")
        XCTAssertTrue(issue.closed)
        c["issue"] = ["provider": "github", "host": "github.com", "repo": "me/app", "number": 5, "url": "https://github.com/me/app/issues/5", "sig": "x"]
        XCTAssertEqual(BoardCard(.object(c))?.issue?.closed, false)
        // No number: not an issue.
        c["issue"] = ["provider": "github", "repo": "me/app"]
        XCTAssertNil(BoardCard(.object(c))?.issue)
    }

    /// What the settings send as `issues`: true to turn it on, false to turn
    /// it off, `{label}` / `{close}` for what changed, and nothing when
    /// nothing did.
    func testIssuePatchBodies() throws {
        typealias S = BoardIssueSync
        // Off, staying off.
        XCTAssertNil(S.patch(was: nil, on: false, label: "", close: true))
        // On with the defaults; on with a label and closing off.
        XCTAssertEqual(S.patch(was: nil, on: true, label: "", close: true), .bool(true))
        XCTAssertEqual(S.patch(was: nil, on: true, label: " alma ", close: false), ["label": "alma", "close": false])

        let on = try XCTUnwrap(S(["provider": "github", "host": "github.com", "repo": "me/app", "label": "alma"]))
        XCTAssertNil(S.patch(was: on, on: true, label: "alma", close: true))
        XCTAssertEqual(S.patch(was: on, on: false, label: "alma", close: true), .bool(false))
        XCTAssertEqual(S.patch(was: on, on: true, label: "bug", close: true), ["label": "bug"])
        XCTAssertEqual(S.patch(was: on, on: true, label: "", close: true), ["label": ""])
        XCTAssertEqual(S.patch(was: on, on: true, label: "alma", close: false), ["close": false])
    }

    /// The settings' PATCH reaches the Mac as is, and the board it answers
    /// is the one shown.
    func testUpdateBoardSendsIssues() async throws {
        let mac = Scripted()
        guard case .object(var b) = Self.board else { return XCTFail() }
        b["issueRemote"] = Self.remote
        mac.routes["GET /api/boards"] = (200, ["boards": [.object(b)]])
        mac.routes["GET /api/boards/b1"] = (200, ["board": .object(b), "cards": []])
        var synced = b
        synced["issues"] = ["provider": "github", "host": "github.com", "repo": "me/app", "label": "alma"]
        mac.routes["PATCH /api/boards/b1"] = (200, ["board": .object(synced)])
        let store = BoardStore()
        let api = AlmaAPI(backend: mac)
        await store.refreshList(api: api)
        await store.open("b1", api: api)
        try await store.updateBoard("b1", ["issues": ["label": "alma"]], api: api)
        XCTAssertEqual(mac.bodies["PATCH /api/boards/b1"], ["issues": ["label": "alma"]])
        XCTAssertEqual(store.board?.issues?.label, "alma")
        XCTAssertEqual(store.boards.first?.issues?.label, "alma")

        // No remote: the Mac's message is the error.
        mac.routes["PATCH /api/boards/b1"] = (400, ["error": ["code": "no_remote", "message": "the board's folder has no GitHub or Gitea remote"]])
        do {
            try await store.updateBoard("b1", ["issues": true], api: api)
            XCTFail("no error")
        } catch let e as BoardError {
            XCTAssertEqual(e.code, "no_remote")
            XCTAssertEqual(e.localizedDescription, "the board's folder has no GitHub or Gitea remote")
        }
    }

    /// A refresh syncs a board that syncs issues, and only such a board;
    /// its error comes back on the board.
    func testRefreshSyncsIssues() async throws {
        let mac = Scripted()
        guard case .object(var b) = Self.board else { return XCTFail() }
        b["issueRemote"] = Self.remote
        mac.routes["GET /api/boards"] = (200, ["boards": [.object(b)]])
        mac.routes["GET /api/boards/b1"] = (200, ["board": .object(b), "cards": []])
        let store = BoardStore()
        let api = AlmaAPI(backend: mac)
        await store.refreshList(api: api)
        await store.open("b1", api: api)
        await store.syncIssues("b1", api: api)
        XCTAssertFalse(mac.calls.contains("POST /api/boards/b1/issues/sync"), "a board that doesn't sync issues isn't synced")

        b["issues"] = ["provider": "github", "host": "github.com", "repo": "me/app"]
        mac.routes["GET /api/boards"] = (200, ["boards": [.object(b)]])
        var failed = b
        failed["issuesError"] = "GitHub CLI `gh` is not installed: get it from https://cli.github.com, then run `gh auth login`"
        mac.routes["POST /api/boards/b1/issues/sync"] = (200, ["board": .object(failed)])
        await store.refreshList(api: api)
        await store.syncIssues("b1", api: api)
        XCTAssertTrue(mac.calls.contains("POST /api/boards/b1/issues/sync"))
        XCTAssertEqual(store.board?.issuesError, failed["issuesError"]?.string)
        XCTAssertNotNil(store.boards.first?.issuesError)

        // A Mac that refuses (an older one, a sync just turned off): nothing changes.
        mac.routes["POST /api/boards/b1/issues/sync"] = nil
        await store.syncIssues("b1", api: api)
        XCTAssertNotNil(store.board?.issuesError)
    }

    /// Create Issue: the card comes back with its `#123`, or the CLI's
    /// message is the error.
    func testCreateIssue() async throws {
        let mac = Scripted()
        guard case .object(var b) = Self.board else { return XCTFail() }
        b["issueRemote"] = Self.remote
        mac.routes["GET /api/boards"] = (200, ["boards": [.object(b)]])
        mac.routes["GET /api/boards/b1"] = (200, ["board": .object(b), "cards": [Self.card("c1", "todo"), Self.card("c2", "todo")]])
        guard case .object(var c) = Self.card("c1", "todo") else { return XCTFail() }
        c["issue"] = ["provider": "github", "host": "github.com", "repo": "me/app", "number": 42, "url": "https://github.com/me/app/issues/42", "sig": "s"]
        mac.routes["POST /api/boards/cards/c1/issue"] = (200, ["card": .object(c)])
        mac.routes["POST /api/boards/cards/c2/issue"] = (400, ["error": ["code": "issue_failed", "message": "`gh` is not logged in to github.com: run `gh auth login --hostname github.com`"]])
        let store = BoardStore()
        let api = AlmaAPI(backend: mac)
        await store.refreshList(api: api)
        await store.open("b1", api: api)
        try await store.createIssue("c1", api: api)
        XCTAssertEqual(store.card("c1")?.issue?.tag, "#42")
        XCTAssertEqual(store.cards(in: .todo).map(\.id), ["c1", "c2"])
        do {
            try await store.createIssue("c2", api: api)
            XCTFail("no error")
        } catch {
            XCTAssertEqual(error.localizedDescription, "`gh` is not logged in to github.com: run `gh auth login --hostname github.com`")
        }
        XCTAssertNil(store.card("c2")?.issue)
    }
}
