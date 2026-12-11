// Boards: herdr chats scheduled from a kanban (docs/board.md). The computer
// moves and starts the cards; the phone shows them, edits them and asks for
// moves. Models, the REST calls and the store the screens read.

package me.yetone.alma.agents

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.ApiError
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.Iso
import me.yetone.alma.support.JsonValue
import java.net.URLEncoder
import java.time.Instant

enum class BoardColumn(val raw: String, val title: String) {
    Todo("todo", "To do"), Doing("doing", "In progress"), Review("review", "Review"), Done("done", "Done");

    companion object {
        fun of(raw: String?): BoardColumn = entries.firstOrNull { it.raw == raw } ?: Todo
    }
}

data class BoardCounts(val todo: Int = 0, val doing: Int = 0, val review: Int = 0, val done: Int = 0, val needsYou: Int = 0) {
    operator fun get(c: BoardColumn): Int = when (c) {
        BoardColumn.Todo -> todo
        BoardColumn.Doing -> doing
        BoardColumn.Review -> review
        BoardColumn.Done -> done
    }

    companion object {
        fun from(j: JsonValue?): BoardCounts = BoardCounts(
            j?.get("todo")?.int ?: 0, j?.get("doing")?.int ?: 0, j?.get("review")?.int ?: 0,
            j?.get("done")?.int ?: 0, j?.get("needsYou")?.int ?: 0,
        )

        fun of(cards: List<BoardCard>) = BoardCounts(
            cards.count { it.column == BoardColumn.Todo }, cards.count { it.column == BoardColumn.Doing },
            cards.count { it.column == BoardColumn.Review }, cards.count { it.column == BoardColumn.Done },
            cards.count { it.needsYou },
        )
    }
}

// Board issue sync (X: @JonahFu): a board takes its repo's GitHub or Gitea
// issues as To do cards and closes them when their cards reach Done
// (docs/board.md, Issues). The computer runs `gh`/`gt`/`tea`; the phone
// switches it on and shows the links.

/** A GitHub or Gitea repo: the board folder's git remote. */
data class IssueRemote(val provider: String, val host: String, val repo: String) {
    companion object {
        fun from(j: JsonValue?): IssueRemote? {
            val repo = j?.get("repo")?.string?.takeIf { it.isNotBlank() } ?: return null
            return IssueRemote(j["provider"]?.string ?: "github", j["host"]?.string ?: "", repo)
        }
    }
}

/** A board's issue sync: its repo, the label it takes (null: every open
 *  issue) and whether a card reaching Done closes its issue. */
data class BoardIssues(val remote: IssueRemote, val label: String? = null, val close: Boolean = true) {
    companion object {
        fun from(j: JsonValue?): BoardIssues? {
            val remote = IssueRemote.from(j) ?: return null
            return BoardIssues(remote, j?.get("label")?.string?.trim()?.takeIf { it.isNotEmpty() }, j?.get("close")?.bool != false)
        }

        /** The PATCH value that turns sync on, or updates it. */
        fun patch(label: String, close: Boolean): Map<String, Any?> = mapOf("label" to label.trim(), "close" to close)
    }
}

/** The issue a card came from, or was opened from it. */
data class CardIssue(val remote: IssueRemote, val number: Int, val url: String, val closed: Boolean = false) {
    companion object {
        fun from(j: JsonValue?): CardIssue? {
            val remote = IssueRemote.from(j) ?: return null
            val number = j?.get("number")?.int?.takeIf { it > 0 } ?: return null
            return CardIssue(remote, number, j["url"]?.string ?: "", j["closed"]?.bool ?: false)
        }
    }
}

// Board project sync (X: @JonahFu): a board follows one GitHub Project or
// Gitea project board, its cards moving with their items' Status both ways
// (docs/board.md, Projects). The computer runs `gh`/`gt`; the phone links a
// project, adds a card to it and shows why a sync failed.

