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

    @Test fun anOlderMacHasNoTailnet() {
        val c = LanCandidates.from(JsonValue.parse("""{"port":23019,"hosts":["mac.local"]}"""))
        assertEquals(emptyList<String>(), c!!.tailnet)
        assertEquals(c, LanCandidates.from(c.toJson()))
        assertNull(LanCandidates.from(JsonValue.parse("""{"port":23019,"hosts":[],"tailnet":["100.64.0.1"]}""")))
    }
}
