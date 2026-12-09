package me.yetone.alma.relay

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test

/** The WebRTC direct framing ([RtcLink]) must match server-go's
 *  rtcdirect.go and iOS's RTCChunks byte for byte. */
class RtcChunksTest {
    private fun roundTrip(kind: Byte, data: ByteArray): RtcChunks.Piece? {
        val a = RtcChunks.Assembler()
        val chunks = RtcChunks.split(kind, data)
        var out: RtcChunks.Piece? = null
        chunks.forEachIndexed { i, c ->
            assertTrue(c.size <= RtcChunks.MAX_BYTES)
            val p = a.push(c)
            if (i < chunks.size - 1) assertNull(p) else out = p
        }
        return out
    }

    @Test fun smallText() {
        val chunks = RtcChunks.split(RtcChunks.TEXT, "hi".toByteArray())
        assertEquals(1, chunks.size)
        assertArrayEquals(byteArrayOf(0x01, 'h'.code.toByte(), 'i'.code.toByte()), chunks[0])
        assertEquals("hi", (roundTrip(RtcChunks.TEXT, "hi".toByteArray()) as RtcChunks.Piece.Text).text)
    }

    @Test fun emptyBinary() {
        val chunks = RtcChunks.split(RtcChunks.BINARY, ByteArray(0))
        assertArrayEquals(byteArrayOf(0x00), chunks.single())
        assertEquals(0, (roundTrip(RtcChunks.BINARY, ByteArray(0)) as RtcChunks.Piece.Binary).data.size)
    }

    @Test fun largeBinarySplitsAndJoins() {
        val data = ByteArray(100_000) { (it % 251).toByte() }
        val chunks = RtcChunks.split(RtcChunks.BINARY, data)
        assertEquals(7, chunks.size)
        assertEquals(0x02.toByte(), chunks.first()[0])
        assertEquals(0x00.toByte(), chunks.last()[0])
        assertArrayEquals(data, (roundTrip(RtcChunks.BINARY, data) as RtcChunks.Piece.Binary).data)
    }

    @Test fun pingBetweenChunks() {
        val a = RtcChunks.Assembler()
        assertNull(a.push(byteArrayOf(0x02, 1, 2)))
        assertArrayEquals(byteArrayOf(7), (a.push(byteArrayOf(0x04, 7)) as RtcChunks.Piece.Ping).data)
        assertArrayEquals(byteArrayOf(1, 2, 3), (a.push(byteArrayOf(0x00, 3)) as RtcChunks.Piece.Binary).data)
        assertTrue(a.push(byteArrayOf(0x05)) is RtcChunks.Piece.Pong)
    }

    @Test fun rejectsBadChunks() {
        val a = RtcChunks.Assembler()
        for (bad in listOf(ByteArray(0), byteArrayOf(0x09))) {
            try {
                a.push(bad)
                fail("took $bad")
            } catch (_: RtcChunks.ChunkError) {
            }
        }
        val b = RtcChunks.Assembler()
        assertNull(b.push(byteArrayOf(0x03, 0x61)))
        try {
            b.push(byteArrayOf(0x00, 1))
            fail("took a binary chunk inside a text message")
        } catch (_: RtcChunks.ChunkError) {
        }
    }
}
