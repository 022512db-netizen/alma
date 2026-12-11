// Boards (docs/board.md): a kanban of coding tasks whose cards run in herdr
// chats on the Mac. The Mac's Alma starts cards, moves them as their chats
// work and stop, and sets `needsYou`; the phone only shows and edits.

import Foundation

enum BoardColumn: String, CaseIterable, Identifiable, Sendable {
    case todo, doing, review, done

    var id: String { rawValue }

    var title: String {
        switch self {
        case .todo: String(localized: "To do", comment: "Board column: not started")
        case .doing: String(localized: "In progress", comment: "Board column: its chat works or waits on you")
        case .review: String(localized: "Review", comment: "Board column: its chat stopped, the person checks the result")
        case .done: String(localized: "Done", comment: "Board column: accepted")
        }
    }

    var systemImage: String {
        switch self {
        case .todo: "circle"
        case .doing: "circle.dotted.circle"
        case .review: "eye"
        case .done: "checkmark.circle"
        }
    }
}

struct BoardCounts: Hashable, Sendable {
    var todo = 0, doing = 0, review = 0, done = 0, needsYou = 0

    init(_ j: JSONValue?) {
        todo = j?["todo"]?.int ?? 0
        doing = j?["doing"]?.int ?? 0
        review = j?["review"]?.int ?? 0
        done = j?["done"]?.int ?? 0
        needsYou = j?["needsYou"]?.int ?? 0
    }

    subscript(_ c: BoardColumn) -> Int {
        switch c {
        case .todo: todo
        case .doing: doing
        case .review: review
        case .done: done
        }
    }
}

struct Board: Identifiable, Hashable, Sendable {
    var id: String
    var name: String
    /// Where its cards' chats open: a herdr workspace (id, label or
    /// folder) or a folder. Either may be absent.
    var workspace: String?
    var cwd: String?
    /// claude, codex or pi; nil = the user's coding agent setting.
    var agent: String?
    /// How many cards it keeps in progress by itself; 0 = only by hand.
    var parallel: Int
    /// The personal agent follows every chat the board starts.
    var follow: Bool
    /// The project folder whose `.alma/boards.json` keeps the board (shared
    /// through git); nil = kept only in Alma's own boards.json.
    var projectDir: String?
    var counts: BoardCounts

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        name = j["name"]?.string ?? ""
        workspace = j["workspace"]?.string.trimmedNonEmpty
        cwd = j["cwd"]?.string.trimmedNonEmpty
        agent = j["agent"]?.string.trimmedNonEmpty
        parallel = j["parallel"]?.int ?? 0
        follow = j["follow"]?.bool ?? false
        projectDir = j["projectDir"]?.string.trimmedNonEmpty
        counts = BoardCounts(j["counts"])
    }
}

struct BoardChat: Hashable, Sendable {
    var paneId: String
    var workspace: String?
    var agent: String?
    /// herdr's live status of the pane (working, blocked, done, idle,
    /// unknown), or gone once the pane no longer exists.
    var status: String
    /// The pane's current turn title, when known.
    var title: String?

    init?(_ j: JSONValue?) {
        guard let j, let pane = j["paneId"]?.string else { return nil }
        paneId = pane
        workspace = j["workspace"]?.string.trimmedNonEmpty
        agent = j["agent"]?.string.trimmedNonEmpty
        status = j["status"]?.string ?? "unknown"
        title = j["title"]?.string.trimmedNonEmpty
    }
}

/// A file on a card (docs/board.md, Attachments). It lives on the
/// computer the server runs on; the phone only shows it, fetched through
/// the backend: a thumbnail for an image, the file itself to open.
struct BoardAttachment: Identifiable, Hashable, Sendable {
    var id: String
    var name: String
    /// Where it is on the server's computer (what the card's chat opens).
    var path: String
    var isImage: Bool
    var bytes: Int
    var mime: String?

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        name = j["name"]?.string ?? ""
        path = j["path"]?.string ?? ""
        isImage = j["kind"]?.string == "image"
        bytes = j["bytes"]?.int ?? 0
        mime = j["mime"]?.string.trimmedNonEmpty
    }

    /// "1.2 MB".
    var size: String { ByteCountFormatter.string(fromByteCount: Int64(bytes), countStyle: .file) }
}

