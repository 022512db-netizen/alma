package me.yetone.alma.relay

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ReconnectTest {
    @Test
    fun eachRelayHandshakeTakesTheNextAddress() {
        val edges = listOf("172.67.150.132", "104.21.30.37")
        // The first try, the hedge beside it, the retry after them: never
        // the same edge twice in a row, so one dead edge can't hold them all.
        assertEquals(listOf("172.67.150.132", "104.21.30.37", "172.67.150.132", "104.21.30.37"), (0..3).map { RelayTunnel.pickRelayAddress(edges, it) })
        assertEquals("only", RelayTunnel.pickRelayAddress(listOf("only"), 7))
        assertNull(RelayTunnel.pickRelayAddress(emptyList<String>(), 0))
        // The counter wraps past Int.MAX_VALUE into negatives.
        assertEquals("104.21.30.37", RelayTunnel.pickRelayAddress(edges, Int.MIN_VALUE + 1))
    }

    @Test
    fun aPendingRelayDialIsReplacedOnlyWhileItIsThisConnects() {
        val c = TunnelState.Connecting
        assertTrue(RelayTunnel.shouldProbeForPendingRelayDial(c, relayDialEpoch = 3, epoch = 3, tryingDirect = false, shutDown = false, allowsDirect = true))
        // Ready, closed or idle: nothing pending to replace.
        assertFalse(RelayTunnel.shouldProbeForPendingRelayDial(TunnelState.Ready, 3, 3, false, false, true))
        assertFalse(RelayTunnel.shouldProbeForPendingRelayDial(TunnelState.Closed("x"), 3, 3, false, false, true))
        assertFalse(RelayTunnel.shouldProbeForPendingRelayDial(TunnelState.Idle, 3, 3, false, false, true))
        // The relay dial belongs to an older connect, or none started yet.
        assertFalse(RelayTunnel.shouldProbeForPendingRelayDial(c, 2, 3, false, false, true))
        assertFalse(RelayTunnel.shouldProbeForPendingRelayDial(c, null, 3, false, false, true))
        // A direct check already running, a closed tunnel, direct off in Settings.
        assertFalse(RelayTunnel.shouldProbeForPendingRelayDial(c, 3, 3, true, false, true))
        assertFalse(RelayTunnel.shouldProbeForPendingRelayDial(c, 3, 3, false, true, true))
        assertFalse(RelayTunnel.shouldProbeForPendingRelayDial(c, 3, 3, false, false, false))
    }
}
