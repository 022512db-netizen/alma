package me.yetone.alma.relay

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Port of iOS 8cafc10e5: a VPN on cellular is a road for the direct
 *  route, tried after the relay with short timeouts. */
class NetworkSnapshotTest {
    @Test fun cellularAloneIsNotLocal() {
        val s = NetworkSnapshot.make(null, usesLan = false, usesVpn = false, lanUnderVpn = false, iface = "rmnet0", gateways = listOf("10.0.0.1"))
        assertFalse(s.local)
        assertFalse(s.tunnelOnly)
    }

    @Test fun vpnOnCellularIsTunnelOnly() {
        val s = NetworkSnapshot.make(null, usesLan = false, usesVpn = true, lanUnderVpn = false, iface = "tun0", gateways = listOf("10.8.0.1"))
        assertTrue(s.local)
        assertTrue(s.tunnelOnly)
        assertEquals("tunnel,tun0", s.key)
        assertEquals(RelayTunnel.TUNNEL_PROBE_TIMEOUT, RelayTunnel.probeTimeout(s))
        assertEquals(RelayTunnel.TUNNEL_HANDSHAKE_TIMEOUT, RelayTunnel.handshakeTimeout(s))
    }

    @Test fun vpnOverWifiIsNotTunnelOnly() {
        val s = NetworkSnapshot.make(null, usesLan = false, usesVpn = true, lanUnderVpn = true, iface = "tun0", gateways = listOf("10.8.0.1"))
        assertTrue(s.local)
        assertFalse(s.tunnelOnly)
        assertEquals(RelayTunnel.LAN_PROBE_TIMEOUT, RelayTunnel.probeTimeout(s))
    }

    @Test fun wifiKeyFollowsGatewaysInAnyOrder() {
        val a = NetworkSnapshot.make(null, true, false, false, "wlan0", listOf("192.168.1.1", "fe80::1"))
        val b = NetworkSnapshot.make(null, true, false, false, "wlan0", listOf("fe80::1", "192.168.1.1"))
        assertEquals(a, b)
        assertTrue(a.local)
        assertFalse(a.tunnelOnly)
    }

    @Test fun tunnelOnlyDiffersFromTheSameKeyOverLan() {
        val tunnel = NetworkSnapshot.make(null, false, true, false, "tun0", emptyList())
        assertNotEquals(tunnel, NetworkSnapshot.offline)
        assertFalse(NetworkSnapshot.offline.local)
    }

    @Test fun wifiBesideACellularDefaultIsItsOwnLocalNetwork() {
        // Android made cellular the default (the Wi-Fi "has no internet" to
        // its check): the Wi-Fi's own snapshot, marked, is what the probe uses.
        val wifi = NetworkSnapshot.make(null, usesLan = true, usesVpn = false, lanUnderVpn = false, iface = "wlan0", gateways = listOf("192.168.31.1"))
        val beside = wifi.copy(besideDefault = true)
        assertTrue(beside.local)
        assertFalse(beside.tunnelOnly)
        assertNotEquals(wifi, beside)
        assertEquals(RelayTunnel.LAN_PROBE_TIMEOUT, RelayTunnel.probeTimeout(beside))
        assertEquals("local (Wi-Fi beside a cellular default) [wlan0,gw,192.168.31.1]", beside.toString())
    }

    @Test fun hotspotSubnetMatchingAndInterfaceNames() {
        val ap = Ipv4Subnet("ap0", "192.168.43.1", 24)
        assertTrue(ap.contains("192.168.43.100"))
        assertFalse(ap.contains("192.168.1.5"))
        assertFalse(ap.contains("mac.local"))
        assertFalse(ap.contains("fe80::1"))

        val ios = Ipv4Subnet("bridge100", "172.20.10.1", 28)
        assertTrue(ios.contains("172.20.10.2"))
        assertTrue(ios.contains("172.20.10.14"))
        assertFalse(ios.contains("172.20.10.16"))

        assertTrue(Ipv4Subnet.isHotspotInterfaceName("ap0"))
        assertTrue(Ipv4Subnet.isHotspotInterfaceName("swlan0"))
        assertTrue(Ipv4Subnet.isHotspotInterfaceName("wlan1"))
        assertTrue(Ipv4Subnet.isHotspotInterfaceName("rndis0"))
        assertTrue(Ipv4Subnet.isHotspotInterfaceName("ap_br_wlan2"))
        assertFalse(Ipv4Subnet.isHotspotInterfaceName("rmnet_data0"))
        assertFalse(Ipv4Subnet.isHotspotInterfaceName("iwlan0"))
        assertFalse(Ipv4Subnet.isHotspotInterfaceName("tun0"))
        assertFalse(Ipv4Subnet.isHotspotInterfaceName("lo"))
    }

    @Test fun mobileHotspotOnCellularIsLocalAndFiltersToHotspotSubnet() {
        val hs = listOf(Ipv4Subnet("swlan0", "192.168.137.1", 24))
        val s = NetworkSnapshot.make(null, usesLan = false, usesVpn = false, lanUnderVpn = false, iface = "rmnet0", gateways = listOf("10.0.0.1"), hotspotSubnets = hs)
        assertTrue(s.local)
        assertTrue(s.hotspot)
        assertTrue(s.hotspotOnly)
        assertFalse(s.tunnelOnly)
        assertEquals("hotspot,swlan0,192.168.137.1/24", s.key)
        assertEquals(RelayTunnel.LAN_PROBE_TIMEOUT, RelayTunnel.probeTimeout(s))
        val c = LanCandidates(23019, listOf("mac.local", "192.168.1.5", "192.168.137.42"))
        assertEquals(listOf("192.168.137.42"), s.hotspotCandidates(c))
    }

    @Test fun hotspotWithVpnOnCellularIsNotTunnelOnly() {
        val hs = listOf(Ipv4Subnet("ap0", "192.168.43.1", 24))
        val s = NetworkSnapshot.make(null, usesLan = false, usesVpn = true, lanUnderVpn = false, iface = "tun0", gateways = listOf("10.8.0.1"), hotspotSubnets = hs)
        assertTrue(s.local)
        assertTrue(s.hotspot)
        assertFalse(s.hotspotOnly)
        assertFalse(s.tunnelOnly)
        assertEquals("hotspot,ap0,192.168.43.1/24,tunnel,tun0", s.key)
    }
}
