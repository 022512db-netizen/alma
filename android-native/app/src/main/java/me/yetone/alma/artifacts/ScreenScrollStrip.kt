package me.yetone.alma.artifacts

import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue

/** The scrollbar under the computer's pointer, as the computer reads it
 *  (`scroll_info`): where it stands and how much of the content shows. */
data class ScreenScrollInfo(
    /** 0 at the top, 1 at the bottom. */
    val value: Double,
    /** The share of the content in view (0…1); null when the app doesn't say. */
    val visible: Double?,
) {
    companion object {
        fun of(value: Double, visible: Double?) =
            ScreenScrollInfo(value.coerceIn(0.0, 1.0), visible?.coerceIn(0.0, 1.0))

        /** Null for `{type:'scroll_info'}` alone (no scrollbar under the
         *  pointer), or for content that fits. */
        fun from(json: JsonValue): ScreenScrollInfo? {
            val v = json["value"]?.double?.takeIf { it.isFinite() } ?: return null
            val visible = json["visible"]?.double?.takeIf { it.isFinite() && it > 0 }
            if (visible != null && visible >= 0.999) return null
            return of(v, visible)
        }
    }
}

/** Where the strip's thumb sits for a scroller, and the value a finger
 *  puts it at: the computer's scrollbar drawn on the phone's track at the
 *  same proportions. */
data class ScrollThumbGeometry(val track: Float, val thumb: Float) {
    /** The room the thumb moves in. */
    val travel: Float get() = maxOf(track - thumb, 0f)

    /** The thumb's top edge for `value`. */
    fun top(value: Double): Float = travel * value.coerceIn(0.0, 1.0).toFloat()

    /** `y` falls on the thumb at `value`, with a little room either side. */
    fun onThumb(y: Float, value: Double, slop: Float = 6f): Boolean {
        val t = top(value)
        return y >= t - slop && y <= t + thumb + slop
    }

    /** The value that puts the thumb's top at `top`. */
    fun valueForTop(top: Float): Double =
        if (travel <= 0f) 0.0 else (top / travel).coerceIn(0f, 1f).toDouble()

    /** Where along the thumb a finger landing at `y` holds it: where it
     *  touched, or — on the empty track — its middle, so the thumb jumps
     *  there and follows from there. */
    fun grab(y: Float, value: Double): Float =
        if (onThumb(y, value)) (y - top(value)).coerceIn(0f, thumb) else thumb / 2

    /** The value for a finger at `y` holding the thumb `grab` from its top. */
    fun value(finger: Float, grab: Float): Double = valueForTop(finger - grab)

    companion object {
        const val MIN_THUMB = 28f
        /** A scroller that doesn't say how much shows: a thumb this share long. */
        const val UNKNOWN_SHARE = 0.12f

        fun of(track: Float, visible: Double?): ScrollThumbGeometry {
            val t = maxOf(track, 0f)
            val share = visible?.toFloat() ?: UNKNOWN_SHARE
            return ScrollThumbGeometry(t, (t * share).coerceAtLeast(MIN_THUMB).coerceAtMost(t))
        }
    }
}

/**
 * Mouse mode's scroll strip along a trackpad's (or the picture's) right
 * edge, as on iOS (Discord: 羡鱼).
 *
 * Over a scroll area whose scrollbar the computer can read, it is that
 * scrollbar: the thumb as long as the share of the content in view and
 * where the content stands; drag the thumb, or touch the empty track to
 * jump there and drag on. Anywhere else it is a trackpad's edge one finger
 * slides on to scroll at the pointer. Hidden at rest: it shows under a
 * finger, and for a moment after the content scrolls.
 *
 * `k`: the computer's points per dp of finger travel at the picture's scale.
 */
