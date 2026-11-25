package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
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
}
