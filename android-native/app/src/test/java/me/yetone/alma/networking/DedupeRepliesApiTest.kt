package me.yetone.alma.networking

import kotlinx.coroutines.runBlocking
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DedupeRepliesApiTest {
    private class RecordingBackend(private val replyJson: String) : Backend {
        val calls = mutableListOf<Triple<String, String, String>>()
        override val displayName = "fake"
        override val isEncrypted = true
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            calls.add(Triple(method, path, body?.decodeToString().orEmpty()))
            return HttpResponse(200, emptyMap(), replyJson.toByteArray())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw UnsupportedOperationException()
        override suspend fun socket(path: String): BackendSocket = throw UnsupportedOperationException()
        override suspend fun shutdown() {}
    }

    @Test
    fun dedupeRepliesPostsWholeThreadAndTargetedMessageId() = runBlocking {
        val backend = RecordingBackend("""{"success":true,"data":{"removed":1832,"kept":5}}""")
        val api = AlmaApi(backend)

        val whole = api.dedupeReplies("t1")
        assertEquals(AlmaApi.DedupeRepliesResult(removed = 1832, kept = 5), whole)
        assertEquals("POST", backend.calls[0].first)
        assertEquals("/api/threads/t1/dedupe-replies", backend.calls[0].second)
        assertEquals("{}", backend.calls[0].third)

        val targeted = api.dedupeReplies("t1", messageId = "m-42")
        assertEquals(AlmaApi.DedupeRepliesResult(removed = 1832, kept = 5), targeted)
        assertEquals("POST", backend.calls[1].first)
        assertEquals("/api/threads/t1/dedupe-replies", backend.calls[1].second)
        assertTrue(backend.calls[1].third.contains("\"messageId\":\"m-42\""))
    }
}
