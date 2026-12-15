package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.Instant

/**
 * While a turn runs, the chat shows it as capsules over the composer, as on
 * iOS: Working with the time since you sent, and the subagents still out.
 */
class TurnStatusCapsulesTest {
    private fun tool(i: Int, name: String, state: String?) =
        Part(index = i, kind = PartKind.Tool, toolName = name, toolCallId = "c$i", state = state)

    private fun msg(id: String, role: MessageRole, vararg parts: Part, at: Instant = Instant.EPOCH) =
        ChatMessage(id, "t1", role, parts.toList(), MessageMetadata(JsonValue.Obj(emptyMap())), at)

    private val asked = msg("u1", MessageRole.User, Part(index = 0, kind = PartKind.Text, text = "refactor"), at = Instant.ofEpochSecond(100))

    @Test fun countsTheAgentsStillOut() {
        val reply = msg(
            "a1", MessageRole.Assistant,
            tool(0, "Task", "input-available"),
            tool(1, "Agent", "input-streaming"),
            tool(2, "Task", null),
            tool(3, "Task", "output-available"),
            tool(4, "Task", "output-error"),
            tool(5, "Bash", "input-available"),
        )
        assertEquals(3, runningSubagentCount(listOf(asked, reply), generating = true))
    }

    @Test fun countsBackgroundAndAsyncLaunchedAgentsWhileGenerating() {
        val reply = msg(
            "a1", MessageRole.Assistant,
            Part(index = 0, kind = PartKind.Tool, toolName = "Task", toolCallId = "c0", state = "output-available", output = JsonValue.of("status" to "running", "taskId" to "t1")),
            Part(index = 1, kind = PartKind.Tool, toolName = "Task", toolCallId = "c1", state = "output-available", output = JsonValue.Str("Async agent launched successfully."), raw = JsonValue.of("asyncAgentLaunched" to true)),
            Part(index = 2, kind = PartKind.Tool, toolName = "Task", toolCallId = "c2", state = "output-available", output = JsonValue.of("status" to "completed", "result" to "done")),
        )
        assertEquals(2, runningSubagentCount(listOf(asked, reply), generating = true))
    }

    @Test fun noneOnceTheTurnHasEnded() {
        val reply = msg("a1", MessageRole.Assistant, tool(0, "Task", "input-available"))
        assertEquals(0, runningSubagentCount(listOf(asked, reply), generating = false))
    }

    @Test fun noneBeforeTheReplyStarts() {
        assertEquals(0, runningSubagentCount(listOf(asked), generating = true))
        assertEquals(0, runningSubagentCount(emptyList(), generating = true))
    }

    @Test fun onlyTheRunningReplyCounts() {
        val earlier = msg("a0", MessageRole.Assistant, tool(0, "Task", "input-available"))
        val reply = msg("a1", MessageRole.Assistant, tool(0, "Task", "output-available"))
        assertEquals(0, runningSubagentCount(listOf(earlier, asked, reply), generating = true))
    }

    @Test fun startedAtTheLastMessageYouSent() {
        val first = msg("u0", MessageRole.User, at = Instant.ofEpochSecond(10))
        val reply = msg("a1", MessageRole.Assistant, at = Instant.ofEpochSecond(120))
        assertEquals(Instant.ofEpochSecond(100), turnStartedAt(listOf(first, reply, asked, reply)))
        assertNull(turnStartedAt(listOf(reply)))
    }
}
