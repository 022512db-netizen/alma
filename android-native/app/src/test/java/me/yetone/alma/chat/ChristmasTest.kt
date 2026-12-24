package me.yetone.alma.chat

import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneId
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The Christmas egg: the marker a computer asks the model for is a stocking
 *  and snow on the phone, never words. iOS: ChristmasTests. */
class ChristmasTest {
    private fun message(role: MessageRole, text: String) =
        ChatMessage("m", "t1", role, listOf(Part(index = 0, kind = PartKind.Text, text = text)), MessageMetadata(), Instant.parse("2026-12-24T12:00:00Z"))

    @Test fun theMarkerIsNeverWords() {
        for (m in listOf("<span christmas>", "<span christmas></span>", "<SPAN Christmas/>", "<--Christmas-->", "<!-- christmas -->")) {
            assertEquals(m, "你好呀！", Christmas.words("$m\n\n你好呀！"))
            assertEquals(m, Christmas.Place.Above, Christmas.place("\n$m\n\n你好呀！"))
            assertEquals(m, "你好呀！", Christmas.words("你好呀！\n\n$m"))
            assertEquals(m, Christmas.Place.Below, Christmas.place("你好呀！\n\n$m"))
            assertEquals(m, "", Christmas.words(m))
        }
        for (s in listOf("Merry Christmas!", "a < b", "<span>x</span>", "christmas -->", "", "你好")) {
            assertEquals(s, Christmas.words(s))
            assertNull(s, Christmas.place(s))
        }
    }

    @Test fun aMarkerStillBeingWrittenShowsNothing() {
        for (m in listOf("<span christmas>", "<--Christmas-->")) {
            for (n in 1..m.length) assertEquals("", Christmas.words(m.take(n)) { true })
        }
        assertEquals("<span class", Christmas.words("<span class") { true })
        assertEquals("any other day it is an answer", "<", Christmas.words("<") { false })
    }

    @Test fun christmasIsFromHalfPastSixOnTheEve() {
        fun on(day: Int, h: Int, m: Int, month: Int = 12) = Christmas.isOn(LocalDateTime.of(2026, month, day, h, m))
        assertFalse(on(24, 18, 29))
        assertTrue(on(24, 18, 30))
        assertTrue(on(25, 0, 0))
        assertTrue(on(25, 23, 59))
        assertFalse(on(26, 0, 0))
        assertFalse(on(25, 12, 0, month = 11))
    }

    /** The reader who types the marker sees what they typed; a reply that is
     *  the marker alone is still a reply. */
    @Test fun onlyAReplysMarkerCounts() {
        val mine = message(MessageRole.User, "<span christmas>")
        assertEquals("<span christmas>", mine.plainText)
        assertFalse(Christmas.marked(mine))
        val hers = message(MessageRole.Assistant, "<span christmas>")
        assertEquals("", hers.plainText)
        assertTrue(Christmas.marked(hers))

        val rows = BotIMChat.rows(listOf(mine, hers), ZoneId.of("Asia/Shanghai"))
        assertEquals("<span christmas>", rows[0]?.text)
        assertFalse(rows[0]!!.stocking)
        assertNotNull(rows[1])
        assertTrue(rows[1]!!.stocking)

        val scan = Christmas.Scan()
        assertFalse(scan.finds(listOf(mine)))
        assertTrue(scan.finds(listOf(mine, hers)))
        assertTrue(scan.finds(listOf(mine)))
    }
}
