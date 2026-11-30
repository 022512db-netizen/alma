package me.yetone.alma.artifacts

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameMillis
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import kotlin.math.pow

/** Where a touch-mode tap landed. With no pointer on the picture, a tap had
 *  nothing to show for itself: the finger covers the spot, and the Mac may
 *  take a moment to answer. A ring blooms and fades on the very point that
 *  was clicked (as on iOS, ScreenTapMark.swift). */
internal data class ScreenTapMark(
    /** On the Mac's display, in its points. */
    val page: Offset,
    /** A right click (long press) draws a double ring. */
    val secondary: Boolean = false,
    val born: Long = System.currentTimeMillis(),
    val id: Long = System.nanoTime(),
) {
    companion object { const val LIFE_MS = 320L }
}

/** The rings over the stage. `perPoint` takes a page point to dp in the box. */
@Composable
internal fun ScreenTapMarks(marks: List<ScreenTapMark>, perPoint: Float, offset: Offset, modifier: Modifier = Modifier, perPointDown: Float? = null) {
    val now = remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(marks) {
        while (marks.isNotEmpty()) withFrameMillis { now.longValue = System.currentTimeMillis() }
    }
    Canvas(modifier.fillMaxSize()) {
        for (mark in marks) {
            val t = ((now.longValue - mark.born).toFloat() / ScreenTapMark.LIFE_MS).coerceIn(0f, 1f)
            // Strong ease-out: there at once, then settling.
            val e = 1f - (1f - t).pow(3)
            val c = Offset((mark.page.x * perPoint + offset.x) * density, (mark.page.y * (perPointDown ?: perPoint) + offset.y) * density)
            val alpha = 1f - t
            val r = (10f + 10f * e) * density
            drawCircle(Color.White.copy(alpha = 0.9f * alpha), radius = 4.5f * (1f - t) * density, center = c)
            for (ring in if (mark.secondary) listOf(r, r + 6f * density) else listOf(r)) {
                // A dark halo under the white ring keeps it seen on light and dark windows alike.
                drawCircle(Color.Black.copy(alpha = 0.35f * alpha), radius = ring, center = c, style = Stroke(4f * density))
                drawCircle(Color.White.copy(alpha = 0.95f * alpha), radius = ring, center = c, style = Stroke(2f * density))
            }
        }
    }
}
