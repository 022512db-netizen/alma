package me.yetone.alma.chat

import me.yetone.alma.support.KeyValue
import org.junit.Assert.*
import org.junit.Test

class ComposerHistoryTest {
    private class Mem : KeyValue {
        val m = HashMap<String, String>()
        override fun get(key: String) = m[key]
        override fun set(key: String, value: String?) { if (value == null) m.remove(key) else m[key] = value }
        override fun contains(key: String) = key in m
    }

    @Test fun swipesWalkTheHistoryOnlyFromAnEmptyOrRecalledField() {
        val mem = Mem()
        val h = ComposerHistory("h", { mem })
        assertNull("nothing sent yet", h.step("b", older = true, text = ""))
        h.add("b", "one")
        h.add("b", " two\nlines ")
        h.add("b", "two\nlines") // a repeat is kept once
        h.add("b", "   ")        // blank is not kept
        assertEquals(listOf("one", "two\nlines"), h.entries)

        var s = h.step("b", true, "")
        assertEquals("two\nlines", s)
        s = h.step("b", true, s!!)
        assertEquals("one", s)
        assertNull("the oldest stays", h.step("b", true, s!!))
        s = h.step("b", false, s)
        assertEquals("two\nlines", s)
        assertEquals("past the newest: empty", "", h.step("b", false, s!!))
        assertNull("down on an empty field, not browsing", h.step("b", false, ""))

        assertNull("a draft is never replaced", h.step("b", true, "draft"))
        s = h.step("b", true, "")
        assertNull("an edited recall is a draft", h.step("b", true, s + "!"))
        assertNull(h.step("b", false, s + "!"))

        // Boxes browse apart; the history survives a restart.
        assertEquals("two\nlines", h.step("other", true, ""))
        assertEquals(listOf("one", "two\nlines"), ComposerHistory("h", { mem }).entries)
    }

    @Test fun keepsTheLatest200() {
        val mem = Mem()
        val h = ComposerHistory("h", { mem })
        for (i in 1..250) h.add("b", "m$i")
        assertEquals(200, h.entries.size)
        assertEquals("m51", h.entries.first())
        assertEquals("m250", ComposerHistory("h", { mem }).entries.last())
    }

    @Test fun onlyAQuickMostlyVerticalMoveIsASwipe() {
        assertEquals(true, ComposerHistory.swipe(5f, -60f, 150, 48f))
        assertEquals(false, ComposerHistory.swipe(-5f, 60f, 150, 48f))
        assertNull("too short", ComposerHistory.swipe(0f, -30f, 150, 48f))
        assertNull("too slow (a drag to select)", ComposerHistory.swipe(0f, -80f, 800, 48f))
        assertNull("sideways", ComposerHistory.swipe(70f, -60f, 150, 48f))
    }
}
