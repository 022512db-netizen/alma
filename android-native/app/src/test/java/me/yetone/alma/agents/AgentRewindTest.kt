package me.yetone.alma.agents

import kotlinx.coroutines.runBlocking
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.networking.Idempotency
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.SocketTimeoutException
import java.time.Instant

/** Rewind (AgentRewind.kt): the computer's answers, read as the desktop's
 *  herdr/rewind.go reads them. */
class AgentRewindTest {
    @Test fun parsesPointsOldestFirst() {
        val json = JsonValue.parse(
            """
            {"supported":true,"conversation":true,"code":true,"agent":"claude","points":[
              {"id":"u1","text":"first","time":"2026-11-30T08:00:00.000Z","code":true,"modes":["both","conversation","code"]},
              {"id":"u2","text":"second","modes":[]},
              {"text":"no id","modes":["both"]}
            ]}
            """.trimIndent()
        )
        val info = HerdrRewind.parseInfo(json)
        assertTrue(info.supported)
        assertNull(info.reason)
        assertEquals(listOf("u1", "u2"), info.points.map { it.id })
        assertEquals(Instant.parse("2026-11-30T08:00:00Z"), info.points[0].time)
        assertEquals(listOf("both", "conversation", "code"), info.points[0].modes)
        assertTrue(info.points[0].code)
        assertNull(info.points[1].time)
        assertTrue(info.points[1].modes.isEmpty())
    }

    @Test fun parsesWhyNot() {
        val info = HerdrRewind.parseInfo(JsonValue.parse("""{"supported":false,"reason":"remote","points":[]}"""))
        assertFalse(info.supported)
        assertEquals("Chats on another computer can't be rewound yet.", HerdrRewind.reasonText(info.reason))
        assertEquals("This chat's agent isn't running any more.", HerdrRewind.reasonText("pane_not_found"))
        assertEquals("This chat has nothing to rewind to yet.", HerdrRewind.reasonText("transcript_not_found"))
        assertEquals("This chat has nothing to rewind to yet.", HerdrRewind.reasonText(null))
    }

    @Test fun parsesChangesAndTheirLine() {
        val c = HerdrRewind.parseChanges(JsonValue.parse("""{"files":5,"insertions":12,"deletions":3,"paths":["a.go","b.go"]}"""))!!
        assertEquals(HerdrRewindChanges(5, 12, 3, listOf("a.go", "b.go")), c)
        assertEquals("5 files go back (+12 −3): a.go, b.go +3", HerdrRewind.changesLine(c))
        assertEquals("1 files go back (+1 −0): x", HerdrRewind.changesLine(HerdrRewindChanges(1, 1, 0, listOf("x"))))
        assertEquals("The code hasn't changed since then.", HerdrRewind.changesLine(HerdrRewindChanges(0, 0, 0, emptyList())))
        assertNull(HerdrRewind.parseChanges(JsonValue.parse("null")))
        assertNull(HerdrRewind.parseChanges(null))
    }

    @Test fun errorsAsSentences() {
        assertEquals("The agent is working. Stop it, then rewind.", HerdrRewind.errorMessage("agent_busy", "busy"))
        assertEquals("There's no snapshot of the code from then.", HerdrRewind.errorMessage("no_checkpoint", ""))
        assertEquals("That message isn't in the chat any more.", HerdrRewind.errorMessage("message_not_found", ""))
        assertEquals("This agent's chats can't be rewound.", HerdrRewind.errorMessage("unsupported_agent", "x"))
        assertEquals("Sessions from gemini can't be cut.", HerdrRewind.errorMessage("unsupported", "sessions from gemini can't be cut"))
        assertEquals("This chat can't be rewound.", HerdrRewind.errorMessage("unsupported", ""))
        assertEquals("Couldn't reach the agent's terminal.", HerdrRewind.errorMessage("herdr_unavailable", ""))
        assertEquals("Disk full", HerdrRewind.errorMessage("internal", "disk full"))
        assertEquals("Couldn't rewind.", HerdrRewind.errorMessage("", ""))
    }

    @Test fun resultsAndFailures() {
        val ok = HerdrRewind.parseResult(200, JsonValue.parse("""{"ok":true,"text":"try again","conversation":true,"code":true,"files":2,"session_id":"s2"}"""))
        assertEquals(HerdrRewindResult("try again", 2, "s2"), ok.getOrThrow())
        val busy = HerdrRewind.parseResult(200, JsonValue.parse("""{"error":{"code":"agent_busy","message":"agent is working"}}"""))
        assertEquals("The agent is working. Stop it, then rewind.", busy.exceptionOrNull()?.message)
        val gone = HerdrRewind.parseResult(502, JsonValue.parse("""{"error":{"code":"herdr_unavailable","message":"x"}}"""))
        assertEquals("Couldn't reach the agent's terminal.", gone.exceptionOrNull()?.message)
        assertEquals(HerdrRewind.TOO_OLD, HerdrRewind.parseResult(404, null).exceptionOrNull()?.message)
        assertEquals("The computer answered with HTTP 500.", HerdrRewind.parseResult(500, JsonValue.parse("{}")).exceptionOrNull()?.message)
    }

