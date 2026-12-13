package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.*
import org.junit.Test

/** Background agents ask in turn the same question with the same choices,
 *  each about its own command: the next in line is another ask, the same one
 *  read again (or aligned with its call) is not. iOS's testQueuedAsksAreTold. */
class PendingPromptQueueTest {
    private fun screen(command: String) = listOf(
        "─".repeat(72),
        " Bash command · from the general-purpose agent",
        "╌".repeat(72),
        " │ $command",
        "╌".repeat(72),
        "",
        " Do you want to proceed?",
        " ❯ 1. Yes",
        "   2. No",
        "",
        " Esc to cancel · Tab to amend",
    ).joinToString("\n")

    @Test fun queuedAsksAreTold() {
        val a = PendingPrompt.parse(screen("mkdir -p ~/scratch/check-1 && ls ~/scratch/check-1"))!!
        val again = PendingPrompt.parse(screen("mkdir -p ~/scratch/check-1 && ls ~/scratch/check-1"))!!
        val b = PendingPrompt.parse(screen("mkdir -p ~/scratch/check-1 && ls ~/scratch/check-1/old"))!!
        assertTrue(a.isSameQuestion(b))
        assertFalse(a.isSameAsk(b))
        assertTrue(a.isSameAsk(again))
        val call = HerdrToolCall.from(JsonValue.parse("""
            {"id":"t1","name":"Bash","input":{"command":"mkdir -p ~/scratch/check-1 && ls ~/scratch/check-1 && echo ready","description":"Prepare check dir 1"}}
        """)!!)!!
        val aligned = a.aligned(listOf(call))
        assertTrue(aligned.context?.fromCall == true)
        assertTrue(aligned.isSameAsk(again))
        assertFalse(aligned.isSameAsk(b))
    }
}
