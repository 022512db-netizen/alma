// Swipe left (right-to-left) on a message bubble to reply (WeChat/Telegram/Feishu-style):
// pulls the bubble left with C1-continuous rubber-band physics, reveals a
// circular reply arrow badge on the trailing (right) side, ticks haptics once
// when crossing the trigger threshold, and on release invokes
// `thread.beginReply(...)` so the composer shows the quote strip and pops
// the soft keyboard. Left-to-right swipes are intentionally ignored so system
// back-navigation, NavStack content-pop, and sidebar gestures stay completely
// conflict-free.
// Port of Chat/SwipeReply.swift.

package me.yetone.alma.chat

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemGestures
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.AbsoluteAlignment
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.layout.findRootCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Theme
import me.yetone.alma.support.Haptics
import kotlin.math.abs

/**
 * Pure geometry, gating, rubber-band physics, and eligibility rules for
 * right-to-left swipe-to-reply. Mirrors iOS `SwipeReplyMetrics`.
 */
object SwipeReplyMetrics {
    /** Right-edge bezel (dp) reserved for system back-swipe gestures. */
    const val EDGE_EXCLUSION_DP = 28f
    /** Trailing-edge strip (dp) reserved when [TurnRail] is visible so
     *  grabbing or scrubbing the turn rail never triggers swipe-to-reply. */
    const val TURN_RAIL_EXCLUSION_DP = TURN_RAIL_TOUCH_WIDTH_DP
    /** Minimum horizontal travel (dp) before locking a swipe. */
    const val ACTIVATION_SLOP_DP = 12f
    /** Required `|dx| / |dy|` ratio so diagonal vertical scrolls never lock. */
    const val HORIZONTAL_SLOPE_RATIO = 1.35f
    /** Leftward pull distance (dp) past lock at which reply arms & ticks. */
    const val TRIGGER_THRESHOLD_DP = 52f
    /** Retreat hysteresis threshold (dp): dragging back below this disarms
     *  the reply cleanly without haptic chatter on micro-jitter. */
    const val DISARM_THRESHOLD_DP = 44f
    /** Asymptotic upper bound (dp) for visual rubber-band pull offset magnitude. */
    const val MAX_TRANSLATION_DP = 68f
    /** Circular reply arrow badge diameter (dp). */
    const val BADGE_SIZE_DP = 32f
    /** Messages taller than this anchor the badge near the finger's start Y
     *  instead of dead-center (which could sit off-screen on long replies). */
    const val TALL_CONTENT_THRESHOLD_DP = 120f
    const val BADGE_VERTICAL_PADDING_DP = 6f

    enum class LockDecision {
        Undecided,
        LockHorizontal,
        Reject,
    }

    /** Trailing-edge exclusion width (dp), widened to cover [TurnRail] when
     *  the scrubber is visible on the chat pane. */
    fun rightEdgeInset(hasTurnRail: Boolean): Float =
        if (hasTurnRail) maxOf(EDGE_EXCLUSION_DP, TURN_RAIL_EXCLUSION_DP) else EDGE_EXCLUSION_DP

    /** True when the touch starts inside the right-edge back-swipe / TurnRail zone. */
    fun isInRightEdgeZone(
        startX: Float,
        containerWidth: Float,
        edgeInset: Float = EDGE_EXCLUSION_DP,
    ): Boolean = containerWidth > 0f && startX > containerWidth - edgeInset

    /** Decides whether an accumulated `(dx, dy)` drag locks horizontal
     *  (right-to-left only, `dx < 0`), rejects (yielding to vertical scroll
     *  or left-to-right back/sidebar gestures), or waits. */
    fun evaluateLock(dx: Float, dy: Float, slop: Float = ACTIVATION_SLOP_DP): LockDecision {
        if (dx >= slop) return LockDecision.Reject
        val adx = abs(dx)
        val ady = abs(dy)
        if (dx < -slop && adx > ady * HORIZONTAL_SLOPE_RATIO) return LockDecision.LockHorizontal
        if (ady > slop && adx <= ady * HORIZONTAL_SLOPE_RATIO) return LockDecision.Reject
        return LockDecision.Undecided
    }

