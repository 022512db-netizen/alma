package me.yetone.alma.support

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ViewerPixelsTest {
    @Test fun whatIsSeenIsKept() {
        // A Mac screenshot zoomed in to four times a 1080 px page: every pixel.
        assertEquals(1, ImageCache.pageSample(3096, 2064, 3096))
        // A 48 MP photo: half still has more than the page shows of it.
        assertEquals(1, ImageCache.pageSample(5712, 4284, 4320))
        assertEquals(2, ImageCache.pageSample(8640, 5760, 4320))
    }

    @Test fun nothingTooBigToDraw() {
        for ((w, h) in listOf(1290 to 20_000, 1290 to 60_000, 12_000 to 9_000, 8064 to 6048)) {
            val s = ImageCache.pageSample(w, h, maxOf(w, h))
            assertTrue("$w x $h at 1/$s", w.toLong() / s * (h / s) * 4 <= 100_000_000L)
        }
        // 1290 x 18600 at four bytes each just fits.
        assertEquals(1, ImageCache.pageSample(1290, 18_600, 18_600))
        assertEquals(2, ImageCache.pageSample(1290, 20_000, 20_000))
    }
}
