package me.yetone.alma.threads

import me.yetone.alma.personal.BotProfile
import me.yetone.alma.personal.BotRoom
import me.yetone.alma.support.JsonValue
import me.yetone.alma.threads.BotsSidebar.Group
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Bots and Rooms on top of the chat list: the rules iOS's BotsSidebarTests hold. */
class BotsSidebarTest {
    private fun bot(id: String, enabled: Boolean = true, main: Boolean = false, dm: String? = null): BotProfile =
        BotProfile.from(JsonValue.parse(
            """{"id":"$id","slug":"$id","name":"$id","enabled":$enabled,"isDefault":$main${dm?.let { ",\"dmThreadId\":\"$it\"" } ?: ""}}""",
        )!!)!!

    private fun room(id: String, vararg members: String): BotRoom =
        BotRoom.from(JsonValue.parse(
            """{"threadId":"$id","title":"$id","mode":"group","members":[${members.joinToString(",") { """{"botId":"$it","slug":"$it","name":"$it"}""" }}]}""",
        )!!)!!

    @Test fun listsEnabledBotsWithAlmaFirst() {
        val bots = listOf(bot("writer"), bot("alma", main = true), bot("off", enabled = false), bot("designer"))
        assertEquals(listOf("alma", "writer", "designer"), BotsSidebar.shownBots(bots).map { it.id })
        // Under her own card she isn't a row too.
        assertEquals(listOf("writer", "designer"), BotsSidebar.shownBots(bots, hidingAlma = true).map { it.id })
    }

    /** Never a disabled bot's chat (it has no row) nor Alma's. */
    @Test fun rowsOnTopLeaveTheChatList() {
        val bots = listOf(bot("alma", main = true, dm = "t-alma"), bot("designer", dm = "t-d"), bot("pm"), bot("off", enabled = false, dm = "t-off"))
        assertEquals(setOf("t-d", "r1", "r2"), BotsSidebar.cardThreadIds(bots, listOf(room("r1", "designer", "pm"), room("r2", "pm"))))
    }

    @Test fun showsOnceTheComputerAnswersWithABotOn() {
        val bots = listOf(bot("alma", main = true))
        assertTrue(BotsSidebar.shows(supported = true, loaded = true, bots = bots))
        assertFalse(BotsSidebar.shows(supported = true, loaded = false, bots = bots))
        assertFalse(BotsSidebar.shows(supported = false, loaded = true, bots = bots))
        assertFalse(BotsSidebar.shows(supported = true, loaded = true, bots = listOf(bot("off", enabled = false))))
    }

    @Test fun startsOpenOnlyWithSomethingOfTheUsers() {
        val alma = listOf(bot("alma", main = true))
        assertFalse(BotsSidebar.isOpen(Group.Bots, "", alma, emptyList(), 0))
        assertTrue(BotsSidebar.isOpen(Group.Bots, "", alma, emptyList(), 1))
        assertTrue(BotsSidebar.isOpen(Group.Bots, "", alma + bot("pm"), emptyList(), 0))
        assertTrue(BotsSidebar.isOpen(Group.Rooms, "", alma, listOf(room("r1", "alma")), 0))
    }

    @Test fun keepsEachFoldOnItsOwn() {
        val raw = BotsSidebar.setting(Group.Rooms, false, BotsSidebar.setting(Group.Bots, true, ""))
        assertEquals("bots=1,rooms=0", raw)
        assertFalse(BotsSidebar.isOpen(Group.Rooms, raw, emptyList(), listOf(room("r1", "a")), 0))
        assertEquals("bots=0,rooms=0", BotsSidebar.setting(Group.Bots, false, raw))
        assertEquals(mapOf(Group.Bots to true), BotsSidebar.decode("junk,bots=1,rooms=x,other=0"))
    }
}