    @Test fun doneWordsAndModes() {
        assertEquals("The code is back as it was. 3 files changed.", HerdrRewind.doneText(HerdrRewind.CODE, 3))
        assertEquals("Rewound the conversation. Your message is back in the box.", HerdrRewind.doneText(HerdrRewind.CONVERSATION, null))
        assertEquals("Rewound the conversation and the code. Your message is back in the box.", HerdrRewind.doneText(HerdrRewind.BOTH, 1))
        assertEquals("Restore code and conversation", HerdrRewind.modeLabel("both"))
        assertEquals("Restore conversation", HerdrRewind.modeLabel("conversation"))
        assertEquals("Restore code", HerdrRewind.modeLabel("code"))
    }

    @Test fun whoseChatsRewind() {
        fun pane(agent: String?, sessionAgent: String? = null) = HerdrPane(id = "p", workspaceID = "w", tabID = "t", cwd = null, agent = agent, title = null, agentStatus = AgentStatus.Unknown, sessionAgent = sessionAgent, sessionKind = null)
        assertTrue(HerdrRewind.rewindable(pane("claude")))
        assertTrue(HerdrRewind.rewindable(pane("agy")))
        assertTrue(HerdrRewind.rewindable(pane("omp", "pi")))
        assertTrue(HerdrRewind.rewindable(pane("shell", "codex")))
        assertFalse(HerdrRewind.rewindable(pane("gemini")))
        assertFalse(HerdrRewind.rewindable(pane(null)))
    }

    @Test fun theCommand() {
        assertTrue(HerdrRewind.isCommand(" /rewind \n"))
        assertFalse(HerdrRewind.isCommand("/rewind now"))
        val list = HerdrRewind.withCommand(listOf(AgentCommand("rewind", "the agent's own"), AgentCommand("compact", "")))
        assertEquals(listOf("compact", "rewind"), list.map { it.name })
        assertEquals(HerdrRewind.command, list.last())
    }

    @Test fun summaryIsTheFirstLineTyped() {
        assertEquals("fix the build", HerdrRewind.summary("\nfix the build\nand the tests"))
        assertEquals("do the card", HerdrRewind.summary("do the card" + BoardContext.MARKER + "\nboard stuff"))
    }

    /** A rewind outlasts a request: asked again with the same key until it answers. */
    @Test fun retriesWithTheSameKeyOnATimeout() = runBlocking {
        val keys = ArrayList<String?>()
        val backend = FakeBackend { headers, body ->
            keys += headers[Idempotency.HEADER]
            assertEquals("u1", JsonValue.parse(body!!)?.get("message_id")?.string)
            if (keys.size < 3) throw SocketTimeoutException("timeout")
            answer(200, """{"ok":true,"text":"again","conversation":true,"code":false}""")
        }
        val done = backend.rewind("p1", "u1", HerdrRewind.CONVERSATION, backoffMs = 1)
        assertEquals("again", done.text)
        assertEquals(3, keys.size)
        assertTrue(keys.all { it != null && it == keys[0] })
    }

    @Test fun doesNotRetryAnAnswer() = runBlocking {
        var calls = 0
        val backend = FakeBackend { _, _ ->
            calls += 1
            answer(200, """{"error":{"code":"no_checkpoint","message":"none"}}""")
        }
        val e = runCatching { backend.rewind("p1", "u1", HerdrRewind.CODE, backoffMs = 1) }.exceptionOrNull()
        assertEquals("There's no snapshot of the code from then.", e?.message)
        assertEquals(1, calls)
    }

    @Test fun givesUpOnceOutOfPatience() = runBlocking {
        val backend = FakeBackend { _, _ -> throw SocketTimeoutException("timeout") }
        val e = runCatching { backend.rewind("p1", "u1", HerdrRewind.BOTH, patienceMs = 0) }.exceptionOrNull()
        assertEquals(HerdrRewind.LOST, e?.message)
    }

    private fun answer(status: Int, json: String) = HttpResponse(status, emptyMap(), json.toByteArray())

    /** Answers POSTs with [post]; nothing else is asked. */
    private class FakeBackend(val post: suspend (Map<String, String>, ByteArray?) -> HttpResponse) : Backend {
        override val displayName = "fake"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            assertEquals("POST", method)
            assertEquals("/api/herdr/rewind", path)
            return post(headers, body)
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> = error("unused")
        override suspend fun socket(path: String): BackendSocket = error("unused")
        override suspend fun shutdown() {}
    }
}
