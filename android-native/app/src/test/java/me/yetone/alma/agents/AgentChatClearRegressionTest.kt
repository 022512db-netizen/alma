package me.yetone.alma.agents

import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.ReceiveChannel
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.relay.TunnelBody
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.nio.file.Files
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicReference

/**
 * Regression tests for Android Herdr chat message-list clear bugs:
 * 1. `since=end` resume delta with a new `session_id` must re-fetch full page
 *    instead of wiping `items` with `[]`.
 * 2. `since=end` resume delta while `startOver()` flips `mustReplace` in flight
 *    must re-fetch full page instead of wiping `items` with `[]`.
 * 3. `since=end` resume deltas must never overwrite the full page in AgentCache.
 * 4. `read_failed` / `pane_not_found` must not arm `missSince`, and healthy
 *    stream frames must clear `missSince`.
 * 5. The same session read back empty (its file being written over) must not
 *    empty the chat unless it stays empty.
 */
class AgentChatClearRegressionTest {
    private class FakeSocket : BackendSocket {
        private val ch = Channel<SocketMessage>(Channel.UNLIMITED)
        override val messages: ReceiveChannel<SocketMessage> = ch
        override suspend fun send(text: String) {}
        override suspend fun close() { ch.close() }
        fun emit(json: String) { ch.trySend(SocketMessage.Text(json)) }
        fun drop() { ch.close() }
    }

    private class ScriptedBackend(
        private val onGet: suspend (String) -> HttpResponse,
    ) : Backend {
        val paths = CopyOnWriteArrayList<String>()
        val sockets = CopyOnWriteArrayList<FakeSocket>()
        override val displayName: String = "scripted"
        override val isEncrypted: Boolean = true

        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            paths.add(path)
            return onGet(path)
        }

        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw UnsupportedOperationException()

        override suspend fun socket(path: String): BackendSocket =
            FakeSocket().also { sockets.add(it) }

        override suspend fun shutdown() {}

