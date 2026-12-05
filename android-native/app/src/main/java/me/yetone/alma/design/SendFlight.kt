package me.yetone.alma.design

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.spring
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.requiredWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.toSize
import kotlinx.coroutines.delay
import kotlin.math.max
import kotlin.math.roundToInt

/**
 * The words of a send fly from the composer to where their bubble lands,
 * as one piece of text (ChatGPT does this): the composer clears, the same
 * glyphs lift off, the bubble's pill grows in around them on the way, and
 * they settle exactly where the real bubble is drawn, which then takes
 * their place in the same frame. Nothing fades in, nothing jumps.
 * (iOS: Design/SendFlight.swift.)
 *
 * It only draws ([SendFlightLayer], over the whole chat, composer
 * included); the row stays where layout puts it, hidden while the words
 * fly ([sendFlightTarget]), and reports where it is on every layout, so
 * the flight follows the pin's scroll and the keyboard going down.
 *
 * Rows are keyed by their send key (`ChatMessage.sendKey`, postmortem/364),
 * never by an id the server swaps in.
 *
 * A flight that never finds its bubble (an edit, a send that didn't add
 * a row, a chat closed mid-way) lands on its own: the words never hang.
 */
@Stable
class SendFlight {
    data class Launch(val id: Int, val text: String, /** The composer's text box, in window coordinates. */ val from: Rect)

    var launch by mutableStateOf<Launch?>(null); private set
    /** The row the words land in, hidden until they do. */
    var key by mutableStateOf<String?>(null); private set
    /** Where that row's bubble is now, in window coordinates. */
    var target by mutableStateOf<Rect?>(null); private set
    private var seq = 0

    /** The composer is sending [text] from [from]. The send then claims it
     *  for its row ([claim]) in the same turn the row is added. */
    fun start(text: String, from: Rect) {
        if (!flies(text) || from.width <= 1f) return land()
        seq += 1
        launch = Launch(seq, text, from)
        key = null
        target = null
    }

    /** The row [key] shows these words. */
    fun claim(key: String, text: String) {
        val launch = launch ?: return
        if (this.key != null || launch.text != text) return
        this.key = key
    }

    fun hides(key: String): Boolean = launch != null && this.key == key

    fun report(key: String, frame: Rect) {
        if (launch == null || key != this.key || frame.width <= 1f || frame == target) return
        target = frame
    }

    /** The row went away mid-flight (a real message replaced the shown
     *  one): the words go with it. */
    fun vanished(key: String) {
        if (launch != null && key == this.key) land()
    }

    /** The words are down: the row shows in the same frame they go. */
    fun land(id: Int? = null) {
        val launch = launch ?: return
        if (id != null && launch.id != id) return
        this.launch = null
        key = null
        target = null
    }

    companion object {
        /** Words worth flying: typed, not a paste of pages. */
        fun flies(text: String): Boolean = text.isNotEmpty() && text.length <= 600

        /** No bubble to fly to by then: the words drop rather than wait. */
        const val FIND_MS = 450L
        /** However the flight goes, it is down by then. */
        const val CAP_MS = 2_000L
    }
}

/** The chat's flight, for the rows that can be its target. */
val LocalSendFlight = staticCompositionLocalOf<SendFlight?> { null }

/** The flight's bubble: what the row draws around its words. */
data class SendFlightBubble(val insetX: Dp, val insetY: Dp, val radius: Dp, val fill: Color)

/** A sent bubble the words fly into: hidden while they do, and telling the
 *  flight where it is. Put it before the bubble's own background and
 *  padding, so it measures the whole pill. */
fun Modifier.sendFlightTarget(key: String): Modifier = composed {
    val flight = LocalSendFlight.current ?: return@composed this
    DisposableEffect(flight, key) { onDispose { flight.vanished(key) } }
    // Never a branch: the row's text stays the same node, only its layer
    // goes see-through, so landing swaps nothing in.
    this
        .graphicsLayer { alpha = if (flight.hides(key)) 0f else 1f }
        .onGloballyPositioned { if (flight.hides(key)) flight.report(key, it.windowRect()) }
}

/** Where a node is in the window, unclipped: `boundsInWindow` cuts a row
 *  that is partly under the list's edge, which would squash the bubble. */
fun LayoutCoordinates.windowRect(): Rect = Rect(positionInWindow(), size.toSize())

/** Where a text field's words are, for a flight to start from: written on
 *  every layout, read only on a send, so it never recomposes anything. */
