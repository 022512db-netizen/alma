package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Boards as docs/board.md has the computer send them, and a card moved
 *  ahead of the computer's answer. */
class BoardModelsTest {
    private fun card(id: String, column: String, order: Double, vararg more: Pair<String, Any?>) = BoardCard.from(
        JsonValue.of("id" to id, "boardId" to "b1", "title" to id, "column" to column, "order" to order, *more),
    )!!

    /** What Alma adds under a card's task splits off at the marker; a
     *  message without it stays whole. */
    @Test fun splitsBoardContext() {
        val task = "Fix the archive.\n\n---\nA rule the person typed stays."
        val context = " Added by Alma; the task is everything above the line.\nYou are the chat of card c4 \"Fix\" on the board \"Alma\" (b1), in the column In progress (doing)."
        val (said, ctx) = BoardContext.split(task + "\n\n---\n[Board context]" + context)
        assertEquals(task, said)
        assertEquals(context.trim(), ctx)
        // A follow-up from `alma board send`: the note, then one line.
        val send = BoardContext.split("Also run the UI tests.\n\n---\n[Board context] Card c4 \"Fix\" is back In progress.")
        assertEquals("Also run the UI tests.", send.first)
        assertEquals("Card c4 \"Fix\" is back In progress.", send.second)
        for (plain in listOf("Just a message", "Talk about [Board context] here", "a\n---\n[Board context] b", "")) {
            assertEquals(plain, BoardContext.split(plain).first)
            assertNull(BoardContext.split(plain).second)
        }
    }

    @Test fun parsesBoard() {
        val b = Board.from(
            JsonValue.of(
                "id" to "b1", "name" to "Alma", "workspace" to "alma", "cwd" to "", "agent" to "codex",
                "parallel" to 2, "follow" to true,
                "counts" to JsonValue.of("todo" to 3, "doing" to 1, "review" to 0, "done" to 4, "needsYou" to 1),
            ),
        )!!
        assertEquals("Alma", b.name)
        assertEquals("alma", b.workspace)
        assertNull(b.cwd)
        assertEquals(AgentKind.Codex, b.agent)
        assertEquals(2, b.parallel)
        assertTrue(b.follow)
        assertEquals(3, b.counts[BoardColumn.Todo])
        assertEquals(1, b.counts.needsYou)
        assertNull(b.projectDir)
    }

    @Test fun parsesProjectDir() {
        val b = Board.from(JsonValue.of("id" to "b2", "name" to "App", "cwd" to "~/code/app", "projectDir" to "/Users/me/code/app"))!!
        assertEquals("/Users/me/code/app", b.projectDir)
        assertNull(Board.from(JsonValue.of("id" to "b3", "projectDir" to ""))!!.projectDir)
    }

    @Test fun parsesCardAndChat() {
        val c = card(
            "c1", "review", 2.0, "needsYou" to false, "lastReply" to "  Done.  ", "error" to "",
            "chat" to JsonValue.of("paneId" to "p1", "workspaceId" to "w1", "agent" to "claude", "status" to "done", "title" to "Fix it"),
        )
        assertEquals(BoardColumn.Review, c.column)
        assertEquals("Done.", c.lastReply)
        assertNull(c.error)
        assertEquals(BoardChatStatus.Done, c.chat!!.status)
        assertEquals("p1", c.openPane)
        val gone = card("c2", "doing", 0.0, "chat" to JsonValue.of("paneId" to "p2", "status" to "gone"))
        assertNull(gone.openPane)
        assertEquals(BoardColumn.Todo, card("c3", "nowhere", 0.0).column)
    }

    private val detail = BoardDetail(
        Board("b1", "Alma"),
        listOf(card("a", "todo", 0.0), card("b", "todo", 1.0), card("c", "todo", 2.0), card("d", "doing", 0.0)),
    )

    @Test fun movesAcrossColumnsToTheBottom() {
        val d = detail.moving(detail.cards.first { it.id == "a" }, BoardColumn.Doing)
        assertEquals(listOf("b", "c"), d.cards(BoardColumn.Todo).map { it.id })
        assertEquals(listOf("d", "a"), d.cards(BoardColumn.Doing).map { it.id })
        assertEquals(2, d.board.counts.todo)
        assertEquals(2, d.board.counts.doing)
    }

    @Test fun movesWithinAColumn() {
        val d = detail.moving(detail.cards.first { it.id == "c" }, BoardColumn.Todo, 0)
        assertEquals(listOf("c", "a", "b"), d.cards(BoardColumn.Todo).map { it.id })
        val e = detail.moving(detail.cards.first { it.id == "a" }, BoardColumn.Todo, 99)
        assertEquals(listOf("b", "c", "a"), e.cards(BoardColumn.Todo).map { it.id })
    }

    @Test fun replacesAndRemoves() {
        val moved = card("a", "doing", 5.0, "needsYou" to true)
        val d = detail.replacing(moved)
        assertEquals(BoardColumn.Doing, d.cards.first { it.id == "a" }.column)
        assertEquals(1, d.board.counts.needsYou)
        assertEquals(3, d.removing("b").cards.size)
        assertEquals(2, d.removing("b").board.counts.doing)
    }

