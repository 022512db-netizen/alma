package me.yetone.alma.agents

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.networking.Idempotency
import me.yetone.alma.networking.deliverAcrossDrops
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/**
 * A prompt sent to an agent while the phone's link changes under it: the
 * relay drops, or the tunnel switches from the relay to the direct road,
 * after the request went out and before its answer came back. The agent
 * must get it once and the composer must not get it back. Port of
 * HerdrSendDeliveryTests.swift.
 */
class HerdrSendDeliveryTest {
    /** herdr behind the server's idempotency cache. */
    private class Mac {
        val prompts = mutableListOf<String>()
        val calls = mutableListOf<String>()
        private val answered = mutableMapOf<String, HttpResponse>()
        var notReady = false

        fun handle(headers: Map<String, String>, body: ByteArray?): HttpResponse {
            headers[Idempotency.HEADER]?.let { k -> answered[k]?.let { return it } }
            val json = body?.let { JsonValue.parse(it) }
            val method = json?.get("method")?.string.orEmpty()
            val params = json?.get("params")
            calls.add(method)
            val result = when {
                method == "agent.prompt" && notReady ->
                    JsonValue.of("error" to JsonValue.of("message" to "pane p1 is not an active named agent"))
                method == "agent.prompt" -> {
                    prompts.add(params?.get("text")?.string.orEmpty())
                    JsonValue.of("result" to JsonValue.of("ok" to true))
                }
                method == "pane.send_keys" -> {
                    if (params?.get("keys")?.encoded()?.toString(Charsets.UTF_8)?.contains("enter") == true) prompts.add("<enter>")
                    JsonValue.of("result" to null)
                }
                else -> JsonValue.of("result" to null)
            }
            val r = HttpResponse(200, emptyMap(), result.encoded())
            headers[Idempotency.HEADER]?.let { answered[it] = r }
            return r
        }
    }

    private enum class Cut { Wrote, Unwritten }

    /** The phone's relay backend, its link cut once by a route switch. */
    private class SwitchingBackend(val mac: Mac) : Backend {
        var cut: (call: Int, method: String) -> Cut? = { _, _ -> null }
        var reconnects = true
        var sends = 0
        private var cutOnce = false
        override val displayName = "fake relay"
        override val isEncrypted = true

        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val rpc = body?.let { JsonValue.parse(it) }?.get("method")?.string.orEmpty()
            return deliverAcrossDrops(
                keyed = headers.containsKey(Idempotency.HEADER),
                windowMs = 300,
                backoffMs = 1,
                log = {},
                connect = { if (cutOnce && !reconnects) throw RelayError.NotConnected() },
            ) {
                sends += 1
                val c = if (cutOnce) null else cut(sends, rpc)
                if (c != null) cutOnce = true
                if (c == Cut.Unwritten) throw RelayError.Unsent("Switching connection route")
                val r = mac.handle(headers, body)
                if (c == Cut.Wrote) throw RelayError.Closed("Switching connection route")
                r
            }
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw RelayError.NotConnected()
        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    private suspend fun outcome(agents: AgentsModel, text: String): HerdrSendOutcome =
        try { HerdrSendOutcome.of(agents.prompt("p1", text)) } catch (e: Throwable) { HerdrSendOutcome.of(e) }

    private fun agents(backend: Backend) = AgentsModel(backend, CoroutineScope(Dispatchers.Unconfined))

    /** The reported case: delivered, then relay → direct before the answer. */
    @Test fun relayToDirectSwitchAfterTheSendDeliversOnce() = runBlocking {
        val mac = Mac()
        val backend = SwitchingBackend(mac).apply { cut = { call, _ -> if (call == 1) Cut.Wrote else null } }
        val result = outcome(agents(backend), "refactor the parser")
        assertEquals("the agent got it once", listOf("refactor the parser"), mac.prompts)
        assertEquals("sent again on the new link", 2, backend.sends)
        assertEquals(HerdrSendOutcome.SentAfterDrop, result)
        assertTrue("never back into the field", result.delivered)
        assertNotNull(result.notice)
    }

    @Test fun switchBeforeTheFrameWentOutSendsItOnTheNewLink() = runBlocking {
        val mac = Mac()
        val backend = SwitchingBackend(mac).apply { cut = { call, _ -> if (call == 1) Cut.Unwritten else null } }
        val r = backend.post("/api/herdr/rpc", JsonValue.of("method" to "tab.rename"))
        assertTrue(r.isOK)
        assertEquals(listOf("tab.rename"), mac.calls)
        assertTrue(!r.interrupted)
    }

    @Test fun unkeyedRequestCutAfterItWentOutIsNotResent() = runBlocking {
        val mac = Mac()
        val backend = SwitchingBackend(mac).apply { cut = { call, _ -> if (call == 1) Cut.Wrote else null } }
        try {
            backend.post("/api/herdr/rpc", JsonValue.of("method" to "tab.create"))
            fail("an unkeyed request cut after it went out answered")
        } catch (e: RelayError.Closed) {
        }
        assertEquals(listOf("tab.create"), mac.calls)
    }

    @Test fun noNewLinkLeavesTheMessageSentNotRefilled() = runBlocking {
        val mac = Mac()
        val backend = SwitchingBackend(mac).apply {
            cut = { call, _ -> if (call == 1) Cut.Wrote else null }
            reconnects = false
        }
        val result = outcome(agents(backend), "ship it")
        assertEquals(listOf("ship it"), mac.prompts)
        assertEquals(HerdrSendOutcome.MaybeSent, result)
        assertNotNull(result.notice)
    }

    @Test fun neverSentGoesBackIntoTheField() = runBlocking {
        val mac = Mac()
        val backend = SwitchingBackend(mac).apply {
            cut = { call, _ -> if (call == 1) Cut.Unwritten else null }
            reconnects = false
        }
        val result = outcome(agents(backend), "ship it")
        assertEquals(emptyList<String>(), mac.prompts)
        assertTrue(result is HerdrSendOutcome.NotSent)
        assertNull(result.notice)
    }

    @Test fun piPasteThenSwitchDoesNotPasteTwice() = runBlocking {
        val mac = Mac().apply { notReady = true }
        val backend = SwitchingBackend(mac).apply { cut = { _, m -> if (m == "pane.send_text") Cut.Wrote else null } }
        val result = outcome(agents(backend), "hello pi")
        assertEquals(1, mac.calls.count { it == "pane.send_text" })
        assertEquals(listOf("<enter>"), mac.prompts)
        assertEquals(HerdrSendOutcome.SentAfterDrop, result)
    }

    @Test fun piPastedButEnterLostIsNotRefilled() = runBlocking {
        val mac = Mac().apply { notReady = true }
        val backend = SwitchingBackend(mac).apply {
            cut = { _, m -> if (m == "pane.send_keys") Cut.Unwritten else null }
            reconnects = false
        }
        assertEquals(HerdrSendOutcome.MaybeSent, outcome(agents(backend), "hello pi"))
    }
}
