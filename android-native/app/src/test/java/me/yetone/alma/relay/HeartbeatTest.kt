package me.yetone.alma.relay

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class HeartbeatTest {
    @Test
    fun aClosedSocketIsACloseNotASilentLink() {
        assertEquals(MissedPong.Closed, RelayTunnel.missedPong(closed = true, busy = false))
        assertEquals(MissedPong.Closed, RelayTunnel.missedPong(closed = true, busy = true))
    }

    @Test
    fun anyDataSinceThePingKeepsTheTunnel() {
        assertEquals(MissedPong.Busy, RelayTunnel.missedPong(closed = false, busy = true))
    }

    @Test
    fun aSilentLinkIsAskedAgainBeforeItIsDropped() {
        assertEquals(MissedPong.AskAgain, RelayTunnel.missedPong(closed = false, busy = false))
    }

    @Test
    fun aDirectLinkOutlivesAFlapOfTheVpnItRidesOn() {
        val vpn = Any()
        val wifi = Any()
        // VPN on cellular: the direct socket is bound to the VPN. A Wi-Fi
        // showing up under it ([tunnel,tun1] → [tun1,gw]) leaves the VPN as is.
        assertTrue(RelayTunnel.directSurvives(vpn, wifi, vpn, local = true))
        assertTrue(RelayTunnel.directSurvives(wifi, wifi, vpn, local = true))
        // Off the network it was bound to, or off any local network: redial.
        assertFalse(RelayTunnel.directSurvives(wifi, Any(), null, local = true))
        assertFalse(RelayTunnel.directSurvives(vpn, vpn, vpn, local = false))
        assertFalse(RelayTunnel.directSurvives(null, wifi, vpn, local = true))
    }
}
