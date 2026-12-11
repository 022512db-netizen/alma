// The boards of the Mac on screen, and the cards of the one open. Fetched
// on demand and again whenever the Mac broadcasts `board_changed`; a fetch
// that started before one of the phone's own edits is dropped and asked
// again, so a card just dragged never jumps back for a moment.

import Foundation
import Observation

@MainActor
@Observable
final class BoardStore {
    /// Whether this Mac's Alma has boards; nil until it has answered.
    private(set) var available: Bool?
    private(set) var boards: [Board] = []
    private(set) var listLoaded = false
    /// The board open, as last fetched, and its cards (in column, then order).
    private(set) var board: Board?
    private(set) var cards: [BoardCard] = []
    /// Why the open board couldn't be fetched, while it can't.
    private(set) var loadError: String?
    /// Each herdr pane started from a card: the card and its board, as last
    /// looked up (a pane known not to be a card's is absent).
    private(set) var panes: [String: PaneBoard] = [:]
    /// Bumped on every `board_changed`, so an open chat looks its card up again.
    private(set) var revision = 0

    @ObservationIgnored private var openID: String?
    @ObservationIgnored private var refetch: Task<Void, Never>?
    /// Bumped as each edit starts; edits still on their way.
    @ObservationIgnored private var editEpoch = 0
    @ObservationIgnored private var editsInFlight = 0

    func reset() {
        refetch?.cancel()
        refetch = nil
        available = nil
        boards = []
        listLoaded = false
        board = nil
        cards = []
        loadError = nil
        openID = nil
        panes = [:]
    }

    func cards(in column: BoardColumn) -> [BoardCard] { cards.filter { $0.column == column } }

    func card(_ id: String) -> BoardCard? { cards.first { $0.id == id } }

    // MARK: Fetching

    func refreshList(api: AlmaAPI?) async {
        guard let api else { return }
        do {
            let list = try await BoardAPI(backend: api.backend).boards()
            boards = list
            listLoaded = true
            available = true
        } catch let e as BoardError where e.unsupported {
            available = false
        } catch {
            // Unreachable for now: say nothing new about it.
        }
    }

    /// Show this board (nil: none) and fetch it.
    func open(_ id: String?, api: AlmaAPI?) async {
        if openID != id {
            openID = id
            board = boards.first { $0.id == id }
            cards = []
            loadError = nil
        }
        guard let id else { return }
        await fetch(id, api: api)
    }

    private func fetch(_ id: String, api: AlmaAPI?) async {
        guard let api else { return }
        let epoch = editEpoch
        do {
            let (b, c) = try await BoardAPI(backend: api.backend).board(id)
            guard openID == id else { return }
            // An edit started meanwhile: this answer may be from before it.
            guard epoch == editEpoch, editsInFlight == 0 else { return changed(boardId: id, api: api) }
            board = b
            cards = c
            loadError = nil
            if let i = boards.firstIndex(where: { $0.id == id }) { boards[i] = b }
        } catch {
            guard openID == id, !error.isCancellation else { return }
            if cards.isEmpty { loadError = error.localizedDescription }
        }
    }

    // Board issue sync (X: @JonahFu)
    /// A refresh of a board that syncs issues asks the Mac to sync them now
    /// (its own sync waits minutes). The board comes back with
    /// `issuesError` when the CLI failed; any other failure says nothing new.
    func syncIssues(_ id: String?, api: AlmaAPI?) async {
        guard let id, let api else { return }
        // The list is the newest (a refresh fetches it first), then the board open.
        let known = boards.first { $0.id == id } ?? (board?.id == id ? board : nil)
        guard known?.issues != nil else { return }
        guard let b = try? await BoardAPI(backend: api.backend).syncIssues(board: id) else { return }
        if let i = boards.firstIndex(where: { $0.id == id }) { boards[i] = b }
        if openID == id { board = b }
    }

    // Board project sync (X: @JonahFu)
    /// The same for a board linked to a project: the Mac syncs it now, and
    /// the board comes back with `projectSyncError` when that failed.
    func syncProject(_ id: String?, api: AlmaAPI?) async {
        guard let id, let api else { return }
        let known = boards.first { $0.id == id } ?? (board?.id == id ? board : nil)
        guard known?.projectSync != nil else { return }
        guard let b = try? await BoardAPI(backend: api.backend).syncProject(board: id) else { return }
        if let i = boards.firstIndex(where: { $0.id == id }) { boards[i] = b }
        if openID == id { board = b }
    }

    /// The projects a board can sync with; the Mac's message when it can't
    /// list them (the `project` scope missing, say).
    func projects(_ id: String, api: AlmaAPI?) async throws -> [BoardProject] {
        guard let api else { throw BoardError(status: 0, code: nil, message: String(localized: "Not connected")) }
        return try await BoardAPI(backend: api.backend).projects(board: id)
    }

    /// Which card's chat the pane is, if any. A failed lookup keeps what was known.
    func lookUp(pane: String, api: AlmaAPI?) async {
        guard let api else { return }
        do {
            let found = try await BoardAPI(backend: api.backend).byPane(pane)
            if panes[pane] != found { panes[pane] = found }
        } catch {}
    }

