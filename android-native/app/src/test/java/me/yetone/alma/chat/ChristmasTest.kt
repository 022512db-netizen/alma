package me.yetone.alma.chat

import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneId
import me.yetone.alma.agents.HerdrChatItem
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

    private fun item(id: String, kind: HerdrChatItem.Kind, text: String?) = HerdrChatItem(id, kind, text, emptyList(), null, false)
    private fun user(id: String, text: String) = item(id, HerdrChatItem.Kind.User, text)
    private fun agent(id: String, text: String) = item(id, HerdrChatItem.Kind.Assistant, text)

    /** The desktop's table (hdc_xmas_test.go): the stocking hangs under the
     *  first reply from the greeting on. */
    @Test fun aGreetingInAHerdrChat() {
        fun find(vararg items: HerdrChatItem) = Christmas.GreetingScan().find(items.toList())
        val none = Christmas.Greeting()
        assertEquals("none", none, find(user("1", "Hi"), agent("2", "Hello")))
        assertEquals("the person", Christmas.Greeting(true, "2"), find(agent("0", "Hi"), user("1", "Merry Christmas!"), agent("2", "And to you")))
        assertEquals("the agent", Christmas.Greeting(true, "2"), find(user("1", "Hi"), agent("2", "Hello — and merry  xmas 🎄"), agent("3", "More")))
        assertEquals("chinese", Christmas.Greeting(true, "3"), find(user("1", "圣诞快乐"), item("2", HerdrChatItem.Kind.Tool, null), agent("3", "圣诞快乐！")))
        assertEquals("among chinese words", Christmas.Greeting(true), find(user("1", "祝你Merry Christmas呀")))
        assertEquals("japanese, no reply yet", Christmas.Greeting(true), find(user("1", "メリークリスマス")))
        assertEquals("a blank reply", Christmas.Greeting(true, "3"), find(user("1", "圣诞快乐"), agent("2", " \n"), agent("3", "同乐")))
        assertEquals("not a greeting", none, find(user("1", "summerry christmasy"), agent("2", "What?")))
        assertEquals("only thought", none, find(user("1", "Hi"), item("2", HerdrChatItem.Kind.Thinking, "merry christmas"), agent("3", "Hello")))
    }

    /** Sent from the phone, it snows before the computer has the words; a
     *  reply that grows into a greeting counts. */
    @Test fun theHerdrScanKeepsUp() {
        val scan = Christmas.GreetingScan()
        val hi = listOf(user("1", "Hi"))
        assertEquals(Christmas.Greeting(), scan.find(hi))
        assertEquals(Christmas.Greeting(true), scan.find(hi, listOf(user("s", "圣诞快乐"))))
        assertEquals(Christmas.Greeting(), scan.find(hi))
        assertEquals(Christmas.Greeting(), scan.find(hi + agent("2", "Merry")))
        assertEquals(Christmas.Greeting(true, "2"), scan.find(hi + agent("2", "Merry Christmas")))
    }

    /** The desktop's shape: 2 thick at the corners, never over 10, its front
     *  barely over the edge; a wider composer only shows more of it. */
    @Test fun theDrifts() {
        repeat(40) { seed ->
            val drifts = SnowDrifts(kotlin.random.Random(seed))
            for (span in listOf(40f, 280f, 700f, 1600f)) {
                var peak = 0f
                var x = 0f
                while (x <= span) {
                    val top = drifts.top(x, span)
                    val lip = drifts.lip(x, span)
                    assertTrue("$x of $span: $top $lip", top in 1.2f..10f && lip in 0f..3f)
                    peak = maxOf(peak, top)
                    x += 1
                }
                for (end in listOf(0f, span)) {
                    assertEquals(2f, drifts.top(end, span), 0.001f)
                    assertEquals(0f, drifts.lip(end, span), 0.001f)
                }
                if (span > 200) assertTrue("a pile, not a line", peak > 4)
            }
            assertEquals(drifts.top(140f, 280f), drifts.top(140f, 700f), 0f)
        }
    }
}
