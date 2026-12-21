package me.yetone.alma.app

import android.content.res.Resources
import android.graphics.BitmapFactory
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.painter.BitmapPainter
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import me.yetone.alma.support.Platform
import kotlin.math.roundToInt

/**
 * App icon artwork at the size it is shown, decoded once per process
 * (PM-388). `painterResource` decodes a bitmap again on every first
 * composition, and the default artwork is a 1024 px PNG: every Settings open
 * decoded all of it for a 24 dp row icon, half the page's first composition.
 */
object AppIconImages {
    private val cache = HashMap<Long, ImageBitmap>()
    /** Bitmaps decoded so far (tests). */
    internal var decodes = 0
        private set

    @Synchronized
    fun get(res: Int, px: Int, resources: Resources = Platform.context.resources): ImageBitmap =
        cache.getOrPut((res.toLong() shl 32) or px.toLong()) { decode(resources, res, px) }

    /** Decoded at the smallest power-of-two step still at least [px] wide. */
    private fun decode(resources: Resources, res: Int, px: Int): ImageBitmap {
        decodes += 1
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeResource(resources, res, bounds)
        var sample = 1
        while (bounds.outWidth / (sample * 2) >= px) sample *= 2
        return BitmapFactory.decodeResource(resources, res, BitmapFactory.Options().apply { inSampleSize = sample }).asImageBitmap()
    }

    /** Off the main thread at launch, the icons the first screens show. */
    fun prewarm(resources: Resources) {
        val density = resources.displayMetrics.density
        fun px(dp: Float) = (dp * density).roundToInt()
        val current = AppIconManager.current
        runCatching {
            get(current.pickerDrawableRes, px(24f), resources)
            get(current.displayDrawableRes(false), px(16f), resources)
            get(current.displayDrawableRes(true), px(16f), resources)
        }
    }
}

/** [AppIconImages] as a painter for an icon shown [size] wide. */
@Composable
fun appIconPainter(res: Int, size: Dp): Painter {
    val px = with(LocalDensity.current) { size.roundToPx() }
    return remember(res, px) { BitmapPainter(AppIconImages.get(res, px)) }
}
