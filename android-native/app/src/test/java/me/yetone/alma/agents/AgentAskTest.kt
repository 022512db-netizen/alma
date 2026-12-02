package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** An agent's AskUserQuestion in its herdr chat shows as Alma's question
 *  card, not a bare "AskUserQuestion ✓" step. Mirrors AgentAskTests.swift. */
class AgentAskTest {
    private val two = """{"questions":[{"question":"Who can submit?","header":"Submit","options":[{"label":"GitHub sign-in"},{"label":"Anyone"}]},{"question":"Public list?","header":"Who sees","options":[{"label":"Public, with evidence"},{"label":"Only me"}]}]}"""

    private fun call(s: String) = HerdrToolCall.from(JsonValue.parse(s)!!)!!

    @Test fun answeredReadsEachAnswer() {
        val result = """Your questions have been answered: \"Who can submit?\"=\"GitHub sign-in\", \"Public list?\"=\"Public, with evidence\". You can now continue with these answers in mind."""
        val part = call("""{"id":"t1","name":"AskUserQuestion","done":true,"input":$two,"result":"$result"}""").askPart!!
        assertEquals("output-available", part.state)
        assertEquals("GitHub sign-in", part.output["answers"]?.get("Who can submit?")?.string)
        assertEquals("Public, with evidence", part.output["answers"]?.get("Public list?")?.string)
    }

    @Test fun answerWithNotesStopsAtNotes() {
        assertEquals(mapOf("Q" to "Red"), askAnswers("Your questions have been answered: \"Q\"=\"Red\" notes: brighter. You can now continue", listOf("Q")))
    }

    @Test fun noResultIsWaitingEvenWhenDone() {
        assertEquals("input-available", call("""{"id":"t1","name":"AskUserQuestion","done":true,"input":$two}""").askPart?.state)
    }

    @Test fun declinedIsSkipped() {
        assertEquals("output-error", call("""{"id":"t1","name":"AskUserQuestion","done":true,"is_error":true,"input":$two,"result":"The user doesn't want to proceed."}""").askPart?.state)
    }

    @Test fun unreadableResultStaysAToolCard() {
        assertNull(call("""{"id":"t1","name":"AskUserQuestion","done":true,"input":$two,"result":"something else"}""").askPart)
    }

    @Test fun askIsNotAStep() {
        val ask = HerdrChatItem.from(JsonValue.parse("""{"id":"i1","kind":"tool","tool":{"id":"t1","name":"AskUserQuestion","input":$two}}""")!!)!!
        val bash = HerdrChatItem.from(JsonValue.parse("""{"id":"i2","kind":"tool","tool":{"id":"t2","name":"Bash","input":{"command":"ls"}}}""")!!)!!
        assertFalse(ask.isStep)
        assertTrue(bash.isStep)
    }
}
