package me.yetone.alma.relay

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class InnerFrameCompressTest {
    @Test
    fun roundTripsCompressedWmsgText() {
        val big = """{"type":"snapshot","items":[""" +
            """{"id":"1","text":"hello relay android"},""".repeat(80) +
            """{"id":"end"}]}"""
        val plain = InnerFrame.encode(listOf("t" to "wmsg", "id" to "w1"), binary = true, textPayload = big, compress = false)
        val packed = InnerFrame.encode(listOf("t" to "wmsg", "id" to "w1"), binary = true, textPayload = big, compress = true)
        assertTrue("expected strong compression: ${packed.size} vs ${plain.size}", packed.size < plain.size / 3)
        val decoded = InnerFrame.decode(packed)!!
        assertEquals(big, decoded.textPayload)
        assertEquals(1, decoded.header["z"]?.int)
    }

    @Test
    fun skipsSmallAndJpegFrames() {
        val small = InnerFrame.encode(listOf("t" to "wmsg", "id" to "w1"), binary = true, textPayload = "a".repeat(500), compress = true)
        assertFalse(String(small, Charsets.UTF_8).contains("\"z\":1"))
        val jpeg = """{"type":"frame","data":"${"A".repeat(4096)}"}"""
        val jpegPacked = InnerFrame.encode(listOf("t" to "wmsg", "id" to "w1"), binary = true, textPayload = jpeg, compress = true)
        assertFalse(String(jpegPacked, Charsets.UTF_8).contains("\"z\":1"))
    }

    @Test
    fun rejectsOversizedDecompressedFrame() {
        val raw = "X".repeat(8192).toByteArray(Charsets.UTF_8)
        val packed = InnerFrame.deflateRaw(raw)!!
        assertThrows(RelayError.Crypto::class.java) {
            InnerFrame.inflateRaw(packed, 0, packed.size, 1024)
        }
    }
}
