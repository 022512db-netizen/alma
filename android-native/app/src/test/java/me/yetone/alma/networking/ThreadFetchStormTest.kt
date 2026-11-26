package me.yetone.alma.networking

import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import me.yetone.alma.personal.PersonalThread
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.atomic.AtomicInteger

/**
 * pseudoyu (Discord): "iPhone Alma 1.69 走 relay 今天 GET /api/threads/:id 一共
 * 32.5 万次 约 10GB … 一分钟还有 2777 次". Home asked the computer whether
 * the personal conversation still existed on every move of the thread list
 * when the list never showed it, with no limit on asks in flight. Home now
 * asks only when the conversation leaves the list, one ask per thread at a
 * time with the answer kept a while, and no loop can fetch one thread's
 * page more than a few times in a row.
 */
class ThreadFetchStormTest {
    private class CountingBackend(val tid: String, val delayMs: Long = 0) : Backend {
        val gets = AtomicInteger()
        override val displayName = "fake"
        override val isEncrypted = true
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            if (method != "GET" || !path.startsWith("/api/threads/")) return HttpResponse(404, emptyMap(), "{}".toByteArray())
            gets.incrementAndGet()
            if (delayMs > 0) delay(delayMs)
            if (!path.startsWith("/api/threads/$tid?")) return HttpResponse(404, emptyMap(), """{"error":"Thread not found"}""".toByteArray())
            val json = """{"id":"$tid","title":"Home","model":"p:m","isGenerating":false,"createdAt":"2026-11-20T10:00:00.000Z",""" +
                """"updatedAt":"2026-11-22T10:00:00.000Z","metadata":{"activePath":[]},"messages":[]}"""
            return HttpResponse(200, emptyMap(), json.toByteArray())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw UnsupportedOperationException()
        override suspend fun socket(path: String): BackendSocket = throw UnsupportedOperationException()
        override suspend fun shutdown() {}
    }

    @Test fun homeAsksOnlyWhenTheConversationLeavesTheList() {
        // A chat the computer keeps off the list: the list moving is no news about it.
        assertFalse(PersonalThread.leftList("home", listOf("a", "b"), listOf("b", "a")))
        assertFalse(PersonalThread.leftList("home", listOf("a"), listOf("a", "c")))
        // Deleted on the computer: it was there and is gone.
        assertTrue(PersonalThread.leftList("home", listOf("home", "a"), listOf("a")))
        // Still there, only moved.
        assertFalse(PersonalThread.leftList("home", listOf("a", "home"), listOf("home", "a")))
        assertFalse(PersonalThread.leftList("draft-1", listOf("draft-1"), emptyList()))
    }

    @Test fun probesShareOneAskAndKeepTheAnswer() = runBlocking {
        val probes = ThreadProbes()
        val asks = AtomicInteger()
        val ask: suspend () -> Boolean? = { asks.incrementAndGet(); delay(100); true }
        val all = List(3) { async { probes.exists("t", ask = ask) } }.awaitAll()
        assertEquals(listOf(true, true, true), all)
        assertEquals("three asks at once are one question to the computer", 1, asks.get())
        probes.exists("t", ask = ask)
        assertEquals("the answer holds a while", 1, asks.get())
    }

    @Test fun aProbeAnswerExpiresAndAFailureIsNotKept() = runBlocking {
        val probes = ThreadProbes()
        var now = 1_000_000L
        val asks = AtomicInteger()
        var answer: Boolean? = false
        val ask: suspend () -> Boolean? = { asks.incrementAndGet(); answer }
        assertEquals(false, probes.exists("t", { now }, ask))
        assertEquals("a 404 holds too", false, probes.exists("t", { now }, ask))
        assertEquals(1, asks.get())
        now += ThreadProbes.TTL_MS + 1
        answer = null
        assertNull(probes.exists("t", { now }, ask))
        assertEquals("expired: asked again", 2, asks.get())
        assertNull(probes.exists("t", { now }, ask))
        assertEquals("no answer is not an answer to keep", 3, asks.get())
        answer = true
        assertEquals(true, probes.exists("t", { now }, ask))
        probes.forget("t")
        probes.exists("t", { now }, ask)
        assertEquals("forgotten: asked again", 5, asks.get())
    }

    @Test fun threadExistsGoesToTheComputerOnceForManyAsks() = runBlocking {
        val backend = CountingBackend("home", delayMs = 80)
        val api = AlmaApi(backend)
        val all = List(20) { async { api.threadExists("home") } }.awaitAll()
        assertTrue(all.all { it })
        assertEquals(false, api.probeThread("gone"))
        assertEquals(false, api.probeThread("gone"))
        assertEquals(2, backend.gets.get())
    }

    @Test fun thePacerLetsAFewGoThenSpacesTheRest() {
        val p = FetchPacer()
        val t0 = 1_000_000L
        repeat(FetchPacer.FREE) { assertEquals(0L, p.claim("t", t0)) }
        assertTrue(p.throttling("t"))
        assertEquals(FetchPacer.FIRST_GAP_MS, p.claim("t", t0))
        assertEquals("another thread is not held up", 0L, p.claim("other", t0))
        // Waiting claims nothing: a second caller gets the same wait.
        assertEquals(FetchPacer.FIRST_GAP_MS, p.claim("t", t0))
        val t1 = t0 + FetchPacer.FIRST_GAP_MS
        assertEquals(0L, p.claim("t", t1))
        assertEquals("each one waits longer", FetchPacer.FIRST_GAP_MS * 2, p.claim("t", t1))
        // Kept at it, the gap stops growing at MAX_GAP_MS.
        var t = t1
        repeat(10) {
            t += p.claim("t", t)
            assertEquals(0L, p.claim("t", t))
        }
        assertEquals(FetchPacer.MAX_GAP_MS, p.claim("t", t))
        // Left alone for a while: free again.
        assertEquals(0L, p.claim("t", t + FetchPacer.MAX_GAP_MS + FetchPacer.QUIET_MS + 100))
        assertFalse(p.throttling("t"))
    }

    @Test fun aLoopCannotHammerOneThread() = runBlocking {
        val backend = CountingBackend("home")
        val api = AlmaApi(backend)
        val end = System.currentTimeMillis() + 1_200
        while (System.currentTimeMillis() < end) runCatching { api.threadPage("home", tail = 60) }
        // FREE at once, one at 0.5 s, and the one asked then waits until
        // 1.5 s: 8 in all, where the loop alone would have sent thousands.
        assertEquals(FetchPacer.FREE + 2, backend.gets.get())
    }

    @Test fun aCancelledWaitSendsNothing() = runBlocking {
        val backend = CountingBackend("home")
        val api = AlmaApi(backend)
        repeat(FetchPacer.FREE) { api.threadPage("home", tail = 60) }
        val waiting = launch { api.threadPage("home", tail = 60) }
        delay(50)
        waiting.cancel()
        waiting.join()
        delay(600)
        assertEquals(FetchPacer.FREE, backend.gets.get())
    }
}
