package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The note about moving old herdr chats into Herdr Core (X: @Orz_C). */
class HerdrMigrationTest {
    private fun m(s: String) = HerdrMigration.from(JsonValue.parse(s)!!)

    @Test fun beforeAnyMoveItOffersTheButton() {
        val m = m("""{"type":"migrate","legacy":3,"core":"running"}""")
        assertTrue(m.shown(false))
        assertFalse(m.shown(true))
        assertFalse(m.started)
        assertEquals("Move to Herdr Core", m.button)
        assertEquals("3 chats are on the old herdr", m.title)
        assertNotNull(m.detail)
    }

    @Test fun aComputerWithoutHerdrCoreShowsNothing() {
        assertFalse(m("""{"legacy":3,"core":"unsupported"}""").shown(false))
        assertFalse(m("""{"legacy":3,"core":""}""").shown(false))
        assertFalse(m("""{"legacy":0,"core":"running"}""").shown(false))
    }

    @Test fun runningShowsProgressAndNoButton() {
        val m = m("""{"legacy":3,"core":"running","state":{"running":true,"total":3,"done":1,"moved":1,"current":"fix tests"}}""")
        assertTrue(m.running)
        assertNull(m.button)
        assertEquals("Moving to Herdr Core… 1/3", m.title)
        assertEquals("fix tests", m.detail)
    }

    @Test fun onceAskedTheBusyOnesWaitAndTheStuckAreListed() {
        val m = m("""{"legacy":3,"core":"running","auto":true,"stuck":[{"pane_id":"p1","title":"pi","reason":"unsupported"}],"state":{"running":false,"total":3,"done":3,"moved":0,"finished_at":1}}""")
        assertEquals(2, m.waiting)
        assertNull(m.button)
        assertTrue(m.showsLeft)
        assertEquals(listOf("p1"), m.left.map { it.paneID })
    }

    @Test fun aFailedStartSaysWhy() {
        val m = m("""{"legacy":3,"core":"running"}""").begun().copy(running = false, error = "herdr is not running", finished = true)
        assertEquals("Couldn't move to Herdr Core", m.title)
        assertEquals("herdr is not running", m.detail)
        assertEquals("Move the rest", m.button)
    }

    @Test fun allMoved() {
        val m = m("""{"legacy":0,"core":"running","state":{"running":false,"total":2,"done":2,"moved":2,"finished_at":1}}""")
        assertTrue(m.allMoved)
        assertTrue(m.shown(false))
        assertNull(m.button)
    }

    @Test fun moved() {
        val m = HerdrMoved.from(JsonValue.parse("""{"type":"moved","moved":{"from_pane":"a","from_tab":"t1","from_workspace":"w1","to_pane":"b","to_tab":"t2","to_workspace":"w2"}}""")!!)
        assertEquals("t2", m?.toTab)
        assertNull(HerdrMoved.from(JsonValue.parse("""{"type":"moved","moved":{"from_pane":"a"}}""")!!))
    }
}