/** The project a board syncs with. `field` and `map` are the CLI's. */
data class BoardProjectSync(
    val provider: String,
    val host: String,
    val owner: String,
    val number: Int,
    val repo: String? = null,
    val title: String? = null,
) {
    /** The project as the picker lists it. */
    val project: BoardProject get() = BoardProject(owner, number, title ?: "", repo)

    companion object {
        fun from(j: JsonValue?): BoardProjectSync? {
            val owner = j?.get("owner")?.string?.takeIf { it.isNotBlank() } ?: return null
            val number = j["number"]?.int?.takeIf { it > 0 } ?: return null
            return BoardProjectSync(
                j["provider"]?.string ?: "github", j["host"]?.string ?: "", owner, number,
                j["repo"]?.string?.takeIf { it.isNotBlank() }, j["title"]?.string?.trim()?.takeIf { it.isNotEmpty() },
            )
        }
    }
}

/** A project the board's owner has: `GET /api/boards/:id/projects`. */
data class BoardProject(
    val owner: String,
    val number: Int,
    val title: String,
    val repo: String? = null,
    val url: String? = null,
    val closed: Boolean = false,
) {
    /** owner/number, or owner/repo/number for a Gitea repo's own project
     *  (`repo` comes as owner/repo). */
    val ref: String
        get() = when {
            repo == null -> "$owner/$number"
            '/' in repo -> "$repo/$number"
            else -> "$owner/$repo/$number"
        }

    /** The same project as [link], whatever their titles say. */
    fun isLinked(link: BoardProjectSync?): Boolean =
        link != null && link.owner.equals(owner, ignoreCase = true) && link.number == number && (link.repo ?: "").equals(repo ?: "", ignoreCase = true)

    /** The PATCH value that links it. */
    val patch: Map<String, Any?>
        get() = buildMap {
            put("owner", owner)
            put("number", number)
            repo?.let { put("repo", it) }
            put("title", title)
        }

    companion object {
        fun from(j: JsonValue?): BoardProject? {
            val owner = j?.get("owner")?.string?.takeIf { it.isNotBlank() } ?: return null
            val number = j["number"]?.int?.takeIf { it > 0 } ?: return null
            return BoardProject(
                owner, number, j["title"]?.string?.trim() ?: "", j["repo"]?.string?.takeIf { it.isNotBlank() },
                j["url"]?.string?.takeIf { it.isNotBlank() }, j["closed"]?.bool ?: false,
            )
        }
    }
}

/** A card's item in its board's project; `status` is the option both sides
 *  last agreed on. */
data class CardItem(val id: String, val status: String? = null) {
    companion object {
        fun from(j: JsonValue?): CardItem? {
            val id = j?.get("id")?.string?.takeIf { it.isNotEmpty() } ?: return null
            return CardItem(id, j["status"]?.string?.takeIf { it.isNotEmpty() })
        }
    }
}

/** The agents a board can start. Absent = the user's coding agent setting. */
val BoardAgents = listOf(AgentKind.Claude, AgentKind.Codex, AgentKind.Pi)

data class Board(
    val id: String,
    val name: String,
    val workspace: String? = null,
    val cwd: String? = null,
    val agent: AgentKind? = null,
    val parallel: Int = 0,
    val follow: Boolean = false,
    val counts: BoardCounts = BoardCounts(),
    val updatedAt: Instant? = null,
    /** The project folder whose `.alma/boards.json` keeps the board; null =
     *  kept only in Alma's own boards.json. */
    val projectDir: String? = null,
    /** Its issue sync; null = off. */
    val issues: BoardIssues? = null,
    /** The repo whose issues it can sync; null when its folder has none. */
    val issueRemote: IssueRemote? = null,
    /** Why the last sync failed, with the command that fixes it. */
    val issuesError: String? = null,
    /** The project it syncs with; null = none. */
    val projectSync: BoardProjectSync? = null,
    /** Why the last project sync failed, with the command that fixes it. */
    val projectSyncError: String? = null,
) {
    /** "Sync with Project" shows where "Sync issues" does, and wherever a
     *  board is linked already (to unlink it). */
    val canSyncProject: Boolean get() = issueRemote != null || projectSync != null

    /** Why its syncs failed, issues first: a quiet line each. */
    val syncErrors: List<String> get() = listOfNotNull(issuesError, projectSyncError).distinct()

    companion object {
        fun from(j: JsonValue?): Board? {
            val id = j?.get("id")?.string ?: return null
            return Board(
                id, j["name"]?.string ?: id,
                j["workspace"]?.string?.takeIf { it.isNotBlank() }, j["cwd"]?.string?.takeIf { it.isNotBlank() },
                AgentKind.of(j["agent"]?.string), j["parallel"]?.int ?: 0, j["follow"]?.bool ?: false,
                BoardCounts.from(j["counts"]), Iso.parse(j["updatedAt"]?.string),
                j["projectDir"]?.string?.takeIf { it.isNotBlank() },
                BoardIssues.from(j["issues"]), IssueRemote.from(j["issueRemote"]),
                j["issuesError"]?.string?.trim()?.takeIf { it.isNotEmpty() },
                BoardProjectSync.from(j["projectSync"]),
                j["projectSyncError"]?.string?.trim()?.takeIf { it.isNotEmpty() },
            )
        }
    }
}

