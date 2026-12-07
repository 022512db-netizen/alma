package me.yetone.alma.relay

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class StreamedBodiesFrameTest {
    @Test
    fun constantsMatchWireContract() {
        assertEquals("sb", InnerFrame.STREAMED_BODIES_FIELD)
        assertEquals(256 * 1024, RelayTunnel.STREAM_BODY_THRESHOLD)
        assertEquals(64 * 1024, RelayTunnel.BODY_CHUNK_BYTES)
        assertEquals(1024 * 1024, RelayTunnel.BODY_WINDOW_BYTES)
        assertEquals(30_000L, RelayTunnel.RETIRED_DRAIN_TIMEOUT)
    }

    @Test
    fun hbodyBinaryAndJsonRoundTrip() {
        val chunk = ByteArray(1024) { (it * 31).toByte() }
        val bin = InnerFrame.encode(listOf("t" to "hbody", "id" to "h7"), binary = true, bytes = chunk)
        val decBin = InnerFrame.decode(bin)!!
        assertEquals("hbody", decBin.header["t"]?.string)
        assertEquals("h7", decBin.header["id"]?.string)
        assertArrayEquals(chunk, decBin.bytes)

        val json = InnerFrame.encode(listOf("t" to "hbody", "id" to "h7"), binary = false, bytes = chunk)
        val decJson = InnerFrame.decode(json)!!
        assertEquals("hbody", decJson.header["t"]?.string)
        assertArrayEquals(chunk, Base64URL.decode(decJson.header["b"]?.string!!))

        val req = InnerFrame.encode(
            listOf("t" to "hreq", "id" to "h7", "method" to "POST", "path" to "/upload", "stream" to true),
            binary = true,
        )
        val decReq = InnerFrame.decode(req)!!
        assertTrue(decReq.header["stream"]?.bool == true)
    }
}