    /** Smooth C1-continuous rubber-band curve for right-to-left pull (`rawTranslation < 0`):
     *  1:1 linear down to `-TRIGGER_THRESHOLD_DP`, then hyperbolically damped
     *  toward `-MAX_TRANSLATION_DP`. Positive (left-to-right) translations clamp to `0`. */
    fun visualOffset(rawTranslation: Float): Float {
        if (rawTranslation >= 0f) return 0f
        val mag = -rawTranslation
        if (mag <= TRIGGER_THRESHOLD_DP) return -mag
        val extra = mag - TRIGGER_THRESHOLD_DP
        val headroom = MAX_TRANSLATION_DP - TRIGGER_THRESHOLD_DP
        if (headroom <= 0f) return -TRIGGER_THRESHOLD_DP
        return -(TRIGGER_THRESHOLD_DP + headroom * (extra / (extra + headroom)))
    }

    /** Normalized right-to-left pull progress in `[0, 1]`. Positive
     *  (left-to-right) translations yield `0`. */
    fun progress(rawTranslation: Float): Float {
        if (rawTranslation >= 0f || TRIGGER_THRESHOLD_DP <= 0f) return 0f
        return (-rawTranslation / TRIGGER_THRESHOLD_DP).coerceIn(0f, 1f)
    }

    /** Distance inward (dp) from the trailing (right) edge to the badge center
     *  so it glides cleanly into the gap opened by a left swipe without
     *  overlapping the bubble. */
    fun badgeCenterInset(visualOffset: Float, progress: Float): Float {
        val mag = (-visualOffset).coerceAtLeast(0f)
        return if (mag <= TRIGGER_THRESHOLD_DP) -8f + progress * 26f
        else 18f + (mag - TRIGGER_THRESHOLD_DP) * 0.25f
    }

    /** Trailing-side badge center X (dp) in row coordinates (`contentWidth - inset`). */
    fun badgeCenterX(visualOffset: Float, progress: Float, contentWidth: Float): Float =
        contentWidth - badgeCenterInset(visualOffset, progress)

    /** Vertical badge center Y (dp): centered on normal bubbles, or anchored
     *  near the finger's start Y (clamped inside the row) on tall messages. */
    fun badgeCenterY(touchY: Float?, contentHeight: Float): Float {
        if (contentHeight <= 0f) return 0f
        if (contentHeight <= TALL_CONTENT_THRESHOLD_DP || touchY == null) return contentHeight / 2f
        val margin = BADGE_SIZE_DP / 2f + BADGE_VERTICAL_PADDING_DP
        if (contentHeight <= margin * 2f) return contentHeight / 2f
        return touchY.coerceIn(margin, contentHeight - margin)
    }

    /** Badge opacity in `[0, 1]` from pull progress. */
    fun badgeAlpha(progress: Float): Float =
        ((progress - 0.08f) / 0.55f).coerceIn(0f, 1f)

    /** Badge scale: grows smoothly with progress and pops slightly on arm;
     *  stays steady (`1f`) under Reduce Motion. */
    fun badgeScale(progress: Float, armed: Boolean, reduceMotion: Boolean): Float {
        if (reduceMotion) return 1f
        if (armed) return 1.12f
        return 0.55f + 0.45f * progress.coerceIn(0f, 1f)
    }

    /** Eligibility for swipe-to-reply: non-optimistic, non-streaming,
     *  not currently editing, non-system role, and non-empty quotable text. */
    fun canReply(
        hasThread: Boolean,
        isOptimistic: Boolean,
        isStreaming: Boolean,
        isEditing: Boolean,
        role: MessageRole,
        replyText: String?,
    ): Boolean {
        if (!hasThread || isOptimistic || isStreaming || isEditing || role == MessageRole.System) return false
        return !replyText.isNullOrBlank()
    }
}