/** herdr's live status of a card's pane, or Gone once the pane is closed. */
enum class BoardChatStatus(val raw: String) {
    Working("working"), Blocked("blocked"), Done("done"), Idle("idle"), Unknown("unknown"), Gone("gone");

    companion object {
        fun of(raw: String?): BoardChatStatus = entries.firstOrNull { it.raw == raw } ?: Unknown
    }
}

data class BoardChat(
    val paneId: String,
    val workspaceId: String?,
    val workspace: String?,
    val agent: AgentKind?,
    val status: BoardChatStatus,
    val title: String?,
) {
    companion object {
        fun from(j: JsonValue?): BoardChat? {
            val pane = j?.get("paneId")?.string ?: return null
            return BoardChat(
                pane, j["workspaceId"]?.string, j["workspace"]?.string, AgentKind.of(j["agent"]?.string),
                BoardChatStatus.of(j["status"]?.string), j["title"]?.string?.trim()?.takeIf { it.isNotEmpty() },
            )
        }
    }
}

/** A file on a card (docs/board.md, Attachments). It lives on the computer
 *  the server runs on; the phone only shows it, fetched through the backend:
 *  a thumbnail for an image, the file itself to open. */
data class BoardAttachment(
    val id: String,
    val name: String,
    /** Where it is on the server's computer (what the card's chat opens). */
    val path: String = "",
    val isImage: Boolean = false,
    val bytes: Long = 0,
    val mime: String? = null,
) {
    /** "1.2 MB". */
    val size: String get() = me.yetone.alma.support.ByteCount.file(bytes)

    companion object {
        fun from(j: JsonValue?): BoardAttachment? {
            val id = j?.get("id")?.string ?: return null
            return BoardAttachment(
                id, j["name"]?.string ?: "", j["path"]?.string ?: "", j["kind"]?.string == "image",
                j["bytes"]?.long ?: 0, j["mime"]?.string?.takeIf { it.isNotBlank() },
            )
        }

        /** Where a card's file is fetched: the file, or a JPEG of an image
         *  whose long side is at most [thumb] (256, 512 or 1024). */
        fun route(card: String, attachment: String, thumb: Int? = null): String =
            "/api/boards/cards/${enc(card)}/attachments/${enc(attachment)}" + (thumb?.let { "?thumb=$it" } ?: "")
    }
}

