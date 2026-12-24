package me.yetone.alma.agents

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.fail
import org.junit.Test

/**
 * Stop on an agent's chat (Discord: tuantuantrader — "Stopping…" stayed and
 * the turn went on): Esc again while the screen still shows it at work, and
 * an Esc that never reached the computer is an error, not a silent wait.
 * Port of AgentStopTests.swift.
 */
class AgentStopTest {
    private class FakeBackend(val stopsAt: Int, val offline: Boolean = false) : Backend {
        var escs = 0
        override val displayName = "fake"
        override val isEncrypted = true
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            if (offline) throw RelayError.NotConnected()
            val rpc = body?.let { JsonValue.parse(it) }?.get("method")?.string
            val screen = if (escs >= stopsAt) "✻ Sautéed for 2s · done 11:01 PM" else "✻ Onioning… (22s · ↓ 767 tokens)"
            val result = if (rpc == "pane.send_keys") {
                escs += 1
                JsonValue.of("ok" to true)
            } else {
                JsonValue.of("read" to JsonValue.of("text" to "$screen\n\n────\n› \n────"))
            }
            return HttpResponse(200, emptyMap(), JsonValue.of("result" to result).encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw RelayError.NotConnected()
        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    private val pane = HerdrPane.from(JsonValue.parse("""{"pane_id":"p1","tab_id":"t1","workspace_id":"w1","agent":"codex"}""")!!)!!

    private fun agents(backend: Backend) = AgentsModel(backend, CoroutineScope(Dispatchers.Unconfined))

    @Test fun escGoesAgainOnlyWhileItWorks() = runBlocking {
        for ((stopsAt, want) in listOf(1 to 1, 2 to 2, 99 to 3)) {
            val backend = FakeBackend(stopsAt)
            agents(backend).stop(pane, emptyList(), look = listOf(5L, 5L))
            assertEquals("stops at $stopsAt", want, backend.escs)
        }
    }

    @Test fun anEscThatNeverArrivedThrows() = runBlocking {
        try {
            agents(FakeBackend(1, offline = true)).stop(pane, emptyList(), look = emptyList())
            fail("it said nothing")
        } catch (e: RelayError.NotConnected) {
        }
    }
}