struct BoardCard: Identifiable, Hashable, Sendable {
    var id: String
    var boardId: String
    var title: String
    var body: String
    var column: BoardColumn
    var order: Int
    var workspace: String?
    var cwd: String?
    var agent: String?
    var chat: BoardChat?
    var needsYou: Bool
    var lastReply: String?
    var error: String?
    /// Oldest first; empty from a Mac whose Alma predates them.
    var attachments: [BoardAttachment]

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        self.id = id
        boardId = j["boardId"]?.string ?? ""
        title = j["title"]?.string ?? ""
        body = j["body"]?.string ?? ""
        column = j["column"]?.string.flatMap(BoardColumn.init(rawValue:)) ?? .todo
        order = j["order"]?.int ?? 0
        workspace = j["workspace"]?.string.trimmedNonEmpty
        cwd = j["cwd"]?.string.trimmedNonEmpty
        agent = j["agent"]?.string.trimmedNonEmpty
        chat = BoardChat(j["chat"])
        needsYou = j["needsYou"]?.bool ?? false
        lastReply = j["lastReply"]?.string.trimmedNonEmpty
        error = j["error"]?.string.trimmedNonEmpty
        attachments = (j["attachments"]?.array ?? []).compactMap(BoardAttachment.init)
    }

    /// What its chat is doing, as the card shows it.
    var chatState: BoardChatState {
        guard let chat else { return .none }
        if chat.status == "gone" { return .closed }
        if needsYou || chat.status == "blocked" { return .waiting }
        switch chat.status {
        case "working": return .working
        case "done", "idle": return .stopped
        default: return .none
        }
    }
}

enum BoardChatState: Sendable {
    case none, working, waiting, stopped, closed

    var label: String? {
        switch self {
        case .none: nil
        case .working: String(localized: "Working")
        case .waiting: String(localized: "Waits on you", comment: "A board card's chat waits on a prompt")
        case .stopped: String(localized: "Stopped")
        case .closed: String(localized: "Chat closed", comment: "A board card's herdr chat no longer exists")
        }
    }
}

extension Optional where Wrapped == String {
    /// Nil for nil and for "" (the Mac sends null, a form sends "").
    var trimmedNonEmpty: String? {
        guard let s = self?.trimmingCharacters(in: .whitespacesAndNewlines), !s.isEmpty else { return nil }
        return s
    }
}

/// What the Mac's Alma adds under a card's task when it starts the card's
/// chat or sends it more work: which board and column the chat is on, the
/// cards beside it and the `alma board` commands. The agent reads it; the
/// person sees their own words, the rest folded under the bubble.
enum BoardContext {
    static let marker = "\n\n---\n[Board context]"

    /// The text before the marker, and what follows it (nil when there's none).
    static func split(_ text: String) -> (text: String, context: String?) {
        guard let r = text.range(of: marker) else { return (text, nil) }
        let context = text[r.upperBound...].trimmingCharacters(in: .whitespacesAndNewlines)
        return (String(text[..<r.lowerBound]), context.isEmpty ? nil : context)
    }
}

/// A chat started from a card: the card and its board.
struct PaneBoard: Hashable, Sendable {
    let card: BoardCard
    let board: Board
}

/// The Mac's answer when a board call fails: `{ error: { code, message } }`.
struct BoardError: Error, LocalizedError, Sendable {
    let status: Int
    let code: String?
    let message: String
    var errorDescription: String? { message }

    /// A Mac on an older Alma has no boards at all.
    var unsupported: Bool { status == 404 && code == nil }
}

/// The REST calls of docs/board.md.
struct BoardAPI: Sendable {
    let backend: any Backend

    private func call(_ method: String, _ path: String, _ body: JSONValue? = nil) async throws -> JSONValue {
        let r = try await backend.request(method, path, headers: body == nil ? [:] : ["content-type": "application/json"], body: body?.encoded())
        let json = r.json
        guard r.isOK else {
            let err = json?["error"]
            let message = err?["message"]?.string ?? err?.string ?? "HTTP \(r.status)"
            throw BoardError(status: r.status, code: err?["code"]?.string, message: message)
        }
        return json ?? .object([:])
    }

