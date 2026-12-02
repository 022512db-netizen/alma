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
}
