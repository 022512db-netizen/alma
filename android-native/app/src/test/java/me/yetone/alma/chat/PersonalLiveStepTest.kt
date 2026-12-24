package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.Instant

/**
 * Alma's own conversation keeps her work out of view; while a turn runs,
 * one line says what she is on now (`personalLiveStep`).
 */
class PersonalLiveStepTest {
    private fun text(i: Int, t: String) = Part(index = i, kind = PartKind.Text, text = t)
    private fun reasoning(i: Int) = Part(index = i, kind = PartKind.Reasoning, text = "hm", state = "streaming")
    private fun tool(i: Int, name: String, state: String? = "input-available") =
        Part(index = i, kind = PartKind.Tool, toolName = name, toolCallId = "c$i", state = state)

    @Test fun nothingYetIsThinking() {
        assertEquals(personalThinkingStep, personalLiveStep(emptyList()))
    }

    @Test fun thinking() {
        val r = reasoning(0)
        assertEquals(r, personalLiveStep(listOf(r)))
    }

    @Test fun theToolUnderWayAfterHerWords() {
        val t = tool(2, "Task")
        assertEquals(t, personalLiveStep(listOf(reasoning(0), text(1, "我去派个任务"), t)))
    }

    @Test fun aFinishedToolStaysUntilTheNextStep() {
        val t = tool(1, "Bash", "output-available")
        assertEquals(t, personalLiveStep(listOf(text(0, "看看"), t, Part(index = 2, kind = PartKind.StepStart))))
    }

    // Her words come once she has finished them: until then the dots stay,
    // or the chat stands empty before the bubble (Discord: fan).
    @Test fun theDotsStayWhileSheWrites() {
        assertEquals(personalThinkingStep, personalLiveStep(listOf(tool(0, "Bash", "output-available"), text(1, "好了"))))
        assertEquals(personalThinkingStep, personalLiveStep(listOf(tool(0, "AttemptCompletion"))))
    }

    @Test fun noneForWhatShowsAsItsOwnCard() {
        assertNull(personalLiveStep(listOf(tool(0, "AskUserQuestion"))))
        assertNull(personalLiveStep(listOf(tool(0, "Bash", "approval-requested"))))
    }

    // The foot of the conversation (`personalTailStep`), whichever message is last.

    private fun msg(id: String, role: MessageRole, vararg parts: Part, meta: Map<String, JsonValue> = emptyMap()) =
        ChatMessage(id, "t1", role, parts.toList(), MessageMetadata(JsonValue.Obj(meta)), Instant.EPOCH)
    private fun voice(id: String) = msg(id, MessageRole.User, text(0, "语音"))

    @Test fun herReplyLastShowsItsStep() {
        val t = tool(1, "Task")
        assertEquals(t, personalTailStep(listOf(voice("u1"), msg("a1", MessageRole.Assistant, text(0, "我去派"), t)), generating = true))
    }

    @Test fun nothingOnceTheTurnIsOver() {
        assertNull(personalTailStep(listOf(voice("u1"), msg("a1", MessageRole.Assistant, tool(0, "Task"))), generating = false))
    }

    @Test fun theDotsStayWhileHerLastReplyIsBeingWritten() {
        assertEquals(personalThinkingStep, personalTailStep(listOf(voice("u1"), msg("a1", MessageRole.Assistant, text(0, "好"))), generating = true))
    }

    @Test fun aSecondMessageWhileSheWorksKeepsTheToolShowing() {
        // The report: two voice messages, the second sent while the first runs.
        val t = tool(1, "Task")
        val list = listOf(voice("u1"), msg("a1", MessageRole.Assistant, text(0, "我去派"), t), voice("u2"))
        assertEquals(t, personalTailStep(list, generating = true))
    }

    @Test fun aSecondMessageWhileSheThinksKeepsThinking() {
        val r = reasoning(0)
        assertEquals(r, personalTailStep(listOf(voice("u1"), msg("a1", MessageRole.Assistant, r), voice("u2")), generating = true))
    }

    @Test fun twoMessagesBeforeAnyReplyShowThinking() {
        assertEquals(personalThinkingStep, personalTailStep(listOf(voice("u1"), voice("u2")), generating = true))
        assertEquals(personalThinkingStep, personalTailStep(listOf(voice("u1")), generating = true))
    }

    @Test fun aQueuedMessageAfterHerWordsShowsThinking() {
        // Her first answer is written; the second message waits its turn.
        val list = listOf(voice("u1"), msg("a1", MessageRole.Assistant, text(0, "好了")), voice("u2"))
        assertEquals(personalThinkingStep, personalTailStep(list, generating = true))
    }

    @Test fun aNoticePostedWholeIsNotHerTurn() {
        // A side reply the Mac posts while she is busy lands last; the step
        // stays the running reply's.
        val t = tool(0, "Bash")
        val notice = msg("n1", MessageRole.Assistant, text(0, "收到"), meta = mapOf("personal" to JsonValue.Obj(mapOf("type" to JsonValue.Str("ack")))))
        assertEquals(t, personalTailStep(listOf(voice("u1"), msg("a1", MessageRole.Assistant, t), voice("u2"), notice), generating = true))
    }
}
