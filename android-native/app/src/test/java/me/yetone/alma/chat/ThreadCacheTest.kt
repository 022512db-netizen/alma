package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test
import java.nio.file.Files
import java.time.Instant

/**
 * Discord (tangcuyu): opening a conversation on the computer spun for a
 * long time before anything showed. The phone now keeps the end of each
 * conversation it has seen on disk and shows it at once; the computer's
 * answer settles it through the ledger, like any other snapshot.
 */
class ThreadCacheTest {
    private val t0: Instant = Instant.parse("2026-11-25T10:00:00Z")

    private fun msg(id: String, text: String = id) = ChatMessage.from(
        JsonValue.parse(
            """{"id":"$id","threadId":"t1","createdAt":"2026-11-25T09:00:00Z",
               "message":{"role":"${if (id.startsWith("u")) "user" else "assistant"}","parts":[{"type":"text","text":"$text"}]},
               "metadata":{"slotId":"s-$id"}}""",
        ),
    )!!

    private fun thread(path: List<String>) = ChatThread.from(
        JsonValue.parse(
            """{"id":"t1","title":"Long chat","isGenerating":true,"workspaceId":"w1",
               "createdAt":"2026-11-25T08:00:00Z","updatedAt":"2026-11-25T09:00:00Z",
               "metadata":{"activePath":[${path.joinToString(",") { "\"$it\"" }}],"gtdStatus":"todo"}}""",
        ),
    )!!

    private fun cache() = ThreadCache(Files.createTempDirectory("thread-cache").toFile())

    @Test fun aConversationComesBackAsItWasSeenWithOnlyItsTail() {
        val c = cache()
        val ids = (1..(ThreadCache.MESSAGE_LIMIT + 10)).map { if (it % 2 == 1) "u$it" else "a$it" }
        val streaming = msg("a-live", "half a repl")
        val list = ids.map { msg(it) } + ChatMessage.optimistic("optimistic-1", "t1", "unsent", emptyList()) + streaming
        c.save(thread(ids + "a-live"), list)
        c.flush()

        val back = c.conversation("t1")!!
        assertEquals("Long chat", back.thread.title)
        // A turn that was running is over by the time the copy is read.
        assertFalse(back.thread.isGenerating)
        assertEquals(ids + "a-live", back.thread.activePath)
        assertEquals("todo", back.thread.gtdStatus)
        // The outbox owns unsent bubbles; only the newest rows are kept.
        assertEquals((ids + "a-live").takeLast(ThreadCache.MESSAGE_LIMIT), back.messages.map { it.id })
        assertTrue(back.messages.none { it.isOptimistic })
        assertEquals("s-a-live", back.messages.last().metadata.slotId)
        assertEquals("half a repl", back.messages.last().parts.first().text)
    }

    @Test fun streamingPartsAreStoredAsDone() {
        val c = cache()
        val m = msg("a1").let { it.copy(parts = it.parts.map { p -> p.copy(state = "streaming") }) }
        c.save(thread(listOf("a1")), listOf(m))
        c.flush()
        assertEquals("done", c.conversation("t1")!!.messages.single().parts.single().state)
    }

    @Test fun theListKeepsRowsWithoutTheirPaths() {
        val c = cache()
        val ws = Workspace("w1", "proj", "/Users/me/proj", false, false, false, null, 3)
        c.save(ThreadListing(null, listOf(thread(listOf("u1", "a2")))), listOf(ws))
        c.flush()
        val l = c.list()!!
        assertEquals(listOf("t1"), l.threads.map { it.id })
        assertTrue(l.threads.single().activePath.isEmpty())
        assertEquals(listOf(ws), l.workspaces)
    }

    @Test fun aColdStartAsksForWhatChangedSinceTheCopy() {
        val c = cache()
        val sent = ThreadListing("W/\"1\"", listOf(thread(emptyList()), thread(emptyList()).copy(id = "t2", isGenerating = false)))
        c.save(sent, emptyList())
        c.flush()
        val back = c.list()!!
        // Shown as over, held as the computer said it: a turn that is still
        // running is not in the difference.
        assertTrue(back.threads.none { it.isGenerating })
        assertEquals("W/\"1\"", back.listing!!.etag)
        assertEquals(listOf(true, false), back.listing!!.threads.map { it.isGenerating })
        val now = back.listing!!.with(
            JsonValue.parse("""{"delta":1,"base":"W/\"1\"","count":2,"gone":[1],"rows":[[0,{"id":"t2","title":"Renamed"}]]}""")!!,
            "W/\"2\"",
        )!!
        assertEquals(listOf("t2" to "Renamed", "t1" to "Long chat"), now.threads.map { it.id to it.title })
        assertTrue(now.threads[1].isGenerating)
    }