@Composable
internal fun ScreenScrollStrip(live: ScreenLiveModel, k: Float, modifier: Modifier = Modifier) {
    val info = live.scrollInfo
    var active by remember { mutableStateOf(false) }
    /** The thumb's place while a finger holds it (and a moment after): the
     *  phone's own, not the computer's echo arriving behind it. */
    var held by remember { mutableStateOf<Double?>(null) }
    var flashed by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    var fade by remember { mutableStateOf<Job?>(null) }
    var letGo by remember { mutableStateOf<Job?>(null) }
    val kS = rememberUpdatedState(k)

    fun flash() {
        flashed = true
        fade?.cancel()
        fade = scope.launch {
            delay(1200)
            flashed = false
        }
    }

    // The computer's content moved on its own (a wheel, the keys): its
    // scrollbar shows a moment, as an overlay scrollbar does.
    var lastValue by remember { mutableStateOf(info?.value) }
    LaunchedEffect(info?.value) {
        val old = lastValue
        lastValue = info?.value
        if (old != null && info != null && old != info.value && held == null) flash()
    }

    val easeOut = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)
    val shown by animateFloatAsState(
        if (active || held != null || (info != null && flashed)) 1f else 0f,
        tween(150, easing = easeOut), label = "strip",
    )

    BoxWithConstraints(
        modifier.width(STRIP_WIDTH.dp).fillMaxHeight()
            .semantics { contentDescription = "Scroll" }
            .testTag("screen.scrollStrip")
            .pointerInput(live) {
                awaitEachGesture {
                    val down = awaitFirstDown()
                    down.consume()
                    val density = this.density
                    val toDp = { px: Float -> px / density }
                    val track = maxOf(toDp(size.height.toFloat()) - 2 * (INSET + THUMB_INSET), 0f)
                    active = true
                    Haptics.selection()
                    letGo?.cancel()
                    val mirrored = live.scrollInfo != null
                    var grab: Float? = null
                    var last: Float? = null
                    fun follow(yPx: Float) {
                        val y = toDp(yPx) - INSET - THUMB_INSET
                        if (mirrored) {
                            val i = live.scrollInfo
                            val geo = ScrollThumbGeometry.of(track, i?.visible)
                            val now = held ?: i?.value ?: 0.0
                            val g = grab ?: geo.grab(toDp(down.position.y) - INSET - THUMB_INSET, now).also { grab = it }
                            val target = geo.value(y, g)
                            if (target != held) {
                                held = target
                                live.scrollTo(target)
                            }
                        } else {
                            val l = last
                            // As the page's scroll (the finger's drag
                            // reversed), the way a two-finger swipe sends it.
                            if (l != null && y != l) live.scroll(live.cursor, Offset(0f, -(y - l) * kS.value * GAIN))
                            last = y
                        }
                    }
                    follow(down.position.y)
                    while (true) {
                        val event = awaitPointerEvent()
                        val change = event.changes.firstOrNull { it.id == down.id } ?: break
                        if (!change.pressed) { change.consume(); break }
                        follow(change.position.y)
                        change.consume()
                    }
                    active = false
                    if (mirrored) flash()
                    if (held != null) {
                        // Hold the thumb where the finger left it until the
                        // computer has caught up.
                        letGo?.cancel()
                        letGo = scope.launch {
                            delay(400)
                            held = null
                        }
                    }
                }
            },
    ) {
        val height = maxHeight.value
        val pillHeight = maxOf(height - 2 * INSET, 0f)
        Box(
            Modifier.align(Alignment.TopCenter).padding(top = INSET.dp)
                .size(PILL.dp, pillHeight.dp).alpha(shown)
                .background(Color.Black.copy(alpha = if (info != null && !active) 0.22f else 0.4f), CircleShape),
        ) {
            if (info != null) {
                val geo = ScrollThumbGeometry.of(maxOf(height - 2 * (INSET + THUMB_INSET), 0f), info.visible)
                val value = held ?: info.value
                val top by animateFloatAsState(
                    geo.top(value), if (held == null) tween(150, easing = easeOut) else snap(), label = "thumb",
                )
                Box(
                    Modifier.align(Alignment.TopCenter).offset(y = (THUMB_INSET + top).dp)
                        .size((PILL - 2 * THUMB_INSET).dp, geo.thumb.dp)
                        .background(Color.White.copy(alpha = if (active) 0.8f else 0.55f), CircleShape),
                )
            } else {
                // The trackpad's edge: a line on the pill.
                Box(
                    Modifier.align(Alignment.Center).padding(vertical = 14.dp)
                        .width(4.dp).fillMaxHeight()
                        .background(Color.White.copy(alpha = 0.7f), CircleShape),
                )
            }
        }
    }
}

internal const val STRIP_WIDTH = 30f
/** A short rail covers a long page: each dp of travel goes this far. */
private const val GAIN = 2.5f
private const val PILL = 14f
/** From the strip's ends to the pill's. */
private const val INSET = 12f
/** From the pill's ends to the thumb's. */
private const val THUMB_INSET = 3f
