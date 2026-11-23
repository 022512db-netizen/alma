package me.yetone.alma.relay

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** A tailnet that keeps failing is left out longer each time (same as iOS TailnetBenchTests). */
class TailnetBenchTest {
    @Test fun eachFailureInARowWaitsLonger() {
        val b = TailnetBench()
        assertFalse(b.benched(0))
        b.strike(0)
        assertTrue(b.benched(299_999))
        assertFalse(b.benched(300_000))
        b.strike(400_000, lived = 60_000)
        assertTrue(b.benched(400_000 + 899_999))
        assertFalse(b.benched(400_000 + 900_000))
        b.strike(2_000_000)
        b.strike(2_000_000)
        assertEquals(4, b.strikes)
        assertTrue("capped at the last step", b.benched(2_000_000 + 3_599_999))
        assertFalse(b.benched(2_000_000 + 3_600_000))
    }

    @Test fun aLinkThatHeldUpStartsOver() {
        val b = TailnetBench()
        b.strike(0); b.strike(0)
        b.strike(0, lived = TailnetBench.HEALTHY_AFTER)
        assertEquals(1, b.strikes)
        assertFalse(b.benched(300_000))
    }

    @Test fun preferenceGatesTheRoads() {
        assertTrue(RoutePreference.Automatic.allowsTailnet)
        assertTrue(RoutePreference.NoTailnet.allowsDirect)
        assertFalse(RoutePreference.NoTailnet.allowsTailnet)
        assertFalse(RoutePreference.RelayOnly.allowsDirect)
    }
}