data class BoardCard(
    val id: String,
    val boardId: String,
    val title: String,
    val body: String = "",
    val column: BoardColumn = BoardColumn.Todo,
    val order: Double = 0.0,
    val workspace: String? = null,
    val cwd: String? = null,
    val agent: AgentKind? = null,
    val chat: BoardChat? = null,
    val needsYou: Boolean = false,
    val lastReply: String? = null,
    val error: String? = null,
    val updatedAt: Instant? = null,
    /** Oldest first; empty from a computer whose Alma predates them. */
    val attachments: List<BoardAttachment> = emptyList(),
    val issue: CardIssue? = null,
    /** Its item in the board's project; null = not in it. */
    val item: CardItem? = null,
) {
    /** The pane to open, unless it was closed. */
    val openPane: String? get() = chat?.takeIf { it.status != BoardChatStatus.Gone }?.paneId

    /** "Add to Project": the board syncs with one and the card isn't in it. */
    fun canAddToProject(board: Board?): Boolean = board?.projectSync != null && item == null

    companion object {
        fun from(j: JsonValue?): BoardCard? {
            val id = j?.get("id")?.string ?: return null
            return BoardCard(
                id, j["boardId"]?.string ?: "", j["title"]?.string ?: "", j["body"]?.string ?: "",
                BoardColumn.of(j["column"]?.string), j["order"]?.double ?: 0.0,
                j["workspace"]?.string?.takeIf { it.isNotBlank() }, j["cwd"]?.string?.takeIf { it.isNotBlank() },
                AgentKind.of(j["agent"]?.string), BoardChat.from(j["chat"]), j["needsYou"]?.bool ?: false,
                j["lastReply"]?.string?.trim()?.takeIf { it.isNotEmpty() }, j["error"]?.string?.takeIf { it.isNotBlank() },
                Iso.parse(j["updatedAt"]?.string),
                j["attachments"]?.array?.mapNotNull { BoardAttachment.from(it) } ?: emptyList(),
                CardIssue.from(j["issue"]), CardItem.from(j["item"]),
            )
        }
    }
}

data class BoardDetail(val board: Board, val cards: List<BoardCard>) {
    fun cards(c: BoardColumn): List<BoardCard> = cards.filter { it.column == c }.sortedBy { it.order }

    /** [card] put in its column at [index] (null: the bottom), as the
     *  computer will once it answers. */
    fun moving(card: BoardCard, to: BoardColumn, index: Int? = null): BoardDetail {
        val others = cards(to).filter { it.id != card.id }
        val at = (index ?: others.size).coerceIn(0, others.size)
        val placed = others.toMutableList().apply { add(at, card.copy(column = to)) }
            .mapIndexed { i, c -> c.copy(order = i.toDouble()) }
        val rest = cards.filter { it.column != to && it.id != card.id }
        val all = rest + placed
        return copy(cards = all, board = board.copy(counts = BoardCounts.of(all)))
    }

    fun replacing(card: BoardCard): BoardDetail {
        val all = if (cards.any { it.id == card.id }) cards.map { if (it.id == card.id) card else it } else cards + card
        return copy(cards = all, board = board.copy(counts = BoardCounts.of(all)))
    }

    fun removing(id: String): BoardDetail {
        val all = cards.filter { it.id != id }
        return copy(cards = all, board = board.copy(counts = BoardCounts.of(all)))
    }
}

/**
 * What the computer's Alma adds under a card's task when it starts the
 * card's chat or sends it more work: the board and column, the cards beside
 * it and the `alma board` commands. The agent reads it; the person sees their
 * own words, the rest folded under the bubble.
 */
object BoardContext {
    const val MARKER = "\n\n---\n[Board context]"

    /** The text before the marker, and what follows it (null when there's none). */
    fun split(text: String): Pair<String, String?> {
        val at = text.indexOf(MARKER)
        if (at < 0) return text to null
        val context = text.substring(at + MARKER.length).trim()
        return text.substring(0, at) to context.ifEmpty { null }
    }
}

/** A chat started from a card: the card and its board. */
data class PaneBoard(val card: BoardCard, val board: Board)

/** A card the computer saved, and why it could not start it, if it couldn't
 *  (the card is back in To do then). */
data class CardResult(val card: BoardCard, val error: String?)

// MARK: - REST

private fun enc(s: String) = URLEncoder.encode(s, "UTF-8").replace("+", "%20")

/** The board routes answer `{ error: { code, message } }`, sometimes with a
 *  200 (herdr refused), which `check` would take for success. */
private fun boardCheck(r: HttpResponse): JsonValue {
    val j = r.json
    val err = j?.get("error")
    val message = err?.get("message")?.string ?: err?.string
    if (!r.isOK) throw ApiError(r.status, message ?: "HTTP ${r.status}")
    if (j == null) throw ApiError(r.status, "HTTP ${r.status}")
    if (message != null && j["card"] == null && j["board"] == null) throw ApiError(r.status, message)
    return j
}

