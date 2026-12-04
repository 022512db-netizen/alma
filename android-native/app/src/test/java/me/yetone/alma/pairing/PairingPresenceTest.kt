package me.yetone.alma.pairing

import me.yetone.alma.relay.RelayCrypto
import org.junit.Assert.*
import org.junit.Test
import java.net.URI

/** The dots in Settings → Your Devices (Discord: jjb); same cases as iOS's PairingPresenceTests. */
class PairingPresenceTest {
    @Test fun e2eAsksTheRelayForTheRoutingToken() {
        val url = PairingPresenceProbe.url(PairingLink(URI("https://relay.alma.now"), true, "abc123"))
        assertEquals("https://relay.alma.now/c/${RelayCrypto.routingToken("abc123")}/__alma_presence__", url)
        assertFalse(url!!.contains("abc123"))
    }

    @Test fun selfHostedRelayKeepsItsPath() {
        val t = RelayCrypto.routingToken("abc123")
        assertEquals("https://example.com/alma-relay/c/$t/__alma_presence__", PairingPresenceProbe.url(PairingLink(URI("https://example.com/alma-relay/"), true, "abc123")))
        assertEquals("wss://example.com:8443/r/c/$t/__alma_e2e__", relayClientUri(URI("https://example.com:8443/r"), "wss", "/c/$t/__alma_e2e__").toString())
        assertEquals("wss://relay.alma.now/c/$t/__alma_e2e__", relayClientUri(URI("https://relay.alma.now"), "wss", "/c/$t/__alma_e2e__").toString())
    }

    @Test fun lanAsksHealth() {
        assertEquals("http://192.168.1.5:23001/api/health", PairingPresenceProbe.url(PairingLink(URI("http://192.168.1.5:23001"), false, "")))
    }

    @Test fun classify() {
        assertEquals(PairingPresence.Offline, PairingPresenceProbe.classify(true, 502, true))
        assertEquals(PairingPresence.Online, PairingPresenceProbe.classify(true, 403, false))
        assertEquals(PairingPresence.Online, PairingPresenceProbe.classify(true, 502, false))
        assertNull(PairingPresenceProbe.classify(true, null, false))
        assertEquals(PairingPresence.Online, PairingPresenceProbe.classify(false, 200, false))
        assertEquals(PairingPresence.Offline, PairingPresenceProbe.classify(false, null, false))
    }
}
