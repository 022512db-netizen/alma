package me.yetone.alma.artifacts

import org.junit.Assert.assertEquals
import org.junit.Test

/** The screen's typing field keeps what was typed until typing pauses, and
 *  sends only what changed: put back after every keystroke, it restarted the
 *  keyboard's connection each time and fast typing lost characters. */
class TypingDiffTest {
    private fun edit(old: String, new: String) = TypingDiff.of(old, new)

    @Test
    fun typingOnSendsOnlyTheNewCharacters() {
        assertEquals(TypingDiff.Edit(0, "c"), edit("ab", "abc"))
        assertEquals(TypingDiff.Edit(0, "hello "), edit("", "hello "))
        assertEquals(TypingDiff.Edit(0, ""), edit("same", "same"))
    }

    @Test
    fun aDeleteIsABackspace() {
        assertEquals(TypingDiff.Edit(1, ""), edit("abc", "ab"))
        assertEquals(TypingDiff.Edit(3, ""), edit("abc", ""))
    }

    @Test
    fun anAutocorrectBacksUpToWhereTheyPart() {
        assertEquals(TypingDiff.Edit(2, "he "), edit("teh", "the "))
    }

    @Test
    fun anEmojiOrAnAccentedLetterIsOneBackspace() {
        assertEquals(TypingDiff.Edit(1, ""), edit("a👍🏽", "a"))
        assertEquals(TypingDiff.Edit(1, "é"), edit("aé", "aé"))
        assertEquals(TypingDiff.Edit(0, "好"), edit("你", "你好"))
    }
}
