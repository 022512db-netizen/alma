// Swipe right on a message bubble to reply (Telegram/WhatsApp-style):
// pulls the bubble right with rubber-band physics, reveals a circular
// reply arrow badge on the leading side, ticks haptics when crossing
// the trigger threshold, and on release invokes `thread.beginReply(...)`
// so the composer shows the quote strip and pops the soft keyboard.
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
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
 * swipe-to-reply. Mirrors iOS `SwipeReplyMetrics`.
 */
object SwipeReplyMetrics {
    /** Left-edge bezel (dp) reserved for system back-swipe. */
    const val EDGE_EXCLUSION_DP = 28f
    /** Minimum horizontal travel (dp) before locking a swipe. */
    const val ACTIVATION_SLOP_DP = 12f
    /** Required `dx / |dy|` ratio so diagonal vertical scrolls never lock. */
    const val HORIZONTAL_SLOPE_RATIO = 1.35f
    /** Positive horizontal pull (dp) past lock at which reply arms & ticks. */
    const val TRIGGER_THRESHOLD_DP = 52f
    /** Retreat hysteresis threshold (dp): dragging back below this disarms
     *  the reply cleanly without haptic chatter on micro-jitter. */
    const val DISARM_THRESHOLD_DP = 44f
    /** Asymptotic upper bound (dp) for visual rubber-band pull offset. */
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

    /** True when the touch starts inside the left-edge back-swipe zone. */
    fun isInEdgeBackZone(startX: Float, edgeInset: Float = EDGE_EXCLUSION_DP): Boolean =
        startX < edgeInset

    /** Decides whether an accumulated `(dx, dy)` drag locks horizontal,
     *  rejects (yielding to vertical scroll or leftward motion), or waits. */
    fun evaluateLock(dx: Float, dy: Float, slop: Float = ACTIVATION_SLOP_DP): LockDecision {
        if (dx <= -slop) return LockDecision.Reject
        val adx = abs(dx)
        val ady = abs(dy)
        if (dx >= slop && dx > ady * HORIZONTAL_SLOPE_RATIO) return LockDecision.LockHorizontal
        if (ady >= slop && adx <= ady * HORIZONTAL_SLOPE_RATIO) return LockDecision.Reject
        return LockDecision.Undecided
    }

    /** Smooth C1-continuous rubber-band curve: 1:1 linear up to
     *  [TRIGGER_THRESHOLD_DP], then hyperbolically damped toward [MAX_TRANSLATION_DP]. */
    fun visualOffset(rawTranslation: Float): Float {
        if (rawTranslation <= 0f) return 0f
        if (rawTranslation <= TRIGGER_THRESHOLD_DP) return rawTranslation
        val extra = rawTranslation - TRIGGER_THRESHOLD_DP
        val headroom = MAX_TRANSLATION_DP - TRIGGER_THRESHOLD_DP
        if (headroom <= 0f) return TRIGGER_THRESHOLD_DP
        return TRIGGER_THRESHOLD_DP + headroom * (extra / (extra + headroom))
    }

    /** Normalized pull progress in `[0, 1]`. */
    fun progress(rawTranslation: Float): Float {
        if (TRIGGER_THRESHOLD_DP <= 0f) return 0f
        return (rawTranslation / TRIGGER_THRESHOLD_DP).coerceIn(0f, 1f)
    }

    /** Leading-side badge center X (dp) so it glides smoothly into the gap
     *  opened by the bubble without overlapping it. */
    fun badgeCenterX(visualOffset: Float, progress: Float): Float =
        if (visualOffset <= TRIGGER_THRESHOLD_DP) -8f + progress * 26f
        else 18f + (visualOffset - TRIGGER_THRESHOLD_DP) * 0.25f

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
 * Pure swipe-to-reply interaction state machine (tracks drag offset in dp,
 * threshold arming, retreat/re-arm haptic transitions, and release commit).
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