        fun dropSockets() {
            val copy = sockets.toList()
            sockets.clear()
            copy.forEach { it.drop() }
        }
    }

    private fun jsonResp(body: String) = HttpResponse(200, emptyMap(), body.toByteArray())

    private fun pageResp(session: String, start: Long, end: Long, items: List<Pair<String, String>>): HttpResponse {
        val arr = items.joinToString(",") { (id, text) -> """{"id":"$id","kind":"assistant","text":"$text"}""" }
        return jsonResp("""{"session_id":"$session","page":{"start":$start,"end":$end,"items":[$arr]}}""")
    }

    private fun errorResp(code: String) = jsonResp("""{"error":{"code":"$code","message":"$code"}}""")

    private suspend fun waitUntil(timeoutMs: Long = 5_000L, cond: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (!cond() && System.currentTimeMillis() < deadline) delay(20)
    }

    @Test fun resumeSessionChangeRefetchesFullPageInsteadOfWipingWithEmptyDelta() = runBlocking {
        val session = AtomicReference("agy-1")
        val backend = ScriptedBackend { path ->
            val cur = session.get()
            if ("since=" in path) {
                pageResp(cur, 100, 100, emptyList())
            } else if (cur == "agy-1") {
                pageResp(cur, 0, 100, listOf("m1" to "one", "m2" to "two", "m3" to "three"))
            } else {
                pageResp(cur, 0, 60, listOf("m1" to "one", "m2" to "two"))
            }
        }

        val model = AgentChatModel("p1")
        val job = launch { model.run(backend) }
        try {
            waitUntil { model.items.size == 3 && backend.sockets.isNotEmpty() }
            assertEquals(listOf("m1", "m2", "m3"), model.items.map { it.id })

            session.set("agy-1~c2")
            backend.dropSockets()
            waitUntil { model.items.map { it.id } == listOf("m1", "m2") && backend.sockets.isNotEmpty() }
            assertEquals(listOf("m1", "m2"), model.items.map { it.id })
            assertEquals(AgentChatModel.Phase.Ready, model.phase)
            assertTrue(backend.paths.size >= 3)
            assertTrue("since=100" in backend.paths[1])
            assertFalse("since=" in backend.paths[2])
        } finally {
            job.cancelAndJoin()
        }
    }

    @Test fun resumeInFlightStartOverRefetchesFullPageInsteadOfWiping() = runBlocking {
        val sinceStarted = CompletableDeferred<Unit>()
        val releaseSince = CompletableDeferred<Unit>()
        val backend = ScriptedBackend { path ->
            if ("since=" in path) {
                sinceStarted.complete(Unit)
                releaseSince.await()
                pageResp("s1", 100, 100, emptyList())
            } else {
                pageResp("s1", 0, 100, listOf("m1" to "one", "m2" to "two"))
            }
        }

        val model = AgentChatModel("p1")
        val job = launch { model.run(backend) }
        try {
            waitUntil { model.items.size == 2 && backend.sockets.isNotEmpty() }
            backend.dropSockets()
            sinceStarted.await()
            // Rewind calls startOver() while the `since=100` request is in flight!
            model.startOver()
            releaseSince.complete(Unit)

            waitUntil { backend.paths.size >= 3 && backend.sockets.isNotEmpty() }
            assertEquals(listOf("m1", "m2"), model.items.map { it.id })
            assertEquals(AgentChatModel.Phase.Ready, model.phase)
            assertFalse("since=" in backend.paths[2])
        } finally {
            job.cancelAndJoin()
        }
    }

    /** The file is written over between two reads: a shorter `end` with no
     *  rows, then the conversation again. */
    @Test fun sameSessionReadEmptyForAMomentKeepsTheChat() = runBlocking {
        val state = AtomicReference("full")
        val rows = listOf("m1" to "one", "m2" to "two")
        val backend = ScriptedBackend { path ->
            when {
                state.get() == "empty" -> pageResp("s1", 0, 0, emptyList())
                "since=" in path -> pageResp("s1", 100, 100, emptyList())
                state.get() == "back" -> pageResp("s1", 0, 80, rows + ("m3" to "three"))
                else -> pageResp("s1", 0, 100, rows)
            }
        }
        val model = AgentChatModel("p1")
        val job = launch { model.run(backend) }
        try {
            waitUntil { model.items.size == 2 && backend.sockets.isNotEmpty() }
            state.set("empty")
            val asked = backend.paths.size
            backend.dropSockets()
            val until = System.currentTimeMillis() + 1_500
            while (System.currentTimeMillis() < until) {
                assertEquals(listOf("m1", "m2"), model.items.map { it.id })
                delay(20)
            }
            assertTrue(backend.paths.size > asked)
            state.set("back")
            waitUntil(10_000L) { model.items.size == 3 }
            assertEquals(listOf("m1", "m2", "m3"), model.items.map { it.id })
        } finally {
            job.cancelAndJoin()
        }
    }

    @Test fun sessionThatStaysEmptyIsShownEmpty() = runBlocking {
        val empty = AtomicReference(false)
        val backend = ScriptedBackend { path ->
            when {
                empty.get() -> pageResp("s1", 0, 0, emptyList())
                "since=" in path -> pageResp("s1", 100, 100, emptyList())
                else -> pageResp("s1", 0, 100, listOf("m1" to "one"))
            }
        }
        val model = AgentChatModel("p1").apply { missGraceMs = 200L; retryBaseMs = 50L }
        val job = launch { model.run(backend) }
        try {
            waitUntil { model.items.size == 1 && backend.sockets.isNotEmpty() }
            empty.set(true)
            backend.dropSockets()
            waitUntil(10_000L) { model.items.isEmpty() }
            assertTrue(model.items.isEmpty())
        } finally {
            job.cancelAndJoin()
        }
    }

    @Test fun resumeEmptyDeltaDoesNotOverwriteDiskCache() = runBlocking {
        val dir = Files.createTempDirectory("agent-cache-delta").toFile()
        try {
            val cache = AgentCache(dir)
            val backend = ScriptedBackend { path ->
                if ("since=" in path) pageResp("s1", 200, 200, emptyList())
                else pageResp("s1", 0, 200, listOf("a" to "hello", "b" to "world"))
            }
            val model = AgentChatModel("p1", cache)
            val job = launch { model.run(backend) }
            try {
                waitUntil { model.items.size == 2 && backend.sockets.isNotEmpty() }
                delay(150)

                backend.dropSockets()
                waitUntil { backend.paths.size >= 2 && backend.sockets.isNotEmpty() }
                delay(150)

                val reopened = AgentChatModel("p1", cache).also { it.restore() }
                assertEquals(listOf("a", "b"), reopened.items.map { it.id })
            } finally {
                job.cancelAndJoin()
            }
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test fun aComputerThatCannotReadTheChatLeavesTheKeptPageUp() = runBlocking {
        val dir = Files.createTempDirectory("agent-cache-kept").toFile()
        try {
            java.io.File(dir, AgentCache.chatFile("p1")).writeText(
                """{"start": 0, "end": 2, "items": [{"id": "k1", "kind": "assistant", "text": "kept"}]}""",
            )
            val backend = ScriptedBackend { HttpResponse(200, emptyMap(), """{"error":{"code":"read_failed","message":"timed out"}}""".toByteArray()) }
            val model = AgentChatModel("p1", AgentCache(dir))
            val job = launch { model.run(backend) }
            try {
                waitUntil { model.items.isNotEmpty() }
                delay(100)
                assertEquals(listOf("k1"), model.items.map { it.id })
            } finally {
                job.cancelAndJoin()
            }
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test fun readFailedDoesNotArmMissGraceAndHealthyStreamClearsMissSince() = runBlocking {
        val nextError = AtomicReference<String?>(null)
        val backend = ScriptedBackend { path ->
            val err = nextError.getAndSet(null)
            if (err != null) {
                errorResp(err)
            } else if ("since=" in path) {
                pageResp("s1", 100, 100, emptyList())
            } else {
                pageResp("s1", 0, 100, listOf("m1" to "one", "m2" to "two"))
            }
        }

        val model = AgentChatModel("p1")
        model.missGraceMs = 250L
        val job = launch { model.run(backend) }
        try {
            waitUntil { model.items.size == 2 && backend.sockets.isNotEmpty() }

            // 1) A read_failed error followed by > grace delay must NOT cause a later single no_agent_session to wipe.
            nextError.set("read_failed")
            var before = backend.paths.size
            backend.dropSockets()
            waitUntil { backend.paths.size > before && backend.sockets.isNotEmpty() }
            delay(350)

            // 2) First transient no_agent_session starts fresh grace -> items stay.
            nextError.set("no_agent_session")
            before = backend.paths.size
            backend.dropSockets()
            waitUntil { backend.paths.size > before && backend.sockets.isNotEmpty() }
            assertEquals(listOf("m1", "m2"), model.items.map { it.id })

            // 3) Healthy tick clears missSince; after > grace delay, another single no_agent_session still keeps items.
            backend.sockets.last().emit("""{"type":"tick","end":100}""")
            delay(350)
            nextError.set("no_agent_session")
            before = backend.paths.size
            backend.dropSockets()
            waitUntil { backend.paths.size > before && backend.sockets.isNotEmpty() }
            assertEquals(listOf("m1", "m2"), model.items.map { it.id })
            assertEquals(AgentChatModel.Phase.Ready, model.phase)
        } finally {
            job.cancelAndJoin()
        }
    }

    @Test fun resumeShrinkAndSyncSessionRestartStream() = runBlocking {
        val session = AtomicReference("s1")
        val shrank = java.util.concurrent.atomic.AtomicBoolean(false)
        val backend = ScriptedBackend { path ->
            if (session.get() == "s2") {
                pageResp("s2", 0, 30, listOf("s2-1" to "switched"))
            } else if (shrank.get()) {
                pageResp("s1", 0, 40, listOf("n1" to "replaced"))
            } else if ("since=" in path) {
                pageResp("s1", 100, 100, emptyList())
            } else {
                pageResp("s1", 0, 100, listOf("m1" to "old1", "m2" to "old2"))
            }
        }

        val model = AgentChatModel("p1")
        val job = launch { model.run(backend) }
        try {
            waitUntil { model.items.size == 2 && backend.sockets.isNotEmpty() }

            // Tick reporting end < current end signals replacement -> full reload replaces items.
            shrank.set(true)
            backend.sockets.last().emit("""{"type":"tick","end":40}""")
            waitUntil { model.items.map { it.id } == listOf("n1") && backend.sockets.size >= 2 }

            // syncSession immediately restarts stream on new session.
            session.set("s2")
            model.syncSession("s2")
            waitUntil { model.items.map { it.id } == listOf("s2-1") }
            assertEquals(listOf("s2-1"), model.items.map { it.id })
        } finally {
            job.cancelAndJoin()
        }
    }

    @Test fun workingUnavailableRetriesPromptlyWithoutNudge() = runBlocking {
        val ready = java.util.concurrent.atomic.AtomicBoolean(false)
        val backend = ScriptedBackend {
            if (ready.get()) pageResp("s1", 0, 20, listOf("u1" to "hello"))
            else errorResp("no_agent_session")
        }
        val model = AgentChatModel("p1")
        model.setWorking(true)
        val job = launch { model.run(backend) }
        try {
            waitUntil { model.phase == AgentChatModel.Phase.Unavailable("no_agent_session") }
            ready.set(true)
            // No nudge arrives; working pane should recover in ~2s instead of 15s.
            waitUntil(4_000L) { model.phase == AgentChatModel.Phase.Ready }
            assertEquals(AgentChatModel.Phase.Ready, model.phase)
            assertEquals(listOf("u1"), model.items.map { it.id })
        } finally {
            job.cancelAndJoin()
        }
    }

    @Test fun backsOffOnKeptMissWithMustReplaceAndRepeatedSessionChanged() = runBlocking {
        val mode = AtomicReference("s1")
        val backend = ScriptedBackend {
            when (mode.get()) {
                "s1" -> pageResp("s1", 0, 50, listOf("m1" to "one"))
                "err" -> errorResp("pane_not_found")
                else -> pageResp("s2", 0, 30, listOf("s2-1" to "recovered"))
            }
        }

        val model = AgentChatModel("p1").apply {
            retryBaseMs = 60L
            retryMaxMs = 240L
            fastRetryBaseMs = 30L
            settleWindowMs = 200L
        }
        val job = launch { model.run(backend) }
        try {
            waitUntil { model.items.size == 1 && backend.sockets.isNotEmpty() }

            mode.set("err")
            val baseReqs = backend.paths.size
            val baseSockets = backend.sockets.size
            backend.sockets.last().emit("""{"type":"session_changed"}""")
            delay(360)

            val deltaReqs = backend.paths.size - baseReqs
            assertTrue("expected 1..5 GETs during 360ms outage, got $deltaReqs", deltaReqs in 1..5)
            assertEquals("must not dial WS while mustReplace and load failed", baseSockets, backend.sockets.size)
            assertEquals(listOf("m1"), model.items.map { it.id })
            assertEquals(AgentChatModel.Phase.Ready, model.phase)

            mode.set("s2")
            waitUntil { model.items.map { it.id } == listOf("s2-1") && backend.sockets.size > baseSockets }
            assertEquals(listOf("s2-1"), model.items.map { it.id })

            val spamReqsBase = backend.paths.size
            var emitted = 0
            repeat(40) {
                while (emitted < backend.sockets.size) {
                    backend.sockets[emitted].emit("""{"type":"session_changed"}""")
                    emitted += 1
                }
                delay(8)
            }
            val spamDelta = backend.paths.size - spamReqsBase
            assertTrue("expected repeated session_changed to back off (<=6 GETs), got $spamDelta", spamDelta <= 6)
        } finally {
            job.cancelAndJoin()
        }
    }
}
