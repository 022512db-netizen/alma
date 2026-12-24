package me.yetone.alma.chat

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.Base64

/** What an attachment's chip keeps of a photo, and a file's size read off its data URL. */
class AttachmentChipTest {
    @Test fun aChipKeepsNoMoreThanItShows() {
        // 1600 x 1200, the most a photo leaves the phone with, for 64 dp at 3x.
        assertEquals(4, AttachmentImage.chipSample(1600, 1200, 192))
        assertEquals(4, AttachmentImage.chipSample(1200, 1600, 192))
        for ((w, h) in listOf(1600 to 1200, 1600 to 400, 1080 to 2400, 500 to 500, 193 to 4000)) {
            val s = AttachmentImage.chipSample(w, h, 192)
            assertTrue("$w x $h / $s still fills the chip", minOf(w, h) / s >= 192)
            assertTrue("$w x $h / $s keeps less than twice it", minOf(w, h) / (s * 2) < 192)
        }
    }

    @Test fun aSmallPictureIsLeftWhole() {
        assertEquals(1, AttachmentImage.chipSample(100, 80, 192))
        assertEquals(1, AttachmentImage.chipSample(300, 300, 192))
    }

    @Test fun bytesAreCountedWithoutUnpacking() {
        for (n in listOf(0, 1, 2, 3, 4, 1000, 1001, 1002)) {
            val url = "data:text/plain;base64," + Base64.getEncoder().encodeToString(ByteArray(n) { it.toByte() })
            assertEquals(n, AttachmentImage.bytesIn(url))
        }
    }
}
