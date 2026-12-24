// The words of a reply being written come up: each step's letters fade in
// over a few steps instead of standing there at once. A text keeps what it
// had when (Growth); the fade is drawn over it on the writing's own steps
// (chat/PacedText.kt) and lays nothing out.

package me.yetone.alma.markdown

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.text.TextLayoutResult

/** The time of a reply's last step, in milliseconds; 0 before the first. */
@Stable
class WritingClock {
    var now by mutableLongStateOf(0L)

    /** [now], for composing: only what draws follows the steps. */
    val peek: Long get() = Snapshot.withoutReadObservation { now }

    /** This clock for a reply that is [writing] or was since its row was
     *  made; none for one that stood already, whose texts then need no fade. */
    fun during(writing: Boolean): WritingClock? = takeIf { writing || peek > 0L }
}

/** The clock of the reply this text is in, while it is being written. */
val LocalWritingClock = compositionLocalOf<WritingClock?> { null }

/** Which letters of a text came when, for as long as they are coming up. */
internal class Growth {
    private val from = IntArray(KEPT)
    private val until = IntArray(KEPT)
    private val at = LongArray(KEPT)
    private var length = -1
    var count = 0
        private set

    /** The text is [n] long at [now]. What it had when it was first seen
     *  before any step stands already (a row the list built again). */
    fun grew(n: Int, now: Long) {
        if (length < 0) length = if (now == 0L) n else 0
        if (n < length) {
            while (count > 0 && from[count - 1] >= n) count--
            if (count > 0) until[count - 1] = minOf(until[count - 1], n)
        } else if (n > length) {
            if (count > 0 && at[count - 1] == now) until[count - 1] = n
            else {
                if (count == KEPT) drop(1)
                from[count] = length
                until[count] = n
                at[count] = now
                count++
            }
        }
        length = n
    }

    /** Forgets the letters that are up by [now]. */
    fun settle(now: Long) {
        var k = 0
        while (k < count && level(k, now) >= 1f) k++
        if (k > 0) drop(k)
    }

    fun from(k: Int) = from[k]
    fun until(k: Int) = until[k]

    /** How far up piece [k] is: some of it shows in the step that wrote it. */
    fun level(k: Int, now: Long): Float {
        val t = ((now - at[k] + STEP_MS).toFloat() / FADE_MS).coerceIn(0f, 1f)
        return 1f - (1f - t) * (1f - t)
    }

    private fun drop(k: Int) {
        for (i in k until count) {
            from[i - k] = from[i]
            until[i - k] = until[i]
            at[i - k] = at[i]
        }
        count -= k
    }

    companion object {
        /** A letter is up this long after it was written. */
        const val FADE_MS = 240L
        private const val STEP_MS = 33L
        /** More steps than a fade has. */
        private const val KEPT = 10
    }
}

/** The newest of a text's [length] letters fade in while its reply is being
 *  written; [layout] is the text's, in this modifier's own coordinates. */
@Composable
internal fun Modifier.comingUp(length: Int, layout: () -> TextLayoutResult?): Modifier {
    val clock = LocalWritingClock.current ?: return this
    val growth = remember(clock) { Growth() }
    growth.grew(length, clock.peek)
    return drawWithContent { drawComingUp(growth, clock, layout) }
}

private fun ContentDrawScope.drawComingUp(growth: Growth, clock: WritingClock, layout: () -> TextLayoutResult?) {
    // Only a text with letters coming up follows the clock.
    if (growth.count == 0) return drawContent()
    val now = clock.now
    growth.settle(now)
    val l = layout()
    val length = l?.layoutInput?.text?.length ?: 0
    if (l == null || growth.count == 0 || growth.from(0) >= length) return drawContent()
    val scope = this
    val top = l.getLineTop(l.getLineForOffset(growth.from(0)))
    // What is drawn beside the words (a mark's outset) is not cut off.
    val beside = size.width
    if (top > 0f) clipRect(-beside, -beside, size.width + beside, top) { scope.drawContent() }
    val coming = Rect(-beside, top, size.width + beside, maxOf(size.height, l.size.height.toFloat()) + l.getLineBottom(0))
    drawIntoCanvas { canvas ->
        canvas.saveLayer(coming, Paint())
        clipRect(coming.left, coming.top, coming.right, coming.bottom) { scope.drawContent() }
        for (k in 0 until growth.count) {
            val a = growth.from(k)
            val b = growth.until(k).coerceAtMost(length)
            if (a < b) drawPath(l.getPathForRange(a, b), Color.Black, alpha = 1f - growth.level(k, now), blendMode = BlendMode.DstOut)
        }
        canvas.restore()
    }
}
