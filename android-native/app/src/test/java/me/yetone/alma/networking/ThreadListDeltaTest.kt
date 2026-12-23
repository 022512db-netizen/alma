package me.yetone.alma.networking

import kotlinx.coroutines.runBlocking
import me.yetone.alma.chat.ThreadListing
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.random.Random

/**
 * One chat that moved was the whole list again on the next return to the
 * app: 1.2 MB of JSON, read and rebuilt while the person already scrolled
 * (postmortem/419). The server sends the difference from the list the
 * phone holds; what comes out must be the list.
 */
class ThreadListDeltaTest {
    /** server-go/internal/threadshttp/listdelta.go, on a list of rows' text. */
    private class Server : Backend {
        var rows = listOf<String>()
        var restarted = false
        private var version = 0
        private val sent = HashMap<String, List<String>>()
        private var tagOf = emptyList<String>() to ""
        val answers = mutableListOf<String>()
        override val displayName = "fake"
        override val isEncrypted = true

        fun tag(): String {
            if (tagOf.second.isEmpty() || tagOf.first != rows) tagOf = rows to "W/\"${++version}\""
            return tagOf.second
        }

        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            if (path != "/api/threads?fields=list&delta=1") return other(path, headers)
            val held = headers["If-None-Match"]
            val tag = tag()
            if (restarted) sent.clear()
            val base = sent[held]
            sent[tag] = rows
            if (held == tag) return answer("304", 304, tag, "")
            if (base == null) return answer("list", 200, tag, rows.joinToString(",", "[", "]"))
            val gone = mutableListOf<Int>()
            val put = mutableListOf<String>()
            var next = 0
            for ((i, r) in rows.withIndex()) {
                val j = base.indexOf(r)
                if (j >= next) {
                    gone += next until j
                    next = j + 1
                } else put += "[$i,$r]"
            }
            gone += next until base.size
            val q = held!!.replace("\"", "\\\"")
            return answer("delta", 200, tag, """{"delta":1,"base":"$q","count":${rows.size},"gone":$gone,"rows":[${put.joinToString(",")}]}""")
        }

        var models = "[]"
        private fun other(path: String, headers: Map<String, String>): HttpResponse {
            val body = if (path == "/api/models") """{"data":$models}""" else """{"general":{"theme":"$models"}}"""
            val tag = "W/\"${body.hashCode()}\""
            if (headers["If-None-Match"] == tag) return answer("$path 304", 304, tag, "")
            return answer(path, 200, tag, body)
        }

        private fun answer(kind: String, status: Int, tag: String, body: String): HttpResponse {
            answers += kind
            return HttpResponse(status, mapOf("etag" to tag), body.toByteArray())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
            throw UnsupportedOperationException()
        override suspend fun socket(path: String): BackendSocket = throw UnsupportedOperationException()
        override suspend fun shutdown() {}
    }

    private fun row(id: Int, title: String) = """{"id":"t$id","title":"$title","model":null,"updatedAt":"2026-11-22T10:00:00.000Z","createdAt":"2026-11-20T10:00:00.000Z","metadata":{}}"""

    @Test fun theHeldListWithTheDifferenceIsTheList() = runBlocking {
        val server = Server()
        val api = AlmaApi(server)
        val rng = Random(7)
        var n = 60
        server.rows = List(n) { row(it, "Chat") }
        api.threads()
        repeat(200) { round ->
            val rows = server.rows.toMutableList()
            repeat(rng.nextInt(4)) {
                when (rng.nextInt(4)) {
                    0 -> rows.add(rng.nextInt(rows.size + 1), row(n++, "New"))
                    1 -> if (rows.isNotEmpty()) rows.removeAt(rng.nextInt(rows.size))
                    // Changed, and moved to the top as its time did.
                    else -> if (rows.isNotEmpty()) {
                        val id = Regex("t(\\d+)").find(rows.removeAt(rng.nextInt(rows.size)))!!.groupValues[1].toInt()
                        rows.add(if (rng.nextBoolean()) 0 else rng.nextInt(rows.size + 1), row(id, "Round $round"))
                    }
                }
            }
            server.rows = rows
            val got = api.threads()
            val whole = AlmaApi(server).threads()
            assertEquals("round $round", whole, got)
        }
        assertTrue(server.answers.count { it == "delta" } > 100)
        // The first list, and the 200 read whole to compare with.
        assertEquals(201, server.answers.count { it == "list" })
    }

