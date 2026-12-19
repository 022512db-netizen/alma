package me.yetone.alma.markdown

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** A message of tens of thousands of characters shows its head in the chat
 *  (Discord: Taichi94); iOS's LongTextTests.swift has the same cases. */
class LongTextTest {
    private fun utf8(s: String) = s.toByteArray(Charsets.UTF_8).size

    @Test fun shortTextIsWhole() {
        assertNull(LongText.head("short"))
        assertNull(LongText.head("长".repeat(LongText.CAP / 3)))
    }

    @Test fun headEndsAtAParagraphWithinTheCap() {
        val para = "今天的定时汇报，市场平稳。".repeat(20)
        val text = List(200) { para }.joinToString("\n\n")
        val head = LongText.head(text)
        assertNotNull(head)
        head!!
        assertTrue(utf8(head) <= LongText.CAP)
        assertTrue(utf8(head) > LongText.CAP / 2)
        assertTrue(text.startsWith(head))
        assertTrue(head.endsWith("。"))
    }

    @Test fun oneLongLineIsCutAtACharacter() {
        val text = "a" + "长".repeat(20_000) + "😀".repeat(5_000)
        val head = LongText.head(text)!!
        assertTrue(utf8(head) <= LongText.CAP)
        assertTrue(text.startsWith(head))
        val emoji = "😀".repeat(20_000)
        val h2 = LongText.head(emoji)!!
        assertEquals(0, h2.length % 2)
        assertTrue(!Character.isHighSurrogate(h2.last()))
    }

    // A long reply goes on in items of its own in the chat list, each within
    // the cap, together all of it, every fence closed (Discord: Been).
    @Test fun rowsKeepTheTextWithinTheCap() {
        assertNull(LongText.rows("short"))
        val parts = mutableListOf<String>()
        for (i in 0 until 80) {
            parts.add("## 第 $i 节\n\n" + "正文内容。".repeat(60))
            if (i % 20 == 3) parts.add("```go\n" + List(900) { "fmt.Println(\"x\")" }.joinToString("\n") + "\n```")
        }
        val text = parts.joinToString("\n\n")
        val rows = LongText.rows(text)
        assertNotNull(rows)
        rows!!
        assertTrue(rows.size > 2)
        for (r in rows) {
            assertTrue(utf8(r) <= LongText.CAP)
            assertEquals("an open fence", 1, r.split("```").size % 2)
        }
        val strip = { s: String -> s.replace("```go", "").replace("```", "").filter { !it.isWhitespace() } }
        assertEquals(strip(text), strip(rows.joinToString("\n\n")))
        // The first row starts the reply (a fence it cuts is closed after).
        assertTrue(text.startsWith(rows[0].take(2_000)))
    }

    @Test fun piecesCutALongLineAtCharacters() {
        val text = "a" + "长".repeat(20_000)
        val pieces = LongText.pieces(text)
        assertTrue(pieces.size > 1)
        assertEquals(text, pieces.joinToString(""))
        assertTrue(pieces.all { utf8(it) <= 3 * LongText.PIECE })
    }
}