    @Test fun theCopyIsWrittenOnlyWhenTheListChanged() {
        val c = cache()
        val file = java.io.File(c.dir, "list.json")
        val a = ThreadListing("a", listOf(thread(emptyList())))
        c.save(a, emptyList())
        c.flush()
        file.setLastModified(1_000)
        c.save(a, emptyList())
        c.flush()
        assertEquals(1_000, file.lastModified())
        c.save(ThreadListing("b", a.threads), emptyList())
        c.flush()
        assertEquals("b", c.list()!!.listing!!.etag)
        // Another computer's copy in between is another file.
        val other = cache()
        other.save(a, emptyList())
        c.save(a, emptyList())
        c.flush()
        assertEquals("a", c.list()!!.listing!!.etag)
        assertEquals("a", other.list()!!.listing!!.etag)
    }

    private fun change(from: String, title: String, generating: Boolean = false) = JsonValue.parse(
        """{"delta":1,"base":"$from","count":2,"gone":[0],"rows":[[0,{"id":"t1","title":"$title","isGenerating":$generating}]]}""",
    )!!

    @Test fun aChangedChatIsAddedToTheCopyNotTheListWrittenAgain() {
        val c = cache()
        val file = java.io.File(c.dir, "list.json")
        val ws = listOf(Workspace("w1", "proj", "/Users/me/proj", false, false, false, null, 3))
        var l = ThreadListing("0", listOf(thread(emptyList()), thread(emptyList()).copy(id = "t2", isGenerating = false)))
        c.save(l, ws)
        c.flush()
        file.setLastModified(1_000)
        for (i in 1..3) {
            l = l.with(change("${i - 1}", "Title $i\n中文", generating = i == 3), "$i")!!
            c.save(l, ws)
        }
        c.flush()
        assertEquals(1_000, file.lastModified())
        val back = c.list()!!
        assertEquals(listOf("Title 3\n中文", "Long chat"), back.threads.map { it.title })
        assertTrue(back.threads.none { it.isGenerating })
        assertTrue(back.listing!!.threads[0].isGenerating)
        assertEquals("3", back.listing!!.etag)
        // The next start goes on from there: nothing to write for the same
        // list, one more line for the next change.
        c.save(back.listing!!, ws)
        c.save(back.listing!!.with(change("3", "Title 4"), "4")!!, ws)
        c.flush()
        assertEquals(1_000, file.lastModified())
        assertEquals("4" to "Title 4", c.list()!!.let { it.listing!!.etag to it.threads[0].title })
        // Other projects, or a list that did not come from the last one: all of it.
        c.save(ThreadListing("9", l.threads), ws)
        c.flush()
        assertTrue(file.lastModified() > 1_000)
        assertFalse(java.io.File(c.dir, "list-changes.jsonl").exists())
        assertEquals("9" to "Title 3\n中文", c.list()!!.let { it.listing!!.etag to it.threads[0].title })
    }

    @Test fun aChangeCutShortIsLeftOut() {
        val c = cache()
        val changes = java.io.File(c.dir, "list-changes.jsonl")
        var l = ThreadListing("0", listOf(thread(emptyList()), thread(emptyList()).copy(id = "t2")))
        c.save(l, emptyList())
        for (i in 1..2) { l = l.with(change("${i - 1}", "Title $i"), "$i")!!; c.save(l, emptyList()) }
        c.flush()
        val whole = changes.readText()
        val first = whole.indexOf('\n') + 1
        for (cut in listOf(first, first + 5, whole.length - 1)) {
            // As after a crash: a new process, which knows only the files.
            val d = cache()
            d.dir.mkdirs()
            java.io.File(c.dir, "list.json").copyTo(java.io.File(d.dir, "list.json"))
            java.io.File(d.dir, "list-changes.jsonl").writeText(whole.substring(0, cut))
            val back = d.list()!!
            assertEquals("1" to "Title 1", back.listing!!.etag to back.threads[0].title)
            // Nothing is added after half a line.
            d.save(back.listing!!.with(change("1", "Title 2"), "2")!!, emptyList())
            d.flush()
            assertEquals("2" to "Title 2", d.list()!!.let { it.listing!!.etag to it.threads[0].title })
        }
        // Left from another list: not read on top of this one.
        val e = cache()
        e.save(ThreadListing("7", l.threads), emptyList())
        e.flush()
        java.io.File(e.dir, "list-changes.jsonl").writeText(whole)
        assertEquals("7" to "Title 2", e.list()!!.let { it.listing!!.etag to it.threads[0].title })
    }