private fun cardResult(j: JsonValue): CardResult {
    val card = BoardCard.from(j["card"]) ?: throw ApiError(200, "No card in the answer")
    val err = j["error"]
    return CardResult(card, err?.get("message")?.string ?: err?.string)
}

private suspend fun AlmaApi.json(method: String, path: String, body: JsonValue) =
    backend.request(method, path, mapOf("content-type" to "application/json"), body.encoded())

suspend fun AlmaApi.boards(): List<Board> {
    val j = boardCheck(backend.get("/api/boards"))
    val list = j["boards"]?.array ?: throw ApiError(200, "Not a board list")
    return list.mapNotNull { Board.from(it) }
}

suspend fun AlmaApi.board(id: String): BoardDetail {
    val j = boardCheck(backend.get("/api/boards/${enc(id)}"))
    val board = Board.from(j["board"]) ?: throw ApiError(404, "Board not found")
    return BoardDetail(board, j["cards"]?.array?.mapNotNull { BoardCard.from(it) } ?: emptyList())
}

/** Fields of a board to save: name, workspace, cwd, agent, parallel, follow,
 *  project (true = keep it in its project's `.alma/boards.json`). A null
 *  clears it. */
suspend fun AlmaApi.createBoard(fields: Map<String, Any?>): Board =
    Board.from(boardCheck(json("POST", "/api/boards", JsonValue.wrap(fields)))["board"]) ?: throw ApiError(200, "No board in the answer")

suspend fun AlmaApi.updateBoard(id: String, fields: Map<String, Any?>): Board =
    Board.from(boardCheck(json("PATCH", "/api/boards/${enc(id)}", JsonValue.wrap(fields)))["board"]) ?: throw ApiError(200, "No board in the answer")

suspend fun AlmaApi.deleteBoard(id: String) { boardCheck(backend.delete("/api/boards/${enc(id)}")) }

suspend fun AlmaApi.addCard(boardId: String, fields: Map<String, Any?>): CardResult =
    cardResult(boardCheck(json("POST", "/api/boards/${enc(boardId)}/cards", JsonValue.wrap(fields))))

/** title, body, column, index, workspace, cwd, agent. */
suspend fun AlmaApi.updateCard(id: String, fields: Map<String, Any?>): CardResult =
    cardResult(boardCheck(json("PATCH", "/api/boards/cards/${enc(id)}", JsonValue.wrap(fields))))

suspend fun AlmaApi.deleteCard(id: String) { boardCheck(backend.delete("/api/boards/cards/${enc(id)}")) }

suspend fun AlmaApi.runCard(id: String): CardResult =
    cardResult(boardCheck(json("POST", "/api/boards/cards/${enc(id)}/run", JsonValue.of())))

suspend fun AlmaApi.sendCard(id: String, text: String): CardResult =
    cardResult(boardCheck(json("POST", "/api/boards/cards/${enc(id)}/send", JsonValue.of("text" to text))))

/** Syncs the board's issues now: the board as it is after (its
 *  `issuesError` says why a sync failed). */
suspend fun AlmaApi.syncIssues(boardId: String): Board =
    Board.from(boardCheck(json("POST", "/api/boards/${enc(boardId)}/issues/sync", JsonValue.of()))["board"])
        ?: throw ApiError(200, "No board in the answer")

/** Opens an issue from the card (its title and body) and links the two. */
suspend fun AlmaApi.createIssue(cardId: String): BoardCard =
    BoardCard.from(boardCheck(json("POST", "/api/boards/cards/${enc(cardId)}/issue", JsonValue.of()))["card"])
        ?: throw ApiError(200, "No card in the answer")

/** The projects the board's repo owner has, to link one. */
suspend fun AlmaApi.boardProjects(boardId: String): List<BoardProject> {
    val j = boardCheck(backend.get("/api/boards/${enc(boardId)}/projects"))
    val list = j["projects"]?.array ?: throw ApiError(200, "Not a project list")
    return list.mapNotNull { BoardProject.from(it) }
}