    /** Updates horizontal pull distance (dp). Returns `true` on the exact
     *  crossing where a threshold haptic tick should fire. */
    fun update(rawTranslation: Float): Boolean {
        if (!active) return false
        val clamped = rawTranslation.coerceAtLeast(0f)
        this.rawTranslation = clamped
        if (!armed && clamped >= SwipeReplyMetrics.TRIGGER_THRESHOLD_DP) {
            armed = true
            return true
        }
        if (armed && clamped < SwipeReplyMetrics.DISARM_THRESHOLD_DP) {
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

/**
 * Right-swipe container for message bubbles: pulls content smoothly right
 * with a circular reply arrow badge on the leading side, ticks haptics at
 * threshold, and invokes [onReply] on release.
 *
 * Listens on [PointerEventPass.Main] so child horizontal scrollers (code
 * blocks, markdown tables, math blocks, waveform scrubbers, WebView widgets)
 * consume first while this container cleanly beats [NavStack]'s `Final`-pass
 * content pop gesture on swipeable bubbles and respects left-edge system back.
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
    val leftEdgePx = rememberUpdatedState(
        maxOf(
            WindowInsets.systemGestures.getLeft(density, layoutDirection).toFloat(),
            with(density) { SwipeReplyMetrics.EDGE_EXCLUSION_DP.dp.toPx() },
        ),
    )
    val listScrolling = rememberUpdatedState(LocalListScrolling.current)
    val onReplyState = rememberUpdatedState(onReply)
    val enabledState = rememberUpdatedState(enabled)
    val scope = rememberCoroutineScope()

    val offsetDp = remember { Animatable(0f) }
    val state = remember { SwipeReplyState() }
    var armed by remember { mutableStateOf(false) }
    var touchYDp by remember { mutableStateOf<Float?>(null) }
    var contentHeightDp by remember { mutableFloatStateOf(0f) }
    var rowLeftPx by remember { mutableFloatStateOf(0f) }
    var offsetJob by remember { mutableStateOf<Job?>(null) }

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
        if (!enabled && (state.active || offsetDp.value > 0f)) {
            state.cancel()
            snapBack()
        }
    }

    val gestureModifier = if (!enabled) Modifier else Modifier.pointerInput(Unit) {
        // Match system touchSlop so child horizontal scrollers (code blocks,
        // tables, math, voice waveform) consume first on Main while this
        // container beats NavStack's Final-pass content pop on swipeable rows.
        val lockSlopPx = viewConfiguration.touchSlop
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            if (!enabledState.value || down.isConsumed || listScrolling.value()) return@awaitEachGesture
            if (SwipeReplyMetrics.isInEdgeBackZone(rowLeftPx + down.position.x, leftEdgePx.value)) {
                return@awaitEachGesture
            }
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Main)
                if (event.changes.size > 1 || listScrolling.value()) return@awaitEachGesture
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
            touchYDp = down.position.y / density.density
            state.begin()
            armed = false
            var rawPx = 0f
            var completedByLift = false
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Main)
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
            val shouldReply = if (completedByLift) state.end() else { state.cancel(); false }
            snapBack()
            if (shouldReply) onReplyState.value()
        }
    }

    Box(
        modifier
            .onGloballyPositioned { coords ->
                rowLeftPx = coords.positionInWindow().x
                contentHeightDp = coords.size.height / density.density
            }
            .then(gestureModifier),
    ) {
        val curOffsetDp = offsetDp.value
        if (curOffsetDp > 0.5f) {
            val progress = SwipeReplyMetrics.progress(curOffsetDp)
            val cxDp = SwipeReplyMetrics.badgeCenterX(curOffsetDp, progress)
            val cyDp = SwipeReplyMetrics.badgeCenterY(touchYDp, contentHeightDp)
            val halfDp = SwipeReplyMetrics.BADGE_SIZE_DP / 2f
            SwipeReplyBadge(
                progress = progress,
                armed = armed,
                reduceMotion = reduceMotion,
                modifier = Modifier
                    .align(Alignment.TopStart)
                    .graphicsLayer {
                        translationX = (cxDp - halfDp) * density.density
                        translationY = (cyDp - halfDp) * density.density
                    },
            )
        }
        Box(
            if (curOffsetDp > 0f) {
                Modifier.graphicsLayer {
                    translationX = curOffsetDp * density.density
                }
            } else {
                Modifier
            },
        ) {
            content()
        }
    }
}

@Composable
private fun SwipeReplyBadge(
    progress: Float,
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
    val scale = if (reduceMotion) 1f else {
        val base = 0.55f + 0.45f * progress.coerceIn(0f, 1f)
        base * popBoost
    }
    val alpha = SwipeReplyMetrics.badgeAlpha(progress)

    Box(
        modifier
            .clearAndSetSemantics {}
            .size(SwipeReplyMetrics.BADGE_SIZE_DP.dp)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
                this.alpha = alpha
            }
            .clip(CircleShape)
            .background(bg)
            .border(0.5.dp, edge, CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        Sym("arrowshape.turn.up.left", 14.dp, fg)
    }
}