    /** A card's files as the computer lists them; an older computer sends
     *  none, and an entry without an id is skipped. */
    @Test fun parsesAttachments() {
        val c = card(
            "c1", "todo", 0.0,
            "attachments" to JsonValue.Arr(
                listOf(
                    JsonValue.of(
                        "id" to "a_1", "name" to "shot.png", "path" to "/Users/me/Alma/boards/b1/attachments/c1/shot.png",
                        "kind" to "image", "bytes" to 1_234_567, "mime" to "image/png", "addedAt" to "2026-11-29T10:00:00.000Z",
                    ),
                    JsonValue.of("id" to "a_2", "name" to "spec.pdf", "path" to "/x/spec.pdf", "kind" to "file", "bytes" to 2048),
                    JsonValue.of("name" to "no id"),
                ),
            ),
        )
        assertEquals(listOf("a_1", "a_2"), c.attachments.map { it.id })
        val img = c.attachments[0]
        assertTrue(img.isImage)
        assertEquals("shot.png", img.name)
        assertEquals("/Users/me/Alma/boards/b1/attachments/c1/shot.png", img.path)
        assertEquals(1_234_567L, img.bytes)
        assertEquals("image/png", img.mime)
        assertEquals("1.2 MB", img.size)
        val pdf = c.attachments[1]
        assertEquals(false, pdf.isImage)
        assertNull(pdf.mime)
        assertEquals("2 KB", pdf.size)
        assertEquals(emptyList<BoardAttachment>(), card("c2", "todo", 0.0).attachments)
        assertEquals(emptyList<BoardAttachment>(), card("c3", "todo", 0.0, "attachments" to null).attachments)
    }

    @Test fun attachmentRoutes() {
        assertEquals("/api/boards/cards/c_1/attachments/a_2", BoardAttachment.route("c_1", "a_2"))
        assertEquals("/api/boards/cards/c_1/attachments/a_2?thumb=512", BoardAttachment.route("c_1", "a_2", thumb = 512))
    }

    /** Board issue sync (docs/board.md, Issues): the board's sync and repo,
     *  a card's issue, and what older computers leave out. */
    @Test fun parsesIssues() {
        val b = Board.from(
            JsonValue.of(
                "id" to "b1", "name" to "Alma",
                "issues" to JsonValue.of("provider" to "gitea", "host" to "gitea.example.com", "repo" to "me/app", "label" to "agent", "close" to false, "skip" to listOf(3, 4)),
                "issueRemote" to JsonValue.of("provider" to "gitea", "host" to "gitea.example.com", "repo" to "me/app"),
                "issuesError" to "gt is not signed in to gitea.example.com: run `gt auth login --host https://gitea.example.com`",
            ),
        )!!
        val sync = b.issues!!
        assertEquals(IssueRemote("gitea", "gitea.example.com", "me/app"), sync.remote)
        assertEquals("agent", sync.label)
        assertEquals(false, sync.close)
        assertEquals(sync.remote, b.issueRemote)
        assertTrue(b.issuesError!!.contains("gt auth login"))

        // Absent close means on; a blank label means every issue.
        val on = Board.from(JsonValue.of("id" to "b2", "issues" to JsonValue.of("provider" to "github", "host" to "github.com", "repo" to "o/r", "label" to " ")))!!
        assertTrue(on.issues!!.close)
        assertNull(on.issues!!.label)
        assertNull(on.issueRemote)
        assertNull(on.issuesError)

        // An older computer: none of it.
        val old = Board.from(JsonValue.of("id" to "b3"))!!
        assertNull(old.issues)
        assertNull(old.issueRemote)
        assertNull(Board.from(JsonValue.of("id" to "b4", "issues" to JsonValue.of("provider" to "github")))!!.issues)

        val c = card(
            "c1", "todo", 0.0,
            "issue" to JsonValue.of("provider" to "github", "host" to "github.com", "repo" to "o/r", "number" to 123, "url" to "https://github.com/o/r/issues/123", "sig" to "abc", "closed" to true),
        )
        val i = c.issue!!
        assertEquals(123, i.number)
        assertEquals("https://github.com/o/r/issues/123", i.url)
        assertTrue(i.closed)
        assertEquals("o/r", i.remote.repo)
        assertNull(card("c2", "todo", 1.0).issue)
        assertNull(card("c3", "todo", 2.0, "issue" to JsonValue.of("repo" to "o/r")).issue)
    }

    /** What the settings sheet sends for the sync: nothing when unchanged,
     *  false to turn it off, { label, close } to turn it on or change it. */
    @Test fun issuesPatch() {
        val remote = IssueRemote("github", "github.com", "o/r")
        val off = Board("b1", "A", issueRemote = remote)
        assertNull(issuesChange(off, false, "", true))
        assertEquals(mapOf("label" to "", "close" to true), issuesChange(off, true, "", true))
        val on = off.copy(issues = BoardIssues(remote, "agent", close = true))
        assertNull(issuesChange(on, true, " agent ", true))
        assertEquals(false, issuesChange(on, false, "agent", true))
        assertEquals(mapOf("label" to "", "close" to true), issuesChange(on, true, "", true))
        assertEquals(mapOf("label" to "agent", "close" to false), issuesChange(on, true, "agent", false))
        // No repo, or a new board: never.
        assertNull(issuesChange(Board("b2", "B"), true, "", true))
        assertNull(issuesChange(null, true, "", true))
    }
}
