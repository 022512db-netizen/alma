package me.yetone.alma.design

import androidx.compose.ui.geometry.Rect
import me.yetone.alma.agents.herdrSendFlies
import me.yetone.alma.chat.sendFlies
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** A send's words fly to their bubble, which hides only while they do. */
class SendFlightTest {
    private val field = Rect(20f, 900f, 300f, 940f)

    @Test fun theRowItClaimsHidesUntilItLands() {
        val f = SendFlight()
        f.start("hello", field)
        assertFalse(f.hides("optimistic-1"))
        f.claim("optimistic-1", "hello")
        assertTrue(f.hides("optimistic-1"))
        assertFalse(f.hides("optimistic-2"))
        f.report("optimistic-1", Rect(200f, 400f, 330f, 444f))
        assertEquals(Rect(200f, 400f, 330f, 444f), f.target)
        f.land(f.launch!!.id)
        assertFalse(f.hides("optimistic-1"))
        assertNull(f.target)
    }

    @Test fun otherWordsOrASecondRowNeverClaimIt() {
        val f = SendFlight()
        f.start("hello", field)
        f.claim("optimistic-1", "something else")
        assertNull(f.key)
        f.claim("optimistic-1", "hello")
        f.claim("optimistic-2", "hello")
        assertEquals("optimistic-1", f.key)
    }

    @Test fun anOldFlightsLandingLeavesTheNewOne() {
        val f = SendFlight()
        f.start("one", field)
        val first = f.launch!!.id
        f.start("two", field)
        f.land(first)
        assertEquals("two", f.launch?.text)
    }

    @Test fun theRowGoingAwayLandsIt() {
        val f = SendFlight()
        f.start("hello", field)
        f.claim("sending-1", "hello")
        f.vanished("sending-2")
        assertTrue(f.hides("sending-1"))
        f.vanished("sending-1")
        assertNull(f.launch)
    }

    @Test fun noFieldOrAPageOfTextDoesNotFly() {
        val f = SendFlight()
        f.start("hello", Rect.Zero)
        assertNull(f.launch)
        f.start("x".repeat(601), field)
        assertNull(f.launch)
    }

    @Test fun onlyPlainWordsFly() {
        assertTrue(sendFlies("Where did we leave the release?"))
        assertFalse(sendFlies("run `ls` there"))
        assertFalse(sendFlies("```\ncode\n```"))
        assertTrue(herdrSendFlies("fix the test"))
        assertFalse(herdrSendFlies("do this" + "\n\n---\n[Board context]\ncard 1"))
    }

    @Test fun smoothstepIsFlatOutsideItsRange() {
        assertEquals(0f, smoothstep(0.3f, 0.8f, 0.1f))
        assertEquals(1f, smoothstep(0.3f, 0.8f, 0.9f))
        assertEquals(0.5f, smoothstep(0.3f, 0.8f, 0.55f), 1e-6f)
    }
}