    /// The Mac says a board changed (nil: the list), or the link came back.
    func changed(boardId: String?, api: AlmaAPI?) {
        revision &+= 1
        guard available == true || boardId == nil else { return }
        refetch?.cancel()
        refetch = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(200))
            guard let self, !Task.isCancelled else { return }
            await self.refreshList(api: api)
            if let open = self.openID, boardId == nil || boardId == open { await self.fetch(open, api: api) }
        }
    }

    // MARK: Edits

    private func editing<T>(_ api: AlmaAPI?, _ work: (BoardAPI) async throws -> T) async throws -> T {
        guard let api else { throw BoardError(status: 0, code: nil, message: String(localized: "Not connected")) }
        editEpoch &+= 1
        editsInFlight += 1
        defer {
            editsInFlight -= 1
            if editsInFlight == 0, let open = openID { changed(boardId: open, api: api) }
        }
        return try await work(BoardAPI(backend: api.backend))
    }

    private func put(_ card: BoardCard?) {
        guard let card, card.boardId == openID || card.boardId.isEmpty else { return }
        if let i = cards.firstIndex(where: { $0.id == card.id }) {
            if cards[i].column == card.column { cards[i] = card; return }
            cards.remove(at: i)
        }
        place(card, at: nil)
    }

    /// Into its column at `index` (nil: the bottom).
    private func place(_ card: BoardCard, at index: Int?) {
        let column = cards.indices.filter { cards[$0].column == card.column }
        if let index, column.indices.contains(index) {
            cards.insert(card, at: column[index])
        } else if let last = column.last {
            cards.insert(card, at: last + 1)
        } else {
            // Columns keep their order in the array: before the first card
            // of a later column.
            let later = BoardColumn.allCases.drop { $0 != card.column }.dropFirst()
            let at = cards.firstIndex { later.contains($0.column) } ?? cards.endIndex
            cards.insert(card, at: at)
        }
    }

    func createBoard(_ fields: JSONValue, api: AlmaAPI?) async throws -> Board {
        let b = try await editing(api) { try await $0.createBoard(fields) }
        if !boards.contains(where: { $0.id == b.id }) { boards.append(b) }
        return b
    }

    func updateBoard(_ id: String, _ fields: JSONValue, api: AlmaAPI?) async throws {
        let b = try await editing(api) { try await $0.updateBoard(id, fields) }
        if let b {
            if let i = boards.firstIndex(where: { $0.id == id }) { boards[i] = b }
            if openID == id { board = b }
        }
    }

    func deleteBoard(_ id: String, api: AlmaAPI?) async throws {
        try await editing(api) { try await $0.deleteBoard(id) }
        boards.removeAll { $0.id == id }
        if openID == id { board = nil; cards = [] }
    }

    /// Returns why it couldn't start, when it was added into In progress.
    @discardableResult
    func addCard(_ fields: JSONValue, api: AlmaAPI?) async throws -> String? {
        guard let id = openID else { return nil }
        let (card, error) = try await editing(api) { try await $0.addCard(board: id, fields) }
        put(card)
        return error
    }

    func updateCard(_ id: String, _ fields: JSONValue, api: AlmaAPI?) async throws {
        let (card, _) = try await editing(api) { try await $0.updateCard(id, fields) }
        put(card)
    }

    /// Moves it now, then tells the Mac. Returns why it couldn't start,
    /// when it was moved into In progress and the Mac put it back.
    @discardableResult
    func move(_ id: String, to column: BoardColumn, index: Int? = nil, api: AlmaAPI?) async throws -> String? {
        guard let i = cards.firstIndex(where: { $0.id == id }) else { return nil }
        var card = cards.remove(at: i)
        let was = card.column
        card.column = column
        // Its own slot counts while it is taken out of the same column.
        place(card, at: index)
        var fields: [String: JSONValue] = ["column": .string(column.rawValue)]
        if let index { fields["index"] = .number(Double(index)) }
        do {
            let (fresh, error) = try await editing(api) { try await $0.updateCard(id, .object(fields)) }
            put(fresh)
            return error
        } catch {
            if let j = cards.firstIndex(where: { $0.id == id }) {
                var back = cards.remove(at: j)
                back.column = was
                place(back, at: nil)
            }
            throw error
        }
    }

    /// Returns why it couldn't start (it is back in To do).
    @discardableResult
    func run(_ id: String, api: AlmaAPI?) async throws -> String? {
        let (card, error) = try await editing(api) { try await $0.run(id) }
        put(card)
        return error
    }

    @discardableResult
    func send(_ id: String, text: String, api: AlmaAPI?) async throws -> String? {
        let (card, error) = try await editing(api) { try await $0.send(id, text: text) }
        put(card)
        return error
    }

    /// Opens an issue for the card in its board's repo (Board issue sync, X: @JonahFu).
    func createIssue(_ id: String, api: AlmaAPI?) async throws {
        let card = try await editing(api) { try await $0.createIssue(card: id) }
        put(card)
    }

    /// Puts the card in its board's project (Board project sync, X: @JonahFu).
    /// A 409 (already in it, or being added) only refetches the board.
    func addToProject(_ id: String, api: AlmaAPI?) async throws {
        do {
            let card = try await editing(api) { try await $0.addToProject(card: id) }
            put(card)
        } catch let e as BoardError where e.status == 409 {}
    }

    func deleteCard(_ id: String, api: AlmaAPI?) async throws {
        let had = cards
        cards.removeAll { $0.id == id }
        do {
            try await editing(api) { try await $0.deleteCard(id) }
        } catch {
            cards = had
            throw error
        }
    }
}
