package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Whether a chat's work is in origin's default branch (/api/herdr/landed),
 *  as iOS's HerdrLandedTests. */
class HerdrLandedTest {
    @Test
    fun readsTheAnswer() {
        val l = HerdrLanded.from(JsonValue.of("state" to "ahead", "branch" to "feature", "base" to "origin/main", "ahead" to 3, "changes" to 0))!!
        assertEquals(HerdrLanded.State.Ahead, l.state)
        assertEquals("feature", l.branch)
        assertEquals("origin/main", l.base)
        assertEquals(3, l.ahead)
        assertEquals(0, l.changes)
        assertNull(HerdrLanded.from(JsonValue.of("state" to "weird")))
        assertNull(HerdrLanded.from(JsonValue.of("branch" to "main")))
    }

    /** A PR's badge already tells open from merged: beside it only
     *  uncommitted changes add a mark. */
    @Test
    fun shownBesideAPROnlyWhenDirty() {
        for (s in HerdrLanded.State.entries) assertTrue(HerdrLanded(s).shown(withPR = false))
        assertTrue(HerdrLanded(HerdrLanded.State.Dirty).shown(withPR = true))
        assertFalse(HerdrLanded(HerdrLanded.State.Ahead).shown(withPR = true))
        assertFalse(HerdrLanded(HerdrLanded.State.Landed).shown(withPR = true))
    }
}