    private static func id(_ s: String) -> String { s.addingPercentEncoding(withAllowedCharacters: .urlPathAllowed.subtracting(CharacterSet(charactersIn: "/"))) ?? s }

    func boards() async throws -> [Board] {
        let j = try await call("GET", "/api/boards")
        guard let list = j["boards"]?.array else { throw BoardError(status: 404, code: nil, message: "no boards") }
        return list.compactMap(Board.init)
    }

    func board(_ id: String) async throws -> (Board, [BoardCard]) {
        let j = try await call("GET", "/api/boards/\(Self.id(id))")
        guard let board = j["board"].flatMap(Board.init) else { throw BoardError(status: 404, code: "not_found", message: String(localized: "This board is gone.")) }
        return (board, (j["cards"]?.array ?? []).compactMap(BoardCard.init))
    }

    func createBoard(_ fields: JSONValue) async throws -> Board {
        let j = try await call("POST", "/api/boards", fields)
        guard let b = j["board"].flatMap(Board.init) else { throw BoardError(status: 500, code: nil, message: "no board") }
        return b
    }

    func updateBoard(_ id: String, _ fields: JSONValue) async throws -> Board? {
        try await call("PATCH", "/api/boards/\(Self.id(id))", fields)["board"].flatMap(Board.init)
    }

    func deleteBoard(_ id: String) async throws {
        _ = try await call("DELETE", "/api/boards/\(Self.id(id))")
    }

    /// The new card, and why it couldn't start when it was added into In progress.
    func addCard(board: String, _ fields: JSONValue) async throws -> (BoardCard?, String?) {
        let j = try await call("POST", "/api/boards/\(Self.id(board))/cards", fields)
        return (j["card"].flatMap(BoardCard.init), Self.message(j["error"]))
    }

    /// The card as the Mac left it, and why it couldn't start, when it
    /// was moved into In progress and didn't.
    func updateCard(_ id: String, _ fields: JSONValue) async throws -> (BoardCard?, String?) {
        let j = try await call("PATCH", "/api/boards/cards/\(Self.id(id))", fields)
        return (j["card"].flatMap(BoardCard.init), Self.message(j["error"]))
    }

    /// Where a card's file is fetched: the file, or a JPEG of an image whose
    /// long side is at most `thumb` (256, 512 or 1024).
    static func attachmentPath(card: String, _ attachment: String, thumb: Int? = nil) -> String {
        "/api/boards/cards/\(id(card))/attachments/\(id(attachment))" + (thumb.map { "?thumb=\($0)" } ?? "")
    }

    func deleteCard(_ id: String) async throws {
        _ = try await call("DELETE", "/api/boards/cards/\(Self.id(id))")
    }

    /// Starts it now. An error beside the card: it couldn't start and is back in To do.
    func run(_ id: String) async throws -> (BoardCard?, String?) {
        let j = try await call("POST", "/api/boards/cards/\(Self.id(id))/run", .object([:]))
        return (j["card"].flatMap(BoardCard.init), Self.message(j["error"]))
    }

    /// Sends its chat a follow-up; the card goes back to In progress.
    func send(_ id: String, text: String) async throws -> (BoardCard?, String?) {
        let j = try await call("POST", "/api/boards/cards/\(Self.id(id))/send", ["text": .string(text)])
        return (j["card"].flatMap(BoardCard.init), Self.message(j["error"]))
    }

    /// The card whose chat is this pane, and its board; nil when the pane
    /// isn't a card's, or the Mac's Alma predates the lookup.
    func byPane(_ pane: String) async throws -> PaneBoard? {
        let j: JSONValue
        do {
            j = try await call("GET", "/api/boards/by-pane/\(Self.id(pane))")
        } catch let e as BoardError where e.status == 404 {
            return nil
        }
        guard let card = j["card"].flatMap(BoardCard.init), let board = j["board"].flatMap(Board.init) else { return nil }
        return PaneBoard(card: card, board: board)
    }

    private static func message(_ e: JSONValue?) -> String? {
        guard let e, !e.isNull else { return nil }
        return e["message"]?.string ?? e.string ?? e["code"]?.string
    }
}