    @Test fun manyChangesMakeAWholeListAgain() {
        val c = cache()
        val changes = java.io.File(c.dir, "list-changes.jsonl")
        var l = ThreadListing("0", listOf(thread(emptyList()), thread(emptyList()).copy(id = "t2")))
        c.save(l, emptyList())
        for (i in 1..900) {
            l = l.with(change("${i - 1}", "Title $i"), "$i")!!
            c.save(l, emptyList())
            if (i % 100 == 0) {
                c.flush()
                assertTrue(changes.length() <= 48 shl 10)
                assertEquals("$i" to "Title $i", c.list()!!.let { it.listing!!.etag to it.threads[0].title })
            }
        }
    }

    @Test fun theCopyLosesNothingButTheEmptyFields() {
        val row = JsonValue.parse(
            """{"id":"t1","title":"","model":"p:m","tools":null,"workspaceId":null,"isGenerating":false,"isFavorited":true,
               "isFavoritePinned":true,"favoritePinnedOrder":0,"sidebarPinSlot":2,"enableArtifacts":false,"fastMode":false,"skillIds":[],
               "metadata":{"gtdStatus":"done","readAt":1766000000000,"labelIds":["l1"],"personalRun":null},
               "createdAt":"2026-11-25T08:00:00Z","updatedAt":"2026-11-25T09:00:00Z"}""",
        )!!
        val t = ChatThread.from(row)!!
        assertNull(t.raw["tools"])
        assertNull(t.raw["isGenerating"])
        assertEquals(row["metadata"], t.raw["metadata"])
        val c = cache()
        c.save(ThreadListing("a", listOf(t)), emptyList())
        c.flush()
        val back = c.list()!!.threads.single()
        assertEquals(t.copy(raw = back.raw), back)
        assertEquals(false, back.fastMode)
        assertEquals(2, back.sidebarPinSlot)
        assertTrue(back.isFavoritePinned)
        assertEquals(t.readAt, back.readAt)
        assertFalse(back.isBackgroundRun)
    }

    @Test fun aRemovedConversationIsGone() {
        val c = cache()
        c.save(thread(listOf("a1")), listOf(msg("a1")))
        c.flush()
        c.remove("t1")
        c.flush()
        assertNull(c.conversation("t1"))
    }

    @Test fun aSavedConversationIsInMemoryForTheMainThread() {
        val c = cache()
        c.save(thread(listOf("a1")), listOf(msg("a1")))
        c.flush()
        // Gone from disk, still there to open with: no file read on a tap.
        java.io.File(c.dir, ThreadCache.threadFile("t1")).delete()
        assertEquals(listOf("a1"), c.cached("t1")!!.messages.map { it.id })
        // A newer save replaces what memory held, once written.
        c.save(thread(listOf("a1", "a2")), listOf(msg("a1"), msg("a2")))
        c.flush()
        assertEquals(listOf("a1", "a2"), c.cached("t1")!!.messages.map { it.id })
    }

    @Test fun prewarmReadsCopiesIntoMemory() {
        val a = cache()
        a.save(thread(listOf("a1")), listOf(msg("a1")))
        a.flush()
        val b = cache()
        b.dir.mkdirs()
        java.io.File(a.dir, ThreadCache.threadFile("t1")).copyTo(java.io.File(b.dir, ThreadCache.threadFile("t1")))
        assertNull(b.cached("t1"))
        b.prewarm(listOf("t1", "missing"))
        b.flush()
        assertEquals(listOf("a1"), b.cached("t1")!!.messages.map { it.id })
        assertNull(b.cached("missing"))
        assertEquals(listOf("a1"), kotlinx.coroutines.runBlocking { b.load("t1") }!!.messages.map { it.id })
    }

    @Test fun aClearedFolderLeavesNothingInMemory() {
        val c = cache()
        c.save(thread(listOf("a1")), listOf(msg("a1")))
        c.flush()
        c.clear()
        c.flush()
        assertNull(c.cached("t1"))
        assertNull(c.conversation("t1"))
    }

    @Test fun theComputersFirstPageSettlesTheCachedOne() {
        // On screen from the cache: u1…a4. The computer's tail is u3…a6
        // (a4 was edited away on the desktop meanwhile, so it is absent).
        val ledger = ThreadLedger()
        val cached = listOf("u1", "a2", "u3", "a4").map { msg(it) }
        val ticket = ledger.beginFetch(t0)
        val window = listOf("u3", "u5", "a6").map { msg(it, "fresh $it") }
        val w = ledger.withHeldPrefix(emptyList(), window, 2, listOf("u1", "a2", "u3", "u5", "a6"), ticket.requestedAt)
        val r = ledger.applyFetch(ticket, cached, w.snapshot, listOf("u1", "a2", "u3", "u5", "a6"), listOf("u1", "a2", "u3", "a4"))!!
        // A cached row has no live write: the snapshot replaces or drops it.
        assertEquals(listOf("u3", "u5", "a6"), r.messages.map { it.id })
        assertEquals("fresh u3", r.messages.first().parts.first().text)
        assertEquals(2, w.earlier)
    }
}
