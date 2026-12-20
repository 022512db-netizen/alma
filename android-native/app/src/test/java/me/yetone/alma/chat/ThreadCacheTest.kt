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
        c.save(listOf(thread(listOf("u1", "a2"))), listOf(ws))
        c.flush()
        val l = c.list()!!
        assertEquals(listOf("t1"), l.threads.map { it.id })
        assertTrue(l.threads.single().activePath.isEmpty())
        assertEquals(listOf(ws), l.workspaces)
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
