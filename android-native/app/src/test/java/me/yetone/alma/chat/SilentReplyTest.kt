package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

/** A reply of just "（无输出）" draws nothing, in any conversation; the same
 *  cases as shared/lib/noOutputReply.test.ts, desktop-native and iOS. */
class SilentReplyTest {
    private val cases: JsonValue by lazy {
        val file = generateSequence(File("").absoluteFile) { it.parentFile }
            .map { File(it, "shared/lib/noOutputReply.cases.json") }
            .first { it.exists() }
        JsonValue.parse(file.readText())!!
    }

    @Test
    fun sharedTextCases() {
        val texts = cases["text"]!!.array!!
        assertTrue(texts.size >= 20)
        for (c in texts) {
            val t = c["text"]?.string ?: ""
            assertEquals("whole: $t", c["whole"]?.bool, ChatMessage.isWholeNoOutputSentinel(t))
            assertEquals("prefix: $t", c["prefix"]?.bool, ChatMessage.couldBecomeNoOutputSentinel(t))
            assertEquals("any: $t", c["any"]?.bool, ChatMessage.isNoOutputSentinel(t))
        }
    }

    @Test
    fun sharedMessageCases() {
        val messages = cases["messages"]!!.array!!
        assertTrue(messages.size >= 8)
        for (c in messages) {
            val name = c["name"]?.string ?: "?"
            val json = JsonValue.Obj(
                mapOf(
                    "id" to JsonValue.Str("m"),
                    "threadId" to JsonValue.Str("t"),
                    "createdAt" to JsonValue.Str("2026-11-28T07:00:00.000Z"),
                    "message" to JsonValue.Obj(mapOf("id" to JsonValue.Str("m"), "role" to c["role"]!!, "parts" to c["parts"]!!)),
                    "metadata" to (c["metadata"] ?: JsonValue.Obj(emptyMap())),
                ),
            )
            val m = ChatMessage.from(json)
            assertNotNull(name, m)
            assertEquals(name, c["silent"]?.bool, m!!.isSilentReply)
            assertEquals("$name (streaming)", c["silentStreaming"]?.bool, m.isSilentReply(streaming = true))
        }
    }

    /** The quick look at a reply's first word never says no to words that
     *  may still become the sentinel, at any point of writing them. */
    @Test
    fun quickLookNeverMissesTheSentinel() {
        val texts = cases["text"]!!.array!!.mapNotNull { it["text"]?.string } + listOf(
            "  **(No Output)**", "（ 无输出 ）。", "“nothing to report”", "NOTHING TO REPORT.", "\u3000无内容", "(no output京)",
        )
        for (t in texts) for (n in 0..t.length) {
            val s = t.take(n)
            if (ChatMessage.couldBecomeNoOutputSentinel(s)) assertTrue("quick: $s", ChatMessage.mayBeginNoOutputSentinel(s))
        }
        for (t in listOf("Answer 0. 先说结论", "(see the log)", "**结论**：没有", "nobody knows", "1. first")) {
            assertEquals("quick: $t", false, ChatMessage.mayBeginNoOutputSentinel(t))
        }
    }
}
