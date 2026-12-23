package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Test

/** The rail lists every message of the session, from the computer's list,
 *  with what's loaded and not listed yet in its place. */
class AgentRailTest {
    private fun user(id: String, queued: Boolean = false) =
        HerdrChatItem(id, HerdrChatItem.Kind.User, "say $id", emptyList(), null, queued)
    private fun reply(id: String) =
        HerdrChatItem(id, HerdrChatItem.Kind.Assistant, "re $id", emptyList(), null, false)
    private fun turns(vararg ids: String) = ids.map { HerdrChatTurn(it, "say $it") }
    private fun ids(t: List<HerdrChatTurn>?, items: List<HerdrChatItem>, sending: List<HerdrChatItem> = emptyList()) =
        AgentRail.marks(t, items, sending).map { it.id }

    @Test fun theWholeSessionNotJustThePage() {
        // The page holds u4 and u5; the computer lists all five.
        val page = listOf(user("u4"), reply("a4"), user("u5"), reply("a5"))
        assertEquals(listOf("u1", "u2", "u3", "u4", "u5"), ids(turns("u1", "u2", "u3", "u4", "u5"), page))
    }

    @Test fun queuedMessagesAreMarks() {
        val page = listOf(user("u1"), reply("a1"), user("q1", queued = true))
        assertEquals(listOf("u1", "q1"), ids(turns("u1", "q1"), page))
        assertEquals(listOf("u1", "q1"), ids(null, page))
    }

    @Test fun unlistedGoAfterTheNearestListedBeforeThem() {
        // u6 came after the list was read; s1 is still being sent.
        val page = listOf(user("u4"), reply("a4"), user("u5"), user("u6"))
        assertEquals(
            listOf("u1", "u4", "u5", "u6", "s1"),
            ids(turns("u1", "u4", "u5"), page, listOf(user("s1"))),
        )
        // In the middle: right after the one before it, not at the end.
        assertEquals(listOf("u1", "u4", "x", "u5"), ids(turns("u1", "u4", "u5"), listOf(user("u4"), user("x"), user("u5"))))
    }

    @Test fun unlistedBeforeAnyListedGoBeforeTheNext() {
        assertEquals(listOf("u1", "x", "u4"), ids(turns("u1", "u4"), listOf(user("x"), user("u4"))))
    }

    @Test fun aListThatMatchesNothingLoadedIsLeftOut() {
        // Another session's list, or ids that don't match: loaded only.
        assertEquals(listOf("u4", "s1"), ids(turns("o1", "o2"), listOf(user("u4")), listOf(user("s1"))))
        // Nothing failed: no list, loaded only.
        assertEquals(listOf("u4"), ids(null, listOf(user("u4"), reply("a4"))))
    }

    @Test fun aPageWithNoMessageKeepsTheList() {
        // Only the agent's steps on the page, and a message being sent.
        assertEquals(listOf("u1", "u2", "s1"), ids(turns("u1", "u2"), listOf(reply("a2")), listOf(user("s1"))))
    }

    @Test fun eachOnce() {
        val page = listOf(user("u2"))
        assertEquals(listOf("u1", "u2"), ids(turns("u1", "u2", "u2"), page, listOf(user("u2"))))
    }

    /** A message's row is its own group's, or its place among those being
     *  sent, one further down under "Load earlier messages". */
    @Test fun aMessagesRowIsWhereTheListPutsIt() {
        val step = HerdrChatItem("t1", HerdrChatItem.Kind.Thinking, "hm", emptyList(), null, false)
        val groups = AgentChatGroup.grouping(listOf(user("u1"), step, reply("a1"), user("u2"), reply("a2")))
        val sending = listOf(user("s1"), user("u2"))
        val rows = AgentRail.rows(groups, sending, hasOlder = false)
        assertEquals(listOf(0, 1, 2, 3, 4), listOf("u1", "t1", "a1", "u2", "a2").map { rows[it] })
        assertEquals(5, rows["s1"])
        assertEquals(null, rows["u0"])
        assertEquals(listOf(1, 4, 6), listOf("u1", "u2", "s1").map { AgentRail.rows(groups, sending, hasOlder = true)[it] })
    }
}
