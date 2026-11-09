package me.yetone.alma.support

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.ByteArrayOutputStream

@RunWith(AndroidJUnit4::class)
class ChatImageDecodeTest {
    private fun png(w: Int, h: Int): ByteArray {
        val b = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
        val c = Canvas(b)
        c.drawColor(Color.WHITE)
        c.drawText("View docs 180k", 40f, 200f, Paint().apply { textSize = 64f; isAntiAlias = true })
        return ByteArrayOutputStream().also { b.compress(Bitmap.CompressFormat.PNG, 100, it) }.toByteArray()
    }

    @Test fun aWideScreenshotDecodesAtTheSizeItIsShown() {
        val out = ImageCache.decode(png(3096, 1042), Pair(2424, 682))!!
        assertEquals(2026, out.width)
        assertEquals(682, out.height)
        assertTrue(out.hasMipMap())
    }

    @Test fun aBigPhotoComesDownToTheFloor() {
        val out = ImageCache.decode(png(8000, 6000), Pair(2424, 682))!!
        assertEquals(1600, out.width)
        assertEquals(1200, out.height)
    }

    @Test fun aSmallPictureIsLeftAlone() {
        val out = ImageCache.decode(png(800, 600), Pair(2424, 682))!!
        assertEquals(800, out.width)
    }
}
