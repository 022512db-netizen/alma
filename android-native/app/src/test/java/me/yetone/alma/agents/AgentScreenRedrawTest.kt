package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Reading back with the keyboard up while the agent writes (X: @Orz_C). */
class AgentScreenRedrawTest {
    private fun lines(from: Int, to: Int) = (from until to).joinToString("\n") { "L%05d said something".format(it) }

    /** A bigger read is cut where the one shown ended, so what the agent
     *  wrote between the reads doesn't carry the reader down the page. */
    @Test fun aBiggerReadEndsWhereTheShownOneDid() {
        // 500 lines read; the last 20 were the live screen then.
        val old = lines(1000, 1500)
        // The agent wrote 37 more before the read of 2000.
        val new = lines(-463, 1537)
        val cut = AgentScreenFeed.anchoredRead(old, new, 20)!!
        val got = cut.split("\n")
        assertEquals("as many lines below the reader as before", 2000 - 37, got.size)
        assertEquals("L01499 said something", got.last())
        assertEquals("L-0463 said something", got.first())
    }

    @Test fun nothingWrittenInBetweenKeepsTheRead() {
        val old = lines(1000, 1500)
        val new = lines(0, 1500)
        assertEquals(new, AgentScreenFeed.anchoredRead(old, new, 20))
    }

    /** The agent cleared and drew it all again (agy on a resize): nowhere to
     *  cut, the read goes as it came. */
    @Test fun aRedrawnConversationIsNotCut() {
        val old = lines(1000, 1500)
        val new = (0 until 2000).joinToString("\n") { "other $it" }
        assertNull(AgentScreenFeed.anchoredRead(old, new, 20))
        assertNull("blank lines are no anchor", AgentScreenFeed.anchoredRead("\n\n\n\n\n\n", "\n\n\n\n\n\n\n\nx", 2))
    }

    @Test fun colorDoesNotHideTheAnchor() {
        val old = lines(10, 60).split("\n").joinToString("\n") { "\u001B[32m$it\u001B[0m" }
        val new = lines(0, 70).split("\n").joinToString("\n") { "\u001B[32m$it\u001B[0m" }
        val got = AgentScreenFeed.anchoredRead(old, new, 5)!!.split("\n")
        assertEquals(60, got.size)
        assertTrue(got.last().contains("L00059"))
    }

    /** A push caught between the agent clearing its screen and drawing it
     *  again is held a moment after a resize; an ordinary one isn't. */
    @Test fun aClearedScreenAfterAResizeIsTorn() {
        val full = lines(0, 40)
        assertTrue("blank", AgentScreenFeed.tornRedraw(full, "", 40))
        assertTrue("a footer only", AgentScreenFeed.tornRedraw(full, "\n\n\n╭──╮\n│ > │\n╰──╯", 40))
        assertFalse("the drawn screen", AgentScreenFeed.tornRedraw(full, lines(3, 43), 40))
        assertFalse("half drawn is close enough", AgentScreenFeed.tornRedraw(full, lines(0, 20), 40))
        assertFalse("an empty screen had nothing to lose", AgentScreenFeed.tornRedraw("$ ", "", 40))
        assertTrue("a smaller pane counts its own rows", AgentScreenFeed.tornRedraw(full, lines(0, 3), 12))
        assertFalse("a smaller pane drawn", AgentScreenFeed.tornRedraw(full, lines(0, 12), 12))
    }
}
