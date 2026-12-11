package me.yetone.alma.agents

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.KeyValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Whether the computer has boards (X: @JonahFu): only its own "no such
 *  route" hides them; a fetch that fails keeps its last answer, kept across
 *  launches per pairing, and is asked again. Mirrors iOS BoardStoreTests. */
class BoardAvailabilityTest {
    private class Memory : KeyValue {
        val values = HashMap<String, String>()
        override fun get(key: String) = values[key]
        override fun set(key: String, value: String?) { if (value == null) values.remove(key) else values[key] = value }
        override fun contains(key: String) = key in values
    }

    /** Answers GET /api/boards with [status] and [body]; the next
     *  [unreachable] calls get no answer at all. */
    private class Mac(var status: Int = 404, var body: String = "Cannot GET /api/boards") : Backend {
        var unreachable = 0
        var calls = 0
        override val displayName = "mac"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            calls++
            if (unreachable > 0) { unreachable--; throw java.io.IOException("timed out") }
            return HttpResponse(status, mapOf("content-type" to "application/json"), this.body.toByteArray())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw RelayError.NotConnected()
        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    private val oneBoard = """{"boards":[{"id":"b1","name":"Alma"}]}"""
    private fun store(memory: KeyValue = Memory()) = BoardStore(CoroutineScope(Dispatchers.Unconfined), memory)

    @Test fun failedFetchKeepsTheLastAnswer() = runTest {
        val mem = Memory()
        val mac = Mac()
        val api = AlmaApi(mac)
        val s = store(mem)
        s.show(null, "mac1")
        assertNull(s.supported)
        mac.unreachable = 1
        assertEquals(BoardStore.Answer.Unreachable, s.refreshList(api))
        assertEquals(BoardStore.Answer.Unreachable, s.refreshList(null))
        assertNull(s.supported)

        mac.status = 200; mac.body = oneBoard
        assertEquals(BoardStore.Answer.Boards, s.refreshList(api))
        assertEquals(true, s.supported)
        assertEquals(1, s.knownCount)

        // The next launch: shown at once, and kept through a relay's 502,
        // a 401, a herdr refusal and a timeout.
        val next = store(mem)
        next.show(null, "mac1")
        assertEquals(true, next.supported)
        assertEquals(1, next.knownCount)
        for ((status, body) in listOf(502 to "Bad Gateway", 401 to """{"error":"unauthorized"}""", 200 to """{"error":{"code":"herdr","message":"no"}}""")) {
            mac.status = status; mac.body = body
            assertEquals(BoardStore.Answer.Unreachable, next.refreshList(api))
        }
        mac.unreachable = 1
        assertEquals(BoardStore.Answer.Unreachable, next.refreshList(api))
        assertEquals(true, next.supported)
        assertEquals(1, next.knownCount)
    }

    /** Only the Mac's own 404, or a page that isn't a board list, hides
     *  boards; that is kept too, until a newer Alma answers with them. */
    @Test fun oldMacIsRememberedUntilItHasBoards() = runTest {
        val mem = Memory()
        val mac = Mac()
        val api = AlmaApi(mac)
        val s = store(mem)
        s.show(null, "mac1")
        assertEquals(BoardStore.Answer.Unsupported, s.refreshList(api))
        assertEquals(false, s.supported)
        val next = store(mem)
        next.show(null, "mac1")
        assertEquals(false, next.supported)
        next.show(null, "mac2")
        assertNull(next.supported)
        // A web page where the list should be.
        mac.status = 200; mac.body = "<html></html>"
        assertEquals(BoardStore.Answer.Unsupported, next.refreshList(api))
        // A board route's own 404 says nothing about boards.
        mac.status = 404; mac.body = """{"error":{"code":"not_found","message":"no"}}"""
        next.show(null, "mac3")
        assertEquals(BoardStore.Answer.Unreachable, next.refreshList(api))
        assertNull(next.supported)
        next.show(null, "mac1")
        mac.status = 200; mac.body = """{"boards":[]}"""
        assertEquals(BoardStore.Answer.Boards, next.refreshList(api))
        assertEquals(true, next.supported)
        assertEquals(0, next.knownCount)
    }

    /** The probe asks again while there is no answer, and stops at one. */
    @Test fun probeAsksUntilTheMacAnswers() = runTest {
        val mac = Mac(200, oneBoard).apply { unreachable = 2 }
        val s = store()
        s.show(null, "mac1")
        var asked = 0
        s.probe { asked++; AlmaApi(mac) }
        assertEquals(3, asked)
        assertEquals(true, s.supported)

        val old = Mac()
        val other = store()
        other.probe { AlmaApi(old) }
        assertEquals(1, old.calls)
        assertEquals(false, other.supported)

        val gone = store()
        var tries = 0
        gone.probe(listOf(5L, 5L)) { tries++; null }
        assertEquals(3, tries)
        assertNull(gone.supported)
    }

    /** Another computer's boards replace the list, with its own memory. */
    @Test fun showAnotherComputer() = runTest {
        val mac = Mac(200, oneBoard)
        val s = store()
        s.show(null, "mac1")
        s.refreshList(AlmaApi(mac))
        assertEquals(1, s.boards.size)
        s.show("mini", "mini")
        assertEquals("mini", s.computer)
        assertTrue(s.boards.isEmpty())
        assertNull(s.supported)
        s.show(null, "mac1")
        assertEquals(true, s.supported)
        assertEquals(1, s.knownCount)
    }

    /** `board_changed` from a Mac not yet heard from asks for the list; one
     *  from another computer than the one shown doesn't. */
    @Test fun boardChangedAsksBeforeAnyAnswer() = runTest {
        val mac = Mac(200, oneBoard)
        val s = BoardStore(this, Memory())
        s.show("mini", "mini")
        s.changed("b1", AlmaApi(mac))
        advanceUntilIdle()
        assertEquals(0, mac.calls)
        s.changed("b1", AlmaApi(mac), "mini")
        advanceUntilIdle()
        assertEquals(1, mac.calls)
        assertEquals(true, s.supported)
    }
}
