// Images that live on the Mac: fetched through the backend so gallery-cache
// URLs resolve over the tunnel, with a small in-memory cache.
// Port of Support/RemoteImage.swift.

package me.yetone.alma.support

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.LocalLightbox
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Sys
import me.yetone.alma.design.Theme
import me.yetone.alma.design.pressable
import me.yetone.alma.networking.AlmaApi

/** Main-thread image cache (Swift: `@MainActor final class ImageCache`). */
object ImageCache {
    private val images = HashMap<String, Bitmap>()
    private val inflight = HashMap<String, CompletableDeferred<Bitmap?>>()

    /** Call from the main thread (composition coroutines run there). */
    suspend fun image(url: String, api: AlmaApi?): Bitmap? {
        images[url]?.let { return it }
        inflight[url]?.let { return it.await() }
        val task = CompletableDeferred<Bitmap?>()
        inflight[url] = task
        val img = try {
            if (api == null) null else {
                val data = api.imageData(url)
                val screen = screenPixels()
                withContext(Dispatchers.Default) { decode(data, screen) }
            }
        } catch (e: kotlinx.coroutines.CancellationException) {
            task.complete(null)
            inflight.remove(url)
            throw e
        } catch (_: Throwable) {
            null
        }
        task.complete(img)
        inflight.remove(url)
        if (img != null) {
            if (images.size > 60) images.clear()
            images[url] = img
        }
        return img
    }

    /** Synchronous peek, so a re-composed row shows a cached image without a placeholder frame. */
    fun cached(url: String): Bitmap? = images[url]

    /** Enough for a sharp lightbox and a 260 dp bubble (Swift: `displayPixels`). */
    const val DISPLAY_PIXELS = 1600
    /** The tallest a chat image is drawn, in dp (RemoteImage's default). */
    const val DISPLAY_HEIGHT_DP = 260

    private fun screenPixels(): Pair<Int, Int> {
        val m = android.content.res.Resources.getSystem().displayMetrics
        return Pair(maxOf(m.widthPixels, m.heightPixels), (DISPLAY_HEIGHT_DP * m.density).toInt())
    }

    /**
     * Longest side to keep of a w x h picture: as many pixels as it can be
     * drawn with — up to `tall` high and the screen's width — never fewer
     * than `floor`, never more than it has. Port of Swift `chatPixels`.
     */
    fun chatPixels(w: Int, h: Int, floor: Int, screenLong: Int, tall: Int): Int {
        if (w <= 0 || h <= 0) return floor
        val drawn = if (w > h) minOf(screenLong, (tall.toLong() * w / h).toInt()) else tall
        return minOf(maxOf(floor, drawn), maxOf(w, h))
    }

    /** Power-of-two decode subsampling that still leaves twice `target` to filter down from. */
    fun sampleSize(long: Int, target: Int): Int {
        var s = 1
        while (long / (s * 2) >= target * 2) s *= 2
        return s
    }

    /**
     * Decoded off the main thread at the size it's shown. Drawing a 3000 px
     * screenshot into a ~950 px bubble left the shrinking to the GPU's
     * bilinear sampler, which skips texels past 2x: text came out grainy
     * ("docs" read as "dacs"). Here it's halved with filtering until it
     * fits, and mipmapped for whatever the draw still shrinks.
     */
    internal fun decode(data: ByteArray, screen: Pair<Int, Int>): Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(data, 0, data.size, bounds)
        val w = bounds.outWidth
        val h = bounds.outHeight
        val target = chatPixels(w, h, DISPLAY_PIXELS, screen.first, screen.second)
        val opts = BitmapFactory.Options().apply { inSampleSize = sampleSize(maxOf(w, h), target) }
        var bmp = BitmapFactory.decodeByteArray(data, 0, data.size, opts) ?: return null
        while (true) {
            val long = maxOf(bmp.width, bmp.height)
            if (long <= target) break
            val f = maxOf(0.5, target.toDouble() / long)
            val next = Bitmap.createScaledBitmap(
                bmp,
                maxOf(1, Math.round(bmp.width * f).toInt()),
                maxOf(1, Math.round(bmp.height * f).toInt()),
                true,
            )
            if (next !== bmp) bmp.recycle()
            bmp = next
        }
        bmp.setHasMipMap(true)
        return bmp
    }
}

@Composable
fun RemoteImage(url: String, maxHeight: Dp = 260.dp) {
    val app = LocalApp.current
    val lightbox = LocalLightbox.current
    var image by remember(url) { mutableStateOf(ImageCache.cached(url)) }
    var failed by remember(url) { mutableStateOf(false) }

    val img = image
    if (img != null) {
        Image(
            img.asImageBitmap(),
            contentDescription = null,
            contentScale = ContentScale.Fit,
            modifier = Modifier
                .heightIn(max = maxHeight)
                .aspectRatio(img.width.toFloat() / img.height.coerceAtLeast(1), matchHeightConstraintsFirst = true)
                .clip(RoundedCornerShape(14.dp))
                .semantics { contentDescription = "Image"; onClick("Opens full screen") { lightbox?.show(img, url); true } }
                .pressable { lightbox?.show(img, url) },
        )
    } else {
        Box(
            Modifier.size(160.dp, 120.dp).clip(RoundedCornerShape(14.dp)).background(Theme.Surface.code),
            contentAlignment = Alignment.Center,
        ) {
            if (failed) Sym("photo", 17.dp, Sys.tertiaryLabel) else Spinner()
        }
    }

    LaunchedEffect(url) {
        image = ImageCache.image(url, app?.api)
        failed = image == null
    }
}
