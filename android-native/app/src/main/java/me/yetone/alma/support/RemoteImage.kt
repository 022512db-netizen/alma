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
                withContext(Dispatchers.Default) { BitmapFactory.decodeByteArray(data, 0, data.size) }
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