    @Test fun rowsNobodyTouchedAreTheSameObjects() = runBlocking {
        val server = Server()
        val api = AlmaApi(server)
        server.rows = List(5) { row(it, "Chat") }
        val before = api.threads()
        server.rows = listOf(row(3, "Moved")) + server.rows.filterIndexed { i, _ -> i != 3 }
        val after = api.threads()
        assertEquals(listOf("t3", "t0", "t1", "t2", "t4"), after.map { it.id })
        assertSame(before[0], after[1])
        assertSame(before[4], after[4])
        assertSame(after, api.threads())
        assertEquals(listOf("list", "delta", "304"), server.answers)
    }

    @Test fun aServerThatForgotSendsTheWholeList() = runBlocking {
        val server = Server()
        val api = AlmaApi(server)
        server.rows = List(5) { row(it, "Chat") }
        api.threads()
        server.restarted = true
        server.rows = server.rows.drop(1)
        assertEquals(4, api.threads().size)
        assertEquals(listOf("list", "list"), server.answers)
    }

    @Test fun aDifferenceFromAnotherListIsNotApplied() = runBlocking {
        val held = ThreadListing.from(me.yetone.alma.support.JsonValue.parse("[${row(1, "a")},${row(2, "b")}]"), "one")
        fun with(json: String) = held.with(me.yetone.alma.support.JsonValue.parse(json)!!, "two")
        assertEquals(listOf("t2"), with("""{"delta":1,"base":"one","count":1,"gone":[0],"rows":[]}""")!!.threads.map { it.id })
        assertNull(with("""{"delta":1,"base":"other","count":1,"gone":[0],"rows":[]}"""))
        assertNull(with("""{"delta":1,"base":"one","count":2,"gone":[0],"rows":[]}"""))
        assertNull(with("""{"delta":1,"base":"one","count":1,"gone":[7],"rows":[]}"""))
        assertNull(with("""{"delta":1,"base":"one","count":3,"gone":[],"rows":[[9,${row(3, "c")}]]}"""))
        assertNull(with("""{"error":"no"}"""))

        // And the phone then reads the whole list, asking with nothing.
        val server = object : Backend {
            val asked = mutableListOf<String?>()
            override val displayName = "fake"
            override val isEncrypted = true
            override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
                asked += headers["If-None-Match"]
                val json = if (headers.isEmpty()) "[${row(asked.size, "x")}]" else """{"delta":1,"base":"other","count":0,"gone":[],"rows":[]}"""
                return HttpResponse(200, mapOf("ETag" to "e${asked.size}"), json.toByteArray())
            }
            override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> =
                throw UnsupportedOperationException()
            override suspend fun socket(path: String): BackendSocket = throw UnsupportedOperationException()
            override suspend fun shutdown() {}
        }
        val api = AlmaApi(server)
        api.threads()
        assertEquals(listOf("t3"), api.threads().map { it.id })
        assertEquals(listOf(null, "e1", null), server.asked)
        assertEquals("e3", api.listing!!.etag)
    }

    @Test fun modelsAndSettingsThatDidNotChangeAreNotReadAgain() = runBlocking {
        val server = Server()
        val api = AlmaApi(server)
        server.models = """[{"id":"m","providerId":"p"}]"""
        assertEquals(listOf("m"), api.models().map { it.modelId })
        assertSame(api.models(), api.models())
        server.models = """[{"id":"m","providerId":"p"},{"id":"n","providerId":"p"}]"""
        assertEquals(listOf("m", "n"), api.models().map { it.modelId })
        assertEquals(listOf("/api/models", "/api/models 304", "/api/models 304", "/api/models"), server.answers)
        server.answers.clear()
        server.models = "dark"
        assertEquals("dark", api.settings().theme)
        assertEquals("dark", api.settings().theme)
        assertEquals(listOf("/api/settings", "/api/settings 304"), server.answers)
    }
}