/**
 * Pure right-to-left swipe-to-reply interaction state machine (tracks negative
 * drag offset in dp, threshold arming, retreat/re-arm haptic transitions, and
 * release commit).
 */
class SwipeReplyState {
    var active: Boolean = false
        private set
    var rawTranslation: Float = 0f
        private set
    var armed: Boolean = false
        private set

    val visualOffset: Float get() = SwipeReplyMetrics.visualOffset(rawTranslation)
    val progress: Float get() = SwipeReplyMetrics.progress(rawTranslation)

    fun begin() {
        active = true
        rawTranslation = 0f
        armed = false
    }

    /** Updates horizontal pull distance (dp, right-to-left `dx <= 0`). Positive
     *  (left-to-right) values clamp to `0` and never arm. Returns `true` on the
     *  exact crossing where a threshold haptic tick should fire. */
    fun update(rawTranslation: Float): Boolean {
        if (!active) return false
        val clamped = rawTranslation.coerceAtMost(0f)
        this.rawTranslation = clamped
        val mag = -clamped
        if (!armed && mag >= SwipeReplyMetrics.TRIGGER_THRESHOLD_DP) {
            armed = true
            return true
        }
        if (armed && mag < SwipeReplyMetrics.DISARM_THRESHOLD_DP) {
            armed = false
        }
        return false
    }

    /** Ends the gesture on finger lift. Returns `true` if reply should trigger. */
    fun end(): Boolean {
        val shouldReply = active && armed
        active = false
        rawTranslation = 0f
        armed = false
        return shouldReply
    }

    /** Cancels an interrupted gesture without triggering reply. */
    fun cancel() {
        active = false
        rawTranslation = 0f
        armed = false
    }
}

/** Lets interactive non-Compose children (such as [WidgetFrame]'s AndroidView
 *  WebView) opt a touch out of an enclosing [SwipeToReply] without consuming
 *  pointer events or breaking vertical scrolling. */
internal val LocalSwipeReplyBlock = staticCompositionLocalOf<((Long) -> Unit)?> { null }

/** Marks any touch starting inside this composable as off-limits to an
 *  enclosing [SwipeToReply] while leaving vertical scroll and child
 *  interactions untouched. */
@Composable
internal fun Modifier.blockSwipeReply(): Modifier {
    val block = LocalSwipeReplyBlock.current ?: return this
    return pointerInput(block) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Main)
            block(down.id.value)
        }
    }
}

/**
 * Right-to-left horizontal swipe container for message bubbles: pulls content
 * smoothly left with a circular reply arrow badge on the trailing (right) side,
 * ticks haptics once at threshold, and invokes [onReply] on release.
 *
 * Left-to-right swipes are ignored completely so system back-navigation,
 * [NavStack]'s `Final`-pass content-pop gesture, and sidebar drags remain
 * unobstructed. Listens on [PointerEventPass.Main] with strict `< -touchSlop`
 * so child horizontal scrollers (code blocks, markdown tables, math blocks,
 * mermaid code, waveform scrubbers, WebView widgets) consume first on `Main`
 * while respecting the right-edge system back-gesture and [TurnRail] exclusion
 * zone.
 */
