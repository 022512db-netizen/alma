package me.yetone.alma.chat

import org.junit.Assert.*
import org.junit.Test

/**
 * A long Alma thread is held a page at a time: its message rail marks every
 * message sent on the path (GET /api/threads/:id/turns), not only the ones
 * on the pages held.
 */
class ChatRailMarksTest {
    private fun marks(vararg ids: String) = ids.map { TurnRailMark(it, "t $it") }

    @Test fun everyMessageSentIsMarkedThoughOnlyTheLastPageIsHeld() {
        val got = TurnRailMark.merged(marks("u4", "u5"), marks("u1", "u2", "u3", "u4", "u5"))
        assertEquals(listOf("u1", "u2", "u3", "u4", "u5"), got.map { it.id })
    }

    @Test fun oneSentSinceTheListWasAskedForStaysWhereItIs() {
        val got = TurnRailMark.merged(marks("u2", "x", "u3"), marks("u1", "u2", "u3"))
        assertEquals(listOf("u1", "u2", "x", "u3"), got.map { it.id })
    }

    @Test fun aListOfAnotherPathOrNoneLeavesTheHeldOnesAlone() {
        assertEquals(listOf("u8", "u9"), TurnRailMark.merged(marks("u8", "u9"), marks("o1", "o2")).map { it.id })
        assertEquals(listOf("u8", "u9"), TurnRailMark.merged(marks("u8", "u9"), null).map { it.id })
    }

    /** As the whole message split at its white space and cut to length was. */
    @Test fun aMarksLineIsTheMessagesFirstWords() {
        fun whole(text: String, max: Int) = text.split(Regex("\\s+")).filter { it.isNotEmpty() }.joinToString(" ").take(max)
        for (text in listOf("", "  \n ", "one", "  one\n\n two\tthree  ", "一段 中文\r\n第二行", "a b c d e f g h", "abcdefgh ij", "abcdefg  hij", "ab ".repeat(40)))
            for (max in listOf(1, 7, 8, 9, 400)) assertEquals("\"$text\" to $max", whole(text, max), TurnRailMark.firstLine(text, max))
        assertEquals("Attachment", TurnRailMark.of("u1", " \n").text)
    }

    /** Over a keyboard the resting page of ticks is as long as the area. */
    @Test fun theRestingTicksFitTheAreaOverAKeyboard() {
        assertEquals(RestTicks, restingTicks(700f))
        for (height in 80..320 step 20) assertTrue((restingTicks(height.toFloat()) - 1) * 15 <= height)
        assertEquals(RestTicks, restingTicks(0f))
    }
}
