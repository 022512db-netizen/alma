package me.yetone.alma.relay

import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * X: tokensflow (iOS 1.69). On a network where the relay was the road last
 * time, the connect dialed the relay alone; it failed in 28ms and the
 * tailnet, which answered, was never tried. And on Wi-Fi the tailnet was
 * probed only after every LAN host had used up the LAN's 700ms.
 */
class RelayFallbackTest {
    private val c = LanCandidates(23019, listOf("mac.local", "192.168.1.5"), listOf("100.101.1.2"))
    private val wifi = NetworkSnapshot.make(null, usesLan = true, usesVpn = false, lanUnderVpn = false, iface = "wlan0", gateways = listOf("192.168.1.1"))
    private val vpnOnCellular = NetworkSnapshot.make(null, usesLan = false, usesVpn = true, lanUnderVpn = false, iface = "tun0", gateways = emptyList())
    private val cellular = NetworkSnapshot.make(null, usesLan = false, usesVpn = false, lanUnderVpn = false, iface = "rmnet0", gateways = listOf("10.0.0.1"))

    @Test fun aFailedRelayFallsBackToDirect() {
        assertEquals(RelayFallback.Plan(c, lanOnly = false), RelayFallback.plan(wifi, c, allowsDirect = true, allowsTailnet = true))
        assertEquals("Tailscale on cellular", RelayFallback.Plan(c, lanOnly = false), RelayFallback.plan(vpnOnCellular, c, allowsDirect = true, allowsTailnet = true))
        assertEquals(true, RelayFallback.plan(wifi, c, allowsDirect = true, allowsTailnet = false)?.lanOnly)
    }

    @Test fun nothingToFallBackTo() {
        assertNull(RelayFallback.plan(wifi, c, allowsDirect = false, allowsTailnet = true))
        assertNull(RelayFallback.plan(cellular, c, allowsDirect = true, allowsTailnet = true))
        assertNull(RelayFallback.plan(null, c, allowsDirect = true, allowsTailnet = true))
        assertNull(RelayFallback.plan(wifi, null, allowsDirect = true, allowsTailnet = true))
        val tailnetOnly = LanCandidates(23019, emptyList(), listOf("100.101.1.2"))
        assertNull(RelayFallback.plan(vpnOnCellular, tailnetOnly, allowsDirect = true, allowsTailnet = false))
        assertEquals(RelayFallback.Plan(tailnetOnly, lanOnly = false), RelayFallback.plan(vpnOnCellular, tailnetOnly, allowsDirect = true, allowsTailnet = true))
    }

    @Test fun theTailnetGetsLongerWaits() {
        assertEquals(2_500L, LanProbe.tailnetTimeout(RelayTunnel.LAN_PROBE_TIMEOUT))
        assertEquals(4_000L, LanProbe.tailnetTimeout(4_000L))
        assertEquals(RelayTunnel.LAN_HANDSHAKE_TIMEOUT, RelayTunnel.handshakeTimeout(wifi))
        assertEquals(RelayTunnel.TUNNEL_HANDSHAKE_TIMEOUT, RelayTunnel.handshakeTimeout(wifi, tailnet = true))
        assertEquals(RelayTunnel.TUNNEL_HANDSHAKE_TIMEOUT, RelayTunnel.handshakeTimeout(vpnOnCellular, tailnet = true))
    }

    @Test fun theTailnetIsProbedBesideTheLan() = runBlocking {
        // The LAN has nothing (away from home) and the tailnet takes a while:
        // the wait is the tailnet's alone, not the LAN's first.
        val started = System.currentTimeMillis()
        val r = LanProbe.lanBeforeTailnet(lan = { delay(700); null }, tailnet = { delay(500); "100.101.1.2" })
        assertEquals("100.101.1.2", r)
        val took = System.currentTimeMillis() - started
        assertTrue("took ${took}ms", took in 650..1_100)
    }

    @Test fun aLanAnswerWinsOverTheTailnet() = runBlocking {
        assertEquals("192.168.1.5", LanProbe.lanBeforeTailnet(lan = { delay(200); "192.168.1.5" }, tailnet = { "100.101.1.2" }))
        // and doesn't wait for a tailnet probe still running
        val started = System.currentTimeMillis()
        assertEquals("192.168.1.5", LanProbe.lanBeforeTailnet(lan = { "192.168.1.5" }, tailnet = { delay(2_500); "100.101.1.2" }))
        assertTrue(System.currentTimeMillis() - started < 1_000)
        assertNull(LanProbe.lanBeforeTailnet<String>(lan = { null }, tailnet = { null }))
        assertEquals("mac.local", LanProbe.lanBeforeTailnet(lan = { "mac.local" }, tailnet = null))
    }
}