@Composable
fun SwipeToReply(
    enabled: Boolean,
    onReply: () -> Unit,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val density = LocalDensity.current
    val reduceMotion = LocalReduceMotion.current
    val layoutDirection = LocalLayoutDirection.current
    val view = LocalView.current
    val systemRightEdgePx = rememberUpdatedState(
        WindowInsets.systemGestures.getRight(density, layoutDirection).toFloat(),
    )
    val hasTurnRail = rememberUpdatedState(LocalHasTurnRail.current)
    val listScrolling = rememberUpdatedState(LocalListScrolling.current)
    val onReplyState = rememberUpdatedState(onReply)
    val enabledState = rememberUpdatedState(enabled)
    val scope = rememberCoroutineScope()

    val offsetDp = remember { Animatable(0f) }
    val pulled by remember { derivedStateOf { offsetDp.value < 0f } }
    val badgeShown by remember { derivedStateOf { offsetDp.value < -0.5f } }
    val state = remember { SwipeReplyState() }
    var armed by remember { mutableStateOf(false) }
    var touchYDp by remember { mutableStateOf<Float?>(null) }
    var contentHeightDp by remember { mutableFloatStateOf(0f) }
    var rowLeftPx by remember { mutableFloatStateOf(0f) }
    var rootWidthPx by remember { mutableFloatStateOf(0f) }
    var offsetJob by remember { mutableStateOf<Job?>(null) }
    val blockedPointerId = remember { LongArray(1) { Long.MIN_VALUE } }
    val blockTouch = remember(blockedPointerId) { { id: Long -> blockedPointerId[0] = id } }

    fun snapBack() {
        armed = false
        offsetJob?.cancel()
        offsetJob = scope.launch {
            offsetDp.animateTo(
                0f,
                if (reduceMotion) tween(150, easing = Motion.enter) else Motion.snappy(),
            )
        }
    }

    LaunchedEffect(enabled) {
        if (!enabled && (state.active || offsetDp.value < 0f)) {
            state.cancel()
            snapBack()
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            state.cancel()
            offsetJob?.cancel()
        }
    }

    val gestureModifier = if (!enabled) Modifier else Modifier.pointerInput(Unit) {
        // Match system touchSlop so child horizontal scrollers (code blocks,
        // tables, math, voice waveform) consume first on Main while left-to-right
        // drags are rejected immediately for system back / NavStack pop.
        val lockSlopPx = viewConfiguration.touchSlop
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Main)
            val blocked = blockedPointerId[0] == down.id.value
            blockedPointerId[0] = Long.MIN_VALUE
            if (blocked || !enabledState.value || down.isConsumed || listScrolling.value()) return@awaitEachGesture
            val windowWidth = view.rootView.width.toFloat().let { if (it > 0f) it else rootWidthPx }
            val rightEdgePx = maxOf(
                systemRightEdgePx.value,
                with(density) { SwipeReplyMetrics.rightEdgeInset(hasTurnRail.value()).dp.toPx() },
            )
            if (SwipeReplyMetrics.isInRightEdgeZone(
                    startX = rowLeftPx + down.position.x,
                    containerWidth = windowWidth,
                    edgeInset = rightEdgePx,
                )
            ) {
                return@awaitEachGesture
            }
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Main)
                if (event.changes.size > 1 || listScrolling.value() || !enabledState.value) return@awaitEachGesture
                val change = event.changes.firstOrNull { it.id == down.id } ?: return@awaitEachGesture
                if (!change.pressed || change.isConsumed) return@awaitEachGesture
                val total = change.position - down.position
                when (SwipeReplyMetrics.evaluateLock(total.x, total.y, slop = lockSlopPx)) {
                    SwipeReplyMetrics.LockDecision.LockHorizontal -> {
                        change.consume()
                        break
                    }
                    SwipeReplyMetrics.LockDecision.Reject -> return@awaitEachGesture
                    SwipeReplyMetrics.LockDecision.Undecided -> continue
                }
            }
            offsetJob?.cancel()
            if (offsetDp.value != 0f) {
                offsetJob = scope.launch { offsetDp.snapTo(0f) }
            }
            touchYDp = down.position.y / density.density
            state.begin()
            armed = false
            var rawPx = 0f
            var completedByLift = false
            try {
                while (true) {
                    val event = awaitPointerEvent(PointerEventPass.Main)
                    if (!enabledState.value || event.changes.size > 1) break
                    val change = event.changes.firstOrNull { it.id == down.id } ?: break
                    if (!change.pressed) {
                        if (!change.isConsumed) {
                            change.consume()
                            completedByLift = true
                        }
                        break
                    }
                    if (change.isConsumed) break
                    rawPx += change.positionChange().x
                    change.consume()
                    val crossed = state.update(rawPx / density.density)
                    armed = state.armed
                    if (crossed) Haptics.impact(Haptics.Impact.Light)
                    val targetDp = state.visualOffset
                    offsetJob?.cancel()
                    offsetJob = scope.launch { offsetDp.snapTo(targetDp) }
                }
            } finally {
                val shouldReply = if (completedByLift && enabledState.value) state.end() else {
                    state.cancel()
                    false
                }
                snapBack()
                if (shouldReply) onReplyState.value()
            }
        }
    }

    Box(
        modifier
            .onGloballyPositioned { coords ->
                rowLeftPx = coords.positionInWindow().x
                rootWidthPx = coords.findRootCoordinates().size.width.toFloat()
                contentHeightDp = coords.size.height / density.density
            }
            .then(gestureModifier),
    ) {
        // The pull is read where it is drawn: read here, every frame of a
        // drag composed the row and the message in it again.
        if (badgeShown) {
            val halfDp = SwipeReplyMetrics.BADGE_SIZE_DP / 2f
            SwipeReplyBadge(
                progress = { SwipeReplyMetrics.progress(offsetDp.value) },
                armed = armed,
                reduceMotion = reduceMotion,
                modifier = Modifier
                    .align(AbsoluteAlignment.TopRight)
                    .graphicsLayer {
                        val o = offsetDp.value
                        val insetDp = SwipeReplyMetrics.badgeCenterInset(o, SwipeReplyMetrics.progress(o))
                        val cyDp = SwipeReplyMetrics.badgeCenterY(touchYDp, contentHeightDp)
                        translationX = (halfDp - insetDp) * density.density
                        translationY = (cyDp - halfDp) * density.density
                    },
            )
        }
        Box(
            if (pulled) {
                Modifier.graphicsLayer {
                    translationX = offsetDp.value * density.density
                }
            } else {
                Modifier
            },
        ) {
            CompositionLocalProvider(LocalSwipeReplyBlock provides (if (enabled) blockTouch else null)) {
                content()
            }
        }
    }
}

