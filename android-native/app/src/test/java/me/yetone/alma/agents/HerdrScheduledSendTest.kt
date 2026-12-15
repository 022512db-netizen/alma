package me.yetone.alma.agents

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import me.yetone.alma.chat.ScheduledSend
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import java.time.Instant

/** A herdr chat's scheduled send: the pane's `scheduled_send`, and the
 *  requests that set (PUT, Send Now = an `at` of now) and cancel (DELETE)
 *  it on /api/herdr/scheduled-send. */
class HerdrScheduledSendTest {
    private class Mac(val status: Int = 200, val answer: JsonValue = JsonValue.of("result" to JsonValue.Null)) : Backend {
        val calls = mutableListOf<Triple<String, String, JsonValue?>>()
        override val displayName = "fake"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            calls += Triple(method, path, body?.let { JsonValue.parse(it) })
            return HttpResponse(status, emptyMap(), answer.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw RelayError.NotConnected()
        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    private fun snap(scheduled: String = "") = HerdrSnapshot.from(
        JsonValue.parse(
            """{"workspaces":[{"workspace_id":"w1","label":"app","tab_count":1}],
            "tabs":[{"tab_id":"t1","workspace_id":"w1","label":"1"}],
            "panes":[{"pane_id":"w1:p 1","workspace_id":"w1","tab_id":"t1"$scheduled}]}""",
        )!!,
    )

    private fun model(mac: Mac, scheduled: String = "") =
        AgentsModel(mac, CoroutineScope(Dispatchers.Unconfined)).apply { devShow(snap(scheduled), live = false) }

    @Test fun decodesThePanesScheduledSend() {
        val pane = snap(""","scheduled_send":{"text":"Continue","at":1765872000000,"created_at":1765868400000}""").panes.single()
        assertEquals(ScheduledSend("Continue", Instant.ofEpochMilli(1765872000000)), pane.scheduledSend)
    }

    @Test fun noneWhenAbsentNullOrBlank() {
        assertNull(snap().panes.single().scheduledSend)
        assertNull(snap(""","scheduled_send":null""").panes.single().scheduledSend)
        assertNull(snap(""","scheduled_send":{"text":"  ","at":1765872000000}""").panes.single().scheduledSend)
        assertNull(snap(""","scheduled_send":{"text":"go"}""").panes.single().scheduledSend)
    }

    @Test fun aDeltaWithoutItClearsIt() {
        val raw = JsonValue.parse(
            """{"panes":[{"pane_id":"p1","scheduled_send":{"text":"go","at":1765872000000,"created_at":1}}]}""",
        )!!
        val delta = JsonValue.parse("""{"type":"snapshot_delta","seq":2,"lists":{"panes":{"upsert":[{"pane_id":"p1"}]}}}""")!!
        val next = HerdrSnapshotDelta.apply(delta, raw)!!
        assertNull(HerdrScheduledSend.from(next["panes"]!!.array!![0]["scheduled_send"]))
    }

    @Test fun putsPaneTextAndAtInMs() = runBlocking {
        val at = Instant.ofEpochMilli(1765872000000)
        val mac = Mac(answer = JsonValue.parse("""{"result":{"text":"Continue","at":1765872000000,"created_at":1}}""")!!)
        val m = model(mac)
        val pane = m.snapshot.panes.single()
        m.setScheduledSend(pane, "Continue", at)
        val (method, path, body) = mac.calls.single()
        assertEquals("PUT", method)
        assertEquals("/api/herdr/scheduled-send", path)
        assertEquals("w1:p 1", body!!["pane_id"]?.string)
        assertEquals("Continue", body["text"]?.string)
        assertEquals(1765872000000.0, body["at"]?.double)
        assertEquals(ScheduledSend("Continue", at), m.snapshot.panes.single().scheduledSend)
    }

    @Test fun cancelDeletesByPaneIdInTheQuery() = runBlocking {
        val mac = Mac(answer = JsonValue.of("cancelled" to true))
        val m = model(mac, ""","scheduled_send":{"text":"go","at":1765872000000}""")
        m.cancelScheduledSend(m.snapshot.panes.single())
        val (method, path, body) = mac.calls.single()
        assertEquals("DELETE", method)
        assertEquals("/api/herdr/scheduled-send?pane_id=w1%3Ap%201", path)
        assertNull(body)
        assertNull(m.snapshot.panes.single().scheduledSend)
    }

    @Test fun aRefusalPutsTheOldOneBack() = runBlocking {
        val mac = Mac(400, JsonValue.parse("""{"error":{"code":"bad_request","message":"text is too long"}}""")!!)
        val m = model(mac, ""","scheduled_send":{"text":"go","at":1765872000000}""")
        try {
            m.setScheduledSend(m.snapshot.panes.single(), "x", Instant.now())
            fail("expected a refusal")
        } catch (e: AgentError) {
            assertEquals("text is too long", e.message)
        }
        assertEquals("go", m.snapshot.panes.single().scheduledSend?.text)
    }

    @Test fun anOldComputerSaysItCantYet() = runBlocking {
        val m = model(Mac(404, JsonValue.of()))
        try {
            m.cancelScheduledSend(m.snapshot.panes.single())
            fail("expected unsupported")
        } catch (e: AgentError) {
            assertEquals("unsupported", e.code)
            assertTrue(e.message.contains("can't schedule sends"))
        }
    }
}
