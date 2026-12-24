package me.yetone.alma.chat

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import androidx.activity.ComponentActivity
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.test.TouchInjectionScope
import androidx.compose.ui.test.doubleClick
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTouchInput
import androidx.test.ext.junit.runners.AndroidJUnit4
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.runBlocking
import me.yetone.alma.design.ProvideGlass
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.ImageCache
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.ByteArrayOutputStream

/** The viewer's pages follow the finger and hold no more pixels than they
 *  show (postmortem 455). */
@RunWith(AndroidJUnit4::class)
class ImageViewerPagesTest {
    @get:Rule val rule = createAndroidComposeRule<ComponentActivity>()
    private var dismissed by mutableIntStateOf(0)

    /** Pictures by the number in their path, held back while [gate] is closed. */
    private class Pictures(val size: (Int) -> Pair<Int, Int>, var gate: CompletableDeferred<Unit>? = null) : Backend {
        override val displayName = "test"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            gate?.await()
            val n = Regex("p(\\d+)").find(path)!!.groupValues[1].toInt()
            return HttpResponse(200, mapOf("content-type" to "image/png"), png(size(n).first, size(n).second))
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> = error("no")
        override suspend fun socket(path: String): BackendSocket = error("no")
        override suspend fun shutdown() {}
    }

    private fun show(n: Int, at: Int, small: Bitmap, pictures: Pictures) {
        val urls = (0 until n).map { "/api/files/p$it.png" }
        val item = Lightbox.Item(image = small, url = urls[at], urls = urls)
        val api = AlmaApi(pictures)
        rule.setContent { ProvideGlass { ImageLightboxView(item, dismiss = { dismissed++ }, api = api) } }
        rule.waitForIdle()
    }

    private fun touch(block: TouchInjectionScope.() -> Unit) = rule.onRoot().performTouchInput(block)
    private fun flick(left: Boolean = true) = touch {
        val (a, b) = if (left) 0.8f to 0.3f else 0.3f to 0.8f
        down(Offset(width * a, centerY))
        for (i in 1..5) moveTo(Offset(width * (a + (b - a) * i / 5), centerY), 12)
        up()
    }
    private fun at(page: Int, of: Int) = rule.onNodeWithContentDescription("Image $page of $of").assertExists()
    private fun picture() = rule.onNodeWithContentDescription("Image").fetchSemanticsNode().let { it.layoutInfo.coordinates }.let { c ->
        val a = c.localToRoot(Offset.Zero)
        val b = c.localToRoot(Offset(c.size.width.toFloat(), c.size.height.toFloat()))
        a to b
    }
    private fun wide() = picture().let { (a, b) -> b.x - a.x }

    @Test fun aSecondSwipeBeforeTheFirstHasSettledTurnsAnotherPage() {
        show(6, 0, bitmap(800, 600), Pictures({ 800 to 600 }))
        at(1, 6)
        rule.mainClock.autoAdvance = false
        flick(); rule.mainClock.advanceTimeBy(48)
        flick(); rule.mainClock.advanceTimeBy(48)
        flick()
        rule.mainClock.autoAdvance = true
        rule.waitForIdle()
        at(4, 6)
        val (a, b) = picture()
        val w = rule.onRoot().fetchSemanticsNode().size.width
        assertEquals("at rest in the middle", w / 2f, (a.x + b.x) / 2, 1f)
        flick(left = false); rule.waitForIdle()
        at(3, 6)
    }

    @Test fun aFingerTakesThePagesWhereTheyAre() {
        show(3, 0, bitmap(800, 600), Pictures({ 800 to 600 }))
        rule.mainClock.autoAdvance = false
        flick(); rule.mainClock.advanceTimeBy(64)
        val before = picture().first.x
        assertTrue("still coming in", before > 20f)
        touch { down(center); moveBy(Offset(-24f, 0f), 8) }
        rule.mainClock.advanceTimeByFrame()
        val after = picture().first.x
        assertTrue("$before to $after", after < before && before - after < 200f)
        touch { up() }
        rule.mainClock.autoAdvance = true
        rule.waitForIdle()
        at(2, 3)
    }

    @Test fun theLastPageHoldsBack() {
        show(2, 1, bitmap(800, 600), Pictures({ 800 to 600 }))
        flick(); rule.waitForIdle()
        at(2, 2)
        assertEquals(0, dismissed)
    }