class SendFlightOrigin {
    var rect: Rect = Rect.Zero
}

/** Draws the flight over the chat. Put it over the view that holds both
 *  the conversation and the composer. */
@Composable
fun SendFlightLayer(
    flight: SendFlight,
    bubble: SendFlightBubble,
    modifier: Modifier = Modifier,
    words: @Composable (String) -> Unit,
) {
    val origin = remember { SendFlightOrigin() }
    DisposableEffect(flight) { onDispose { flight.land() } }
    Box(
        modifier.fillMaxSize().clearAndSetSemantics {}
            .onGloballyPositioned { origin.rect = it.windowRect() },
    ) {
        val launch = flight.launch ?: return@Box
        key(launch.id) {
            LaunchedEffect(Unit) {
                delay(SendFlight.FIND_MS)
                if (flight.target == null) return@LaunchedEffect flight.land(launch.id)
                delay(SendFlight.CAP_MS - SendFlight.FIND_MS)
                flight.land(launch.id)
            }
            val at = origin.rect.topLeft
            SendFlightWords(
                launch.from.translate(-at),
                flight.target?.translate(-at),
                bubble,
                { words(launch.text) },
            ) { flight.land(launch.id) }
        }
    }
}

/** Fast and without overshoot: iOS's `.spring(response: 0.34,
 *  dampingFraction: 1)`, stiffness (2π / 0.34)². Measured off ChatGPT's
 *  recording, the words are ~55% of the way at 100ms and ~94% at 250ms. */
private val curve = spring<Float>(dampingRatio = 1f, stiffness = 340f, visibilityThreshold = 0.002f)

@Composable
private fun SendFlightWords(
    from: Rect,
    target: Rect?,
    bubble: SendFlightBubble,
    words: @Composable () -> Unit,
    landed: () -> Unit,
) {
    val progress = remember { Animatable(0f) }
    // Held where the composer had them until the bubble is laid out (a
    // frame or two), then off.
    val ready = target != null
    LaunchedEffect(ready) {
        if (!ready || progress.value != 0f) return@LaunchedEffect
        progress.animateTo(1f, curve)
        landed()
    }
    val density = LocalDensity.current
    val insetX = with(density) { bubble.insetX.toPx() }
    val insetY = with(density) { bubble.insetY.toPx() }
    val radius = with(density) { bubble.radius.toPx() }
    // The words' box at the end: the bubble less its padding. Never
    // down: a new row can first be laid out at the end of the list, below
    // the field (under the keyboard), and only then scrolled up into
    // place; aimed at it there, the words sank behind the keyboard for a
    // moment. Until the row comes up past the field they make for a line
    // just above it.
    val floor = from.top - from.height - with(density) { 24.dp.toPx() }
    val end = target?.let {
        val top = minOf(it.top + insetY, floor)
        Rect(it.left + insetX, top, it.right - insetX, top + it.height - 2 * insetY)
    } ?: from
    val width = with(density) { max(1f, end.width).toDp() }
    Box(
        Modifier
            // Read while placing and drawing only: a frame of the flight
            // recomposes nothing.
            .offset {
                val p = progress.value.coerceIn(0f, 1f)
                // Across leads up: the words swing over to the bubble's
                // side early, then rise (as in ChatGPT's).
                val across = 1 - (1 - p) * (1 - p) * (1 - p)
                IntOffset(
                    (from.left + (end.left - from.left) * across).roundToInt(),
                    (from.top + (end.top - from.top) * p).roundToInt(),
                )
            }
            .drawBehind {
                val p = progress.value.coerceIn(0f, 1f)
                // The pill comes in round the words once they are under
                // way, and has its full padding by the time they arrive.
                val grow = smoothstep(0.3f, 0.8f, p)
                val shown = smoothstep(0.25f, 0.6f, p)
                if (shown <= 0f) return@drawBehind
                drawRoundRect(
                    bubble.fill.copy(alpha = bubble.fill.alpha * shown),
                    topLeft = Offset(-insetX * grow, -insetY * grow),
                    size = Size(size.width + 2 * insetX * grow, size.height + 2 * insetY * grow),
                    cornerRadius = CornerRadius(radius),
                )
            }
            .requiredWidth(width),
    ) { words() }
}

internal fun smoothstep(a: Float, b: Float, x: Float): Float {
    val t = ((x - a) / (b - a)).coerceIn(0f, 1f)
    return t * t * (3 - 2 * t)
}
