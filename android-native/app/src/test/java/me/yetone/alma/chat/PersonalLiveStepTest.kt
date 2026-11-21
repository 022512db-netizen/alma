package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/**
 * Alma's own conversation keeps her work out of view; while a turn runs,
 * one line says what she is on now (`personalLiveStep`).
 */
class PersonalLiveStepTest {
    private fun text(i: Int, t: String) = Part(index = i, kind = PartKind.Text, text = t)
    private fun reasoning(i: Int) = Part(index = i, kind = PartKind.Reasoning, text = "hm", state = "streaming")
    private fun tool(i: Int, name: String, state: String? = "input-available") =
        Part(index = i, kind = PartKind.Tool, toolName = name, toolCallId = "c$i", state = state)

    @Test fun nothingYet() {
        assertNull(personalLiveStep(emptyList()))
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

    @Test fun noneWhileSheWrites() {
        assertNull(personalLiveStep(listOf(tool(0, "Bash", "output-available"), text(1, "好了"))))
    }

    @Test fun noneForWhatShowsAsItsOwnCard() {
        assertNull(personalLiveStep(listOf(tool(0, "AskUserQuestion"))))
        assertNull(personalLiveStep(listOf(tool(0, "Bash", "approval-requested"))))
        assertNull(personalLiveStep(listOf(tool(0, "AttemptCompletion"))))
    }
}