    @Test fun aPinchGoesOnAsTheSharpPictureComesIn() {
        val gate = CompletableDeferred<Unit>()
        show(1, 0, bitmap(800, 600), Pictures({ 3200 to 2400 }, gate))
        val rest = wide()
        touch {
            down(0, center - Offset(100f, 0f)); down(1, center + Offset(100f, 0f))
            updatePointerTo(0, center - Offset(150f, 0f)); updatePointerTo(1, center + Offset(150f, 0f)); move()
        }
        rule.waitForIdle()
        assertEquals(1.5f, wide() / rest, 0.05f)
        gate.complete(Unit)
        Thread.sleep(600)
        rule.waitForIdle()
        touch { updatePointerTo(0, center - Offset(250f, 0f)); updatePointerTo(1, center + Offset(250f, 0f)); move() }
        rule.waitForIdle()
        assertEquals(2.5f, wide() / rest, 0.05f)
        touch { up(0); up(1) }
        rule.waitForIdle()
        assertEquals(2.5f, wide() / rest, 0.05f)
    }

    @Test fun aVeryLongPictureZoomsIn() {
        show(1, 0, bitmap(155, 2400), Pictures({ 1290 to 20_000 }))
        val rest = wide()
        touch { doubleClick(center) }
        rule.waitForIdle()
        Thread.sleep(1_500)
        rule.waitForIdle()
        assertEquals(2.5f, wide() / rest, 0.05f)
        // Panned to its end and back out, drawn all the while.
        repeat(3) { touch { down(center); repeat(10) { moveBy(Offset(0f, -80f), 8) }; up() }; rule.waitForIdle() }
        touch { doubleClick(center) }
        rule.waitForIdle()
        assertEquals(1f, wide() / rest, 0.02f)
    }

    @Test fun aPullClosesIt() {
        show(3, 1, bitmap(800, 600), Pictures({ 800 to 600 }))
        touch { down(center); repeat(8) { moveBy(Offset(2f, 70f), 8) }; up() }
        rule.waitForIdle()
        assertEquals(1, dismissed)
    }

    @Test fun aPageHoldsWhatItShows() {
        val sent = png(3096, 2064)
        val rest = ImageCache.decodePage(sent, 1080, 2424, 1f, null)!!
        assertEquals(1080 to 720, rest.width to rest.height)
        assertEquals(Bitmap.Config.HARDWARE, rest.config)
        val near = ImageCache.decodePage(sent, 1080, 2424, 4f, rest)!!
        assertEquals(3096 to 2064, near.width to near.height)
        assertNull("has them all already", ImageCache.decodePage(sent, 1080, 2424, 4f, near))
        val long = ImageCache.decodePage(png(1290, 20_000), 1080, 2424, 4f, null)
        assertNotNull(long)
        assertTrue("${long!!.width} x ${long.height}", long.height >= 9_600 && long.width.toLong() * long.height * 4 < 100L shl 20)
    }

    /** The chat's copy, larger than the page: brought to the page's size, and left to the chat whole. */
    @Test fun aPhotoNotSentYetOpensSharpWithNoComputer() = runBlocking<Unit> {
        val url = "data:image/png;base64," + java.util.Base64.getEncoder().encodeToString(png(1600, 1200))
        val chip = bitmap(400, 300)
        assertEquals(1080, me.yetone.alma.support.ImageCache.page(url, null, 1080, 2424, have = chip)?.width)
        assertEquals(1600, me.yetone.alma.support.ImageCache.fullImage(url, null)?.width)
    }

    @Test fun theChatsCopyIsBroughtToThePagesSize() = runBlocking<Unit> {
        val api = AlmaApi(Pictures({ 3096 to 2064 }))
        val chats = bitmap(1600, 1067)
        val page = ImageCache.page("/api/files/p0.png", api, 1080, 2424, have = chats)!!
        assertEquals(1080 to 720, page.width to page.height)
        assertEquals(Bitmap.Config.HARDWARE, page.config)
        assertTrue("still the chat's", !chats.isRecycled)
        assertNull("the page's own size already", ImageCache.page("/api/files/p0.png", api, 1080, 2424, have = page))
        assertNull(ImageCache.page("/api/files/p0.png", api, 1080, 2424, have = bitmap(1080, 720)))
        assertEquals(3096, ImageCache.page("/api/files/p0.png", api, 1080, 2424, 4f, page)!!.width)
    }

    private companion object {
        fun bitmap(w: Int, h: Int): Bitmap = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888).also {
            val c = Canvas(it)
            c.drawColor(0xFF3355AA.toInt())
            val p = Paint().apply { color = 0xFFFFFFFF.toInt(); strokeWidth = 4f }
            for (y in 0..h step 100) c.drawLine(0f, y.toFloat(), w.toFloat(), y.toFloat(), p)
        }
        fun png(w: Int, h: Int): ByteArray = ByteArrayOutputStream().also { o -> bitmap(w, h).run { compress(Bitmap.CompressFormat.PNG, 100, o); recycle() } }.toByteArray()
    }
}
