package me.yetone.alma.app

import me.yetone.alma.chat.ChatThread
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Test

/** The thread a bot room's member thinks in ("Room lane · …") showed as the
 *  first chat of the list (yetone, 2026-12-24; postmortem/450). */
class HiddenThreadTest {
    private val lane = """{"teamChannel":true,"botLane":{"botId":"alma","roomThreadId":"r1"}}"""

    private fun thread(id: String, metadata: String = "{}", day: Int = 1) = ChatThread.from(JsonValue.parse(
        """{"id":"$id","title":"Chat","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-0${day}T00:00:00Z","metadata":$metadata}""",
    ))!!

    private fun ids(l: List<ChatThread>) = l.map { it.id }

    @Test fun whatIsHidden() {
        for ((metadata, hidden) in listOf(
            lane to true,
            """{"botLane":{"botId":"alma","roomThreadId":"r1"}}""" to true,
            """{"teamChannel":true}""" to true,
            """{"teamChannel":{"id":"x"}}""" to true,
            """{"teamChannel":false}""" to false,
            """{"teamChannel":null,"botLane":null}""" to false,
            """{"teamChannel":0}""" to false,
            """{"teamChannel":""}""" to false,
            """{"botRoom":true}""" to false,
            "{}" to false,
            "null" to false,
        )) assertEquals(metadata, hidden, thread("t", metadata).isHidden)
    }

    /** thread_created and thread_updated both end in [withThread]. */
    @Test fun anEventNeverListsALane() {
        val list = listOf(thread("chat"))
        for (metadata in listOf(lane, """{"teamChannel":true}""", """{"botLane":{"botId":"alma","roomThreadId":"r1"}}""")) {
            assertSame("the list is not touched: $metadata", list, withThread(list, thread("lane", metadata, day = 5)))
        }
    }

    @Test fun anOrdinaryChatIsStillListed() {
        val one = withThread(emptyList(), thread("a", """{"teamChannel":false}"""))
        val two = withThread(one, thread("b", day = 2))
        assertEquals(listOf("b", "a"), ids(two))
        assertEquals("moved up by its update", listOf("a", "b"), ids(withThread(two, thread("a", day = 3))))
    }

    /** A row that is listed and turns out to be a lane goes. */
    @Test fun anUpdateTakesOutALeakedRow() {
        val list = listOf(thread("lane", day = 5), thread("chat"))
        assertEquals(listOf("chat"), ids(withThread(list, thread("lane", lane, day = 6))))
    }

    /** The server's answer, and the copy on disk from before this: what the
     *  sidebar, its search and New Replies read has no lane. */
    @Test fun aListWithALaneIsShownWithoutIt() {
        assertEquals(listOf("b", "a"), ids(listed(listOf(thread("a"), thread("lane", lane, day = 5), thread("b", day = 2)))))
    }
}
