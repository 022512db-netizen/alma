package me.yetone.alma.app

import androidx.test.ext.junit.runners.AndroidJUnit4
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** A chat asked for while the finger is still on its row (postmortem/487). */
@RunWith(AndroidJUnit4::class)
class ReadyThreadTest {
    /** A computer with any chat asked of it, each of two messages. */
    private class Mac(private val generating: Boolean = false) : Backend {
        override val displayName = "Mac mini"
        override val isEncrypted = true
        val asked = CopyOnWriteArrayList<String>()

        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val id = Regex("^/api/threads/([^/?]+)(\\?|$)").find(path)?.groupValues?.get(1)
                ?: return HttpResponse(404, mapOf("content-type" to "application/json"), """{"error":"Route not found"}""".toByteArray())
            asked += id
            fun message(n: Int, role: String, text: String) = JsonValue.of(
                "id" to "$id-$n", "threadId" to id, "timestamp" to "2026-12-25T00:00:0$n.000Z",
                "message" to JsonValue.of("role" to role, "parts" to JsonValue.Arr(listOf(JsonValue.of("type" to "text", "text" to text)))),
            )
            return HttpResponse(200, mapOf("content-type" to "application/json"), JsonValue.of(
                "id" to id, "title" to "A chat", "createdAt" to "2026-12-25T00:00:00.000Z", "updatedAt" to "2026-12-25T00:00:00.000Z",
                "isGenerating" to generating,
                "messages" to JsonValue.Arr(listOf(message(1, "user", "Hello"), message(2, "assistant", "Hello to you."))),
            ).encoded())
        }

        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket = throw IllegalStateException("offline")
        override suspend fun shutdown() {}
    }

    private fun onMain(mac: Mac = Mac(), body: suspend (AppModel, Mac) -> Unit) = runBlocking(Dispatchers.Main) {
        val app = AppModel()
        app.useBackendForTesting(mac)
        body(app, mac)
    }

    private suspend fun until(what: String, met: () -> Boolean) {
        repeat(200) { if (met()) return; delay(10) }
        assertTrue(what, met())
    }

    @Test
    fun theComputerIsAskedOnceAndThePageKeepsWhatCame() = onMain { app, mac ->
        app.ready("t1")
        until("asked and answered before the page") { app.openThreadModel("t1")?.loaded == true }
        val page = app.threadModel("t1")
        assertEquals(2, page.messages.size)
        app.holdThreadModel(page)
        delay(2_300)
        assertSame("the page has it past the wait", page, app.openThreadModel("t1"))
        assertEquals(listOf("t1"), mac.asked.toList())
        // One hold, the page's: it goes with the page, and stays warm as any loaded chat.
        app.dropThreadModel(page)
        assertSame(page, app.openThreadModel("t1"))
        for (id in listOf("t2", "t3")) app.threadModel(id).let { m -> app.holdThreadModel(m); until(id) { m.loaded }; app.dropThreadModel(m) }
        assertNull("the oldest warm one went", app.openThreadModel("t1"))
    }

    @Test
    fun aChatNotOpenedIsLetGoOf() = onMain(Mac(generating = true)) { app, _ ->
        app.ready("t1")
        until("loaded") { app.openThreadModel("t1")?.loaded == true }
        delay(2_300)
        assertNull("also with a reply under way in it", app.openThreadModel("t1"))
    }

    @Test
    fun onlyTheLastRowTouchedIsKept() = onMain { app, _ ->
        app.ready("t1")
        app.ready("t2")
        assertNull(app.openThreadModel("t1"))
        assertNotNull(app.openThreadModel("t2"))
    }

    @Test
    fun anOpenChatAndADraftAreLeftAlone() = onMain { app, mac ->
        val open = app.threadModel("t1")
        app.holdThreadModel(open)
        until("loaded") { open.loaded }
        app.ready("t1")
        app.ready("draft-1")
        delay(2_300)
        assertSame(open, app.openThreadModel("t1"))
        assertNull(app.openThreadModel("draft-1"))
        assertEquals(listOf("t1"), mac.asked.toList())
    }
}
