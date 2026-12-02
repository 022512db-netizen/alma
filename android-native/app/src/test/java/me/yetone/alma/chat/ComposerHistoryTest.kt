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
        assertEquals(listOf("one", "two\nlines"), h.entries("b"))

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

        // Each box has its own history; it survives a restart.
        assertNull("another chat's messages never come up", h.step("other", true, ""))
        h.add("other", "elsewhere")
        assertEquals("elsewhere", h.step("other", true, ""))
        assertNull("only its own", h.step("other", true, "elsewhere"))
        assertEquals("two\nlines", h.step("b", true, ""))
        assertEquals(listOf("one", "two\nlines"), ComposerHistory("h", { mem }).entries("b"))
        assertEquals(listOf("elsewhere"), ComposerHistory("h", { mem }).entries("other"))
    }

    @Test fun keepsTheLatest() {
        val mem = Mem()
        val h = ComposerHistory("h", { mem })
        for (i in 1..150) h.add("b", "m$i")
        assertEquals(ComposerHistory.MAX, h.entries("b").size)
        assertEquals("m51", h.entries("b").first())
        assertEquals("m150", ComposerHistory("h", { mem }).entries("b").last())
        for (i in 1..ComposerHistory.MAX_BOXES + 2) h.add("box$i", "x")
        assertEquals("the box written to longest ago goes", emptyList<String>(), h.entries("b"))
        assertEquals(listOf("x"), h.entries("box${ComposerHistory.MAX_BOXES + 2}"))
    }

    @Test fun aNewChatHandsItsFirstMessageToTheThread() {
        val h = ComposerHistory("h", { Mem() })
        h.add("draft-1", "first")
        h.rename("draft-1", "t1")
        assertEquals(emptyList<String>(), h.entries("draft-1"))
        assertEquals("first", h.step("t1", true, ""))
    }

    @Test fun onlyAQuickMostlyVerticalMoveIsASwipe() {
        assertEquals(true, ComposerHistory.swipe(5f, -60f, 150, 48f))
        assertEquals(false, ComposerHistory.swipe(-5f, 60f, 150, 48f))
        assertNull("too short", ComposerHistory.swipe(0f, -30f, 150, 48f))
        assertNull("too slow (a drag to select)", ComposerHistory.swipe(0f, -80f, 800, 48f))
        assertNull("sideways", ComposerHistory.swipe(70f, -60f, 150, 48f))
    }
}