@Composable
private fun SwipeReplyBadge(
    progress: () -> Float,
    armed: Boolean,
    reduceMotion: Boolean,
    modifier: Modifier = Modifier,
) {
    val popBoost by animateFloatAsState(
        targetValue = if (reduceMotion) 1f else if (armed) 1.12f else 1f,
        animationSpec = if (reduceMotion) snap() else Motion.pop(),
        label = "swipe-reply-pop",
    )
    val bg by animateColorAsState(
        targetValue = if (armed) Theme.Personal.primary else Theme.Personal.glassLight,
        animationSpec = if (reduceMotion) tween(120) else Motion.snappy(),
        label = "swipe-reply-bg",
    )
    val fg by animateColorAsState(
        targetValue = if (armed) Theme.Personal.onPrimary else Theme.Text.secondary,
        animationSpec = if (reduceMotion) tween(120) else Motion.snappy(),
        label = "swipe-reply-fg",
    )
    val edge = if (armed) Color.Transparent else Theme.Personal.glassEdge

    Box(
        modifier
            .clearAndSetSemantics {}
            .size(SwipeReplyMetrics.BADGE_SIZE_DP.dp)
            .graphicsLayer {
                val p = progress()
                val scale = if (reduceMotion) 1f else (0.55f + 0.45f * p.coerceIn(0f, 1f)) * popBoost
                scaleX = scale
                scaleY = scale
                alpha = SwipeReplyMetrics.badgeAlpha(p)
            }
            .clip(CircleShape)
            .background(bg)
            .border(0.5.dp, edge, CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        Sym("arrowshape.turn.up.left", 14.dp, fg)
    }
}