/** Syncs the board with its project now: the board as it is after (its
 *  `projectSyncError` says why a sync failed). */
suspend fun AlmaApi.syncProject(boardId: String): Board =
    Board.from(boardCheck(json("POST", "/api/boards/${enc(boardId)}/project/sync", JsonValue.of()))["board"])
        ?: throw ApiError(200, "No board in the answer")

/** Adds the card to its board's project, at its column's status. */
suspend fun AlmaApi.addToProject(cardId: String): BoardCard =
    BoardCard.from(boardCheck(json("POST", "/api/boards/cards/${enc(cardId)}/item", JsonValue.of()))["card"])
        ?: throw ApiError(200, "No card in the answer")

/** The card whose chat is [pane], and its board; null when the pane isn't a
 *  card's, or the computer's Alma predates the lookup (404). */
suspend fun AlmaApi.boardByPane(pane: String): PaneBoard? {
    val j = try {
        boardCheck(backend.get("/api/boards/by-pane/${enc(pane)}"))
    } catch (e: ApiError) {
        if (e.status == 404) return null
        throw e
    }
    val card = BoardCard.from(j["card"]) ?: return null
    val board = Board.from(j["board"]) ?: return null
    return PaneBoard(card, board)
}

// MARK: - Store

/**
 * The computer's boards, refetched on `board_changed`. [supported] is null
 * until the computer answered, false when it has no boards API (an older
 * desktop): the Boards entry stays hidden then.
 */
class BoardStore(private val scope: CoroutineScope) {
    var boards by mutableStateOf<List<Board>>(emptyList()); private set
    var supported by mutableStateOf<Boolean?>(null); private set
    /** The boards shown, kept so a board opens on what it had. */
    val details = mutableStateMapOf<String, BoardDetail>()
    /** Bumped per board on each `board_changed`; screens refetch on it. */
    val revisions = mutableStateMapOf<String, Int>()
    /** Each herdr pane started from a card: the card and its board, as last
     *  looked up (a pane known not to be a card's is absent). */
    val panes = mutableStateMapOf<String, PaneBoard>()
    /** Bumped on every `board_changed`, so an open chat looks its card up again. */
    var revision by mutableIntStateOf(0); private set
    private var listJob: Job? = null

    fun revision(id: String): Int = revisions[id] ?: 0

    fun refresh(api: AlmaApi?, delayMs: Long = 0) {
        api ?: return
        listJob?.cancel()
        listJob = scope.launch {
            if (delayMs > 0) delay(delayMs)
            try {
                boards = api.boards()
                supported = true
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: ApiError) {
                // The computer answered, and not with boards.
                if (supported != true) supported = false
            } catch (_: Throwable) {
                // Offline: keep what was there.
            }
        }
    }

    /** `board_changed`: a null id means the list changed. */
    fun changed(boardId: String?, api: AlmaApi?) {
        revision++
        if (boardId != null) revisions[boardId] = revision(boardId) + 1
        refresh(api, 150)
    }

    /** Which card's chat [pane] is, if any. A failed lookup keeps what was known. */
    suspend fun lookUp(api: AlmaApi, pane: String) {
        val found = try {
            api.boardByPane(pane)
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Throwable) {
            return
        }
        if (found == null) panes.remove(pane) else if (panes[pane] != found) panes[pane] = found
    }

    suspend fun load(api: AlmaApi, id: String): BoardDetail {
        val d = api.board(id)
        put(id, d)
        return d
    }

    fun put(key: String, d: BoardDetail) {
        details[key] = d
        boards = boards.map { if (it.id == d.board.id) d.board else it }
    }

    fun forget(id: String) {
        details.remove(id)
        boards = boards.filter { it.id != id }
    }

    fun added(b: Board) {
        boards = boards.filter { it.id != b.id } + b
        supported = true
    }

    fun reset() {
        listJob?.cancel()
        boards = emptyList()
        supported = null
        details.clear()
        revisions.clear()
        panes.clear()
    }
}
