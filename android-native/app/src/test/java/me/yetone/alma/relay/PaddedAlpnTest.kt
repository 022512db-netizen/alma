package me.yetone.alma.relay

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

// The relay's ClientHello must span two TCP segments (Discord: starryard):
// Android's own hello is about 300 bytes, a segment carries up to 1460.
class PaddedAlpnTest {
    @Test
    fun helloPassesOneSegment() {
        val names = WsLink.PADDED_ALPN
        assertEquals("http/1.1", names.first())
        assertTrue(names.all { it.isNotEmpty() && it.length <= 127 && it.all { c -> c.code in 0x21..0x7e } })
        assertEquals(names.size, names.toSet().size)
        val hello = 300 + WsLink.alpnExtensionBytes(names)
        assertTrue("hello $hello bytes", hello > 1460 + 150)
        // Well under TLS's 16 KB record and the 64 KB extension block.
        assertTrue(hello < 4000)
    }

    // Conscrypt hands the names to BoringSSL as one length-prefixed byte
    // array and reads each length back as a signed byte; a name over 127
    // bytes reads negative and the handshake fails ("Protocol has invalid
    // length (-26 at position 9)", Android 6.58/6.59).
    @Test
    fun namesSurviveConscryptsSignedLengths() {
        val names = WsLink.PADDED_ALPN
        val wire = java.io.ByteArrayOutputStream()
        for (n in names) {
            val b = n.toByteArray(Charsets.US_ASCII)
            wire.write(b.size)
            wire.write(b)
        }
        val bytes = wire.toByteArray()
        var i = 0
        val back = mutableListOf<String>()
        while (i < bytes.size) {
            val len = bytes[i].toInt() // signed, as Conscrypt reads it
            assertTrue("length $len at $i", len > 0 && len <= bytes.size - i - 1)
            back += String(bytes, i + 1, len, Charsets.US_ASCII)
            i += 1 + len
        }
        assertEquals(names.toList(), back)
    }
}
