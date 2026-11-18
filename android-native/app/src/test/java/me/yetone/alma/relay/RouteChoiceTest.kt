package me.yetone.alma.relay

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RouteChoiceTest {
    @Test
    fun tailnetIsTakenOnlyWhenNoSlowerThanTheRelay() {
        // Phone in China, Mac and self-hosted relay at home in Japan: Tailscale on DERP.
        assertFalse(RouteChoice.preferTailnet(420, 90))
        assertTrue(RouteChoice.preferTailnet(40, 90))
        assertTrue("a tie goes to the direct road", RouteChoice.preferTailnet(90, 90))
        assertTrue("relay unmeasured: try direct, as before", RouteChoice.preferTailnet(420, null))
    }

    @Test
    fun theTailnetIsLeftOnlyForAClearlyFasterRelay() {
        assertTrue(RouteChoice.relayClearlyFaster(420, 90))
        assertFalse("within the margin: no flap", RouteChoice.relayClearlyFaster(110, 90))
        assertFalse(RouteChoice.relayClearlyFaster(116, 90))
        assertTrue(RouteChoice.relayClearlyFaster(118, 90))
        // Between taking the tailnet (≤ relay) and leaving it (> 1.3× relay)
        // lies a band where the road stays whichever it is on.
        assertFalse(RouteChoice.preferTailnet(100, 90))
        assertFalse(RouteChoice.relayClearlyFaster(100, 90))
    }
}
