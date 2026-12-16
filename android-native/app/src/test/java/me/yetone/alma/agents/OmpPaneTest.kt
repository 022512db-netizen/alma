package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** omp (oh-my-pi) is in the new-tab menu and opens on its chat: the computer
 *  gives its session out as pi's, restarts it with `omp --resume`, and still
 *  calls it omp — as on iOS. */
class OmpPaneTest {
    private fun pane(extra: String) =
        HerdrPane.from(JsonValue.parse("""{"pane_id":"w1:p1","workspace_id":"w1","tab_id":"w1:t1"$extra}""")!!)!!

    @Test fun ompOpensAsAChat() {
        assertTrue(AgentKind.Omp in AgentKind.entries)
        assertEquals(AgentKind.Omp, AgentKind.of("omp"))
        assertEquals("omp", AgentKind.Omp.title)
        assertTrue(pane(""","agent":"omp"""").opensInChat)
        val named = pane(""","agent":"omp","agent_session":{"agent":"pi","kind":"path","value":"/Users/u/.omp/agent/sessions/x.jsonl"},"terminal_title_stripped":"π - alma"""")
        assertTrue(named.hasChat)
        assertTrue(named.canRestart)
        assertEquals("omp", named.agentName)
        assertTrue(named.commandShowsOnScreen("/model"))
        assertTrue(named.titleIsAgentName)
        assertEquals(null, named.topicTitle)
    }

    /** pi's `/skill:<name>` and `/model` stay in the chat: the skill is the
     *  user's message in the session, and /model's list shows as a question
     *  in the chat. Sent from the chat, they flipped to the terminal
     *  (X: @Oxidane1). */
    @Test fun piSkillAndModelStayInChat() {
        val pi = pane(""","agent":"pi","agent_session":{"agent":"pi","kind":"path","value":"/Users/u/.pi/agent/sessions/x.jsonl"}""")
        for (m in listOf("/skill:review the last commit", " /skill:review", "/model", "/model openai/gpt-5.2")) {
            assertTrue(m, pi.commandShowsOnScreen(m))
            assertFalse(m, pi.commandOpensScreen(m))
        }
        for (m in listOf("/tree", "/settings", "/resume", "/skill:", "/modelx")) assertTrue(m, pi.commandOpensScreen(m))
        assertFalse(pi.commandOpensScreen("fix /skill:review"))
        val omp = pane(""","agent":"omp","agent_session":{"agent":"pi","kind":"path","value":"/Users/u/.omp/agent/sessions/x.jsonl"}""")
        assertFalse(omp.commandOpensScreen("/skill:review"))
        assertTrue(omp.commandOpensScreen("/model"))
        // omp's /switch is its pi /model: the sheet shows in the chat (X: @Orz_C).
        for (m in listOf("/switch", " /switch", "/switch opus", "/switch @smol")) assertFalse(m, omp.commandOpensScreen(m))
        assertTrue(omp.commandOpensScreen("/switchx"))
        assertTrue(pi.commandOpensScreen("/switch"))
        assertEquals("[model]", AgentCommand.builtIn("omp").first { it.name == "switch" }.hint)
        assertTrue(pane(""","agent":"codex"""").commandOpensScreen("/model"))
    }

    @Test fun ompStatusLineParsing() {
        val working = """
              ⎋ Inspect CreateTweet Relay mutation                                   🐦 TWEETS: Monitor
              └─ ⟳ Send replies ▸ [2/18]                                             3m18s
             ⠇ 8h > ◕ Gemini 4 Neon > 📁 ~/magpie > 16%
            ╰─
        """.trimIndent()
        assertEquals(AgentStatusLine("Inspect CreateTweet Relay mutation", null, true), AgentStatusLine.parse(working))
        val linuxWorking = "  Esc Reading agy-tui/index.mjs lines 1-80                 💳 PLAN\n ⠦ 8h > ◕ Gemini 4 Neon\n╰─"
        assertEquals(AgentStatusLine("Reading agy-tui/index.mjs lines 1-80", null, true), AgentStatusLine.parse(linuxWorking))
        val compacting = " ⠋ Compacting context… (Esc to cancel)\n ⠦ 8h > ◕ Gemini 4 Neon\n╰─"
        assertEquals(AgentStatusLine("Compacting context…", null, true), AgentStatusLine.parse(compacting))
        assertEquals(null, AgentStatusLine.parse("  Esc to cancel\n ⠦ 8h > ◕ Gemini 4 Neon\n╰─"))
        val idle = "                                           💬 DISC: Redesign side-panel\n π > ◕ Gemini 4 Neon > 📁 ~/alma > 27%\n╰─"
        assertEquals(null, AgentStatusLine.parse(idle))
    }
}
