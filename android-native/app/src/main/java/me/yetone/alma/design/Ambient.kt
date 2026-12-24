// Motion nobody asked for: the marks that say something is at work (a
// spinner, a breathing dot, the shimmer over a running tool). They run for as
// long as the work does, so what they cost is what Alma costs while you wait.
//
// Left to themselves each redraws the window at the screen's rate, 120 times
// a second, or at its own lower rate but on frames of its own: eight agents
// at 25 a second, begun at different moments, still had the window drawn
// some hundred times a second. Here they share one beat, so however many are
// up, they are drawn on the same frames (postmortem 431).

package me.yetone.alma.design

import androidx.compose.animation.core.withInfiniteAnimationFrameNanos
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.LongState
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.MotionDurationScale
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlin.math.abs

/** How often a mark steps. [restMs]: how long its loop sleeps after a step,
 *  so the frames it skips don't wake the app; a little short of the next. */
enum class Ambient(internal val restMs: Long) {
    /** 60 a second, for what moves: a spinner, a sweep (postmortem 371: at
     *  30 it steps beside text scrolling at 120). */
    Move(9),

    /** 30 a second, for what only fades: a breath over a second or more
     *  changes by less than the eye can tell between two of these. */
    Fade(25),
}

/** The beat every mark steps on. The main thread's only. */
internal class AmbientBeat {
    private var moveAt = 0L
    private var fadeAt = 0L

    /** Whether a mark steps on the frame at [t] (nanos). Every mark asking on
     *  a frame gets the same answer, and a fade steps only where a move may.
     *  A clock that went back (another window's, a test's) starts anew. */
    fun take(step: Ambient, t: Long): Boolean = when (step) {
        Ambient.Move -> when {
            t == moveAt -> true
            t - moveAt in 0 until Motion.FRAME_60_NANOS -> false
            else -> { moveAt = t; true }
        }
        Ambient.Fade -> when {
            t == fadeAt -> true
            t - fadeAt in 0 until FRAME_30_NANOS -> false
            !take(Ambient.Move, t) -> false
            else -> { fadeAt = t; true }
        }
    }

    private companion object {
        /** A little under 1/30 s, so the 4th of four 8.3 ms vsyncs passes. */
        const val FRAME_30_NANOS = 31_000_000L
    }
}

private val beat = AmbientBeat()

/** [onFrame] on the next frame marks of this [step] are drawn on. */
suspend fun ambientFrame(step: Ambient, onFrame: (Long) -> Unit) {
    while (!withInfiniteAnimationFrameNanos { t -> beat.take(step, t).also { if (it) onFrame(t) } }) Unit
}

/**
 * The same for what comes to an end by itself, words being written out: it
 * steps on the frames the marks are drawn on instead of asking for frames of
 * its own between them (postmortem 436). Unlike a mark it is something a
 * Compose test waits for.
 */
suspend fun beatFrame(step: Ambient, onFrame: (Long) -> Unit) {
    while (!withFrameNanos { t -> beat.take(step, t).also { if (it) onFrame(t) } }) Unit
}

/** [onFrame] with the frame's time, on every step for as long as the caller lives. */
suspend fun ambientFrames(step: Ambient, onFrame: (Long) -> Unit): Nothing {
    while (true) {
        ambientFrame(step, onFrame)
        delay(step.restMs)
    }
}

/**
 * Nanoseconds since this mark began, stepping with every other mark; 0 while
 * not [running]. Read it where the mark is drawn (a draw or layer block):
 * read in composition, it recomposes on every step. Follows the system's
 * animation speed, and holds at 0 while that is off, as Compose's own
 * infinite animations do.
 */
@Composable
fun rememberAmbient(step: Ambient, running: Boolean = true): LongState {
    val at = remember { mutableLongStateOf(0L) }
    LaunchedEffect(step, running) {
        at.longValue = 0L
        if (!running) return@LaunchedEffect
        val speed = currentCoroutineContext()[MotionDurationScale]
        var last = 0L
        while (true) {
            val scale = speed?.scaleFactor ?: 1f
            if (scale <= 0f) {
                at.longValue = 0L
                last = 0L
                snapshotFlow { speed?.scaleFactor ?: 1f }.first { it > 0f }
                continue
            }
            ambientFrame(step) { t ->
                if (last != 0L) at.longValue += ((t - last) / scale).toLong()
                last = t
            }
            delay(step.restMs)
        }
    }
    return at
}

/** Where a loop of [ms] is at [nanos]: 0 up to 1, then from 0 again. */
fun ambientLoop(nanos: Long, ms: Int): Float {
    val whole = ms * 1_000_000L
    return (nanos % whole).toFloat() / whole
}

/** There and back, [ms] each way: 0 up to 1, down to 0. */
fun ambientSwing(nanos: Long, ms: Int): Float = 1f - abs(2f * ambientLoop(nanos, 2 * ms) - 1f)
