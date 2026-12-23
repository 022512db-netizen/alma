package me.yetone.alma.networking

import kotlinx.coroutines.runBlocking
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * tangcuyu (Discord): a remote chat on a poor network took 30–60 s to come
 * up to date. The thread list carried every chat's active path (270 KB
 * through the relay on a long history, 70 KB without), was read again in
 * full whenever any chat changed, and the chat being opened waited behind
 * it. The list is asked for the way the desktop sidebar asks for it.
 */
class ThreadListFieldsTest {
    private class ListBackend : Backend {
        val paths = mutableListOf<String>()
        override val displayName = "fake"
        override val isEncrypted = true
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            paths.add("$method $path")
            val json = """[{"id":"t1","title":"One","model":"p:m","isGenerating":false,"createdAt":"2026-11-20T10:00:00.000Z",""" +
                """"updatedAt":"2026-11-22T10:00:00.000Z","metadata":{}}]"""
            return HttpResponse(200, mapOf("ETag" to "W/\"1\""), json.toByteArray())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw UnsupportedOperationException()
        override suspend fun socket(path: String): BackendSocket = throw UnsupportedOperationException()
        override suspend fun shutdown() {}
    }

    @Test fun theListLeavesOutEachChatsPath() = runBlocking {
        val backend = ListBackend()
        val threads = AlmaApi(backend).threads()
        assertEquals(listOf("t1"), threads.map { it.id })
        assertEquals(emptyList<String>(), threads[0].activePath)
        assertEquals(listOf("GET /api/threads?fields=list&delta=1"), backend.paths)
    }
}
