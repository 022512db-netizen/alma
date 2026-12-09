package me.yetone.alma.relay

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** GET /__alma_lan__: the LAN hosts, and the Mac's Tailscale addresses apart from them. */
class LanCandidatesTest {
    @Test fun readsTheTailnetApartFromTheHosts() {
        val c = LanCandidates.from(JsonValue.parse("""{"port":23019,"hosts":["mac.local","192.168.1.9"],"tailnet":["100.101.7.3",""]}"""))
        assertEquals(LanCandidates(23019, listOf("mac.local", "192.168.1.9"), listOf("100.101.7.3")), c)
        assertEquals(c, LanCandidates.from(c!!.toJson()))
    }

    @Test fun readsThePublicAddresses() {
        val c = LanCandidates.from(JsonValue.parse("""{"port":23019,"hosts":["mac.local"],"tailnet":["100.101.7.3"],"public":["203.0.113.9","2408:8207::5",""]}"""))!!
        assertEquals(listOf("203.0.113.9", "2408:8207::5"), c.publicHosts)
        assertEquals(listOf("100.101.7.3", "203.0.113.9", "2408:8207::5"), c.remote)
        assertEquals(c, LanCandidates.from(c.toJson()))
        assertEquals("public", c.roadLabel("2408:8207::5"))
        assertEquals("tailnet", c.roadLabel("100.101.7.3"))
        assertEquals("", c.roadLabel("mac.local"))
        assertEquals("ws://[2408:8207::5]:23019/__alma_e2e__", c.url("2408:8207::5").toString())
        assertEquals(LanCandidates(23019, listOf("mac.local"), emptyList(), c.publicHosts), c.withoutTailnet())
        assertEquals(emptyList<String>(), LanCandidates.from(JsonValue.parse("""{"port":23019,"hosts":["mac.local"]}"""))!!.publicHosts)
    }

    @Test fun anOlderMacHasNoTailnet() {
        val c = LanCandidates.from(JsonValue.parse("""{"port":23019,"hosts":["mac.local"]}"""))
        assertEquals(emptyList<String>(), c!!.tailnet)
        assertEquals(c, LanCandidates.from(c.toJson()))
        assertNull(LanCandidates.from(JsonValue.parse("""{"port":23019,"hosts":[],"tailnet":["100.64.0.1"]}""")))
    }
}
