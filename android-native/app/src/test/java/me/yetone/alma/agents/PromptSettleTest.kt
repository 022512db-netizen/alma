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
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test

/** A message from the phone's field to an agent herdr still holds as
 *  starting: asked again while its output settles, then pasted in with
 *  Enter, as a new tab's first prompt is (yetone/alma-releases#952).
 *  Mirrors desktop's prompt_settle_test.go and iOS's PromptSettleTests. */
class PromptSettleTest {
    /** agent.prompt is refused `holds` times (-1: always). */
    private class Host(val holds: Int, val code: String, val message: String) : Backend {
        var asks = 0
        val methods = mutableListOf<String>()
        override val displayName = "fake"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val json = body?.let { JsonValue.parse(it) } ?: JsonValue.Null
            val m = json["method"]?.string ?: ""
            methods += m
            var out = JsonValue.of("result" to JsonValue.of())
            if (m == "agent.prompt") {
                asks++
                if (holds < 0 || asks <= holds) out = JsonValue.of("error" to JsonValue.of("code" to code, "message" to message))
            }
            return HttpResponse(200, emptyMap(), out.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw RelayError.NotConnected()
        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    private fun model(mac: Host) = AgentsModel(mac, CoroutineScope(Dispatchers.Unconfined))

    @Before
    fun setUp() {
        AgentsModel.promptRetryMs = 5L
    }

    @After
    fun tearDown() {
        AgentsModel.promptRetryMs = 500L
        AgentsModel.composerSettleMs = 8_000L
    }

    @Test fun waitsOutAnAgentStillStarting() = runBlocking {
        AgentsModel.composerSettleMs = 5_000L
        val mac = Host(3, "agent_not_ready", "codex-1 is not ready")
        model(mac).prompt("p1", "hi")
        assertEquals(List(4) { "agent.prompt" }, mac.methods)
    }

    @Test fun pastesIntoOneThatNeverSettles() = runBlocking {
        AgentsModel.composerSettleMs = 60L
        val mac = Host(-1, "unavailable", "codex-1 is still starting: its output has not settled")
        model(mac).prompt("p1", "hi")
        assertTrue(mac.methods.toString(), mac.methods.size > 2)
        assertEquals(listOf("pane.send_text", "pane.send_keys"), mac.methods.takeLast(2))
    }

    @Test fun otherRefusalsComeBackAtOnce() = runBlocking {
        val mac = Host(-1, "agent_blocked", "trust this folder?")
        try {
            model(mac).prompt("p1", "hi")
            fail("expected a failure")
        } catch (e: AgentError) {
            assertEquals("agent_blocked", e.code)
        }
        assertEquals(listOf("agent.prompt"), mac.methods)
    }
}
