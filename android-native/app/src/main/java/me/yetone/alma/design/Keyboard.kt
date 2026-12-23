// `.scrollDismissesKeyboard(.interactively)`: while a scroll drag is under
// way, the finger crossing the keyboard's top edge takes hold of the
// keyboard, which then follows the finger down (and back up); on release it
// settles shut or open from where it is and how fast it was moving, like
// iOS. Driven through WindowInsetsAnimationController, so the IME insets the
// layout pads by move with it frame by frame.

package me.yetone.alma.design

import android.animation.ValueAnimator
import android.os.CancellationSignal
import android.view.View
import android.view.animation.LinearInterpolator
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsAnimationControlListenerCompat
import androidx.core.view.WindowInsetsAnimationControllerCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.core.view.animation.PathInterpolatorCompat
import kotlin.math.roundToInt

private class KeyboardGrab(val view: View) {
    var controller: WindowInsetsAnimationControllerCompat? = null
    var signal: CancellationSignal? = null
    var settling: ValueAnimator? = null

    val imeBottom: Int
        get() = ViewCompat.getRootWindowInsets(view)?.getInsets(WindowInsetsCompat.Type.ime())?.bottom ?: 0

    fun take() {
        if (signal != null || controller != null) return
        val window = (view.context as? android.app.Activity)?.window ?: return
        val s = CancellationSignal()
        signal = s
        WindowInsetsControllerCompat(window, view).controlWindowInsetsAnimation(
            WindowInsetsCompat.Type.ime(), -1, LinearInterpolator(), s,
            object : WindowInsetsAnimationControlListenerCompat {
                override fun onReady(c: WindowInsetsAnimationControllerCompat, types: Int) { controller = c }
                override fun onFinished(c: WindowInsetsAnimationControllerCompat) { reset() }
                override fun onCancelled(c: WindowInsetsAnimationControllerCompat?) { reset() }
            },
        )
    }

    private fun reset() { controller = null; signal = null; settling?.cancel(); settling = null }

    /** Keyboard top at `bottom` px above the window's bottom edge. */
    fun follow(bottom: Float) {
        val c = controller ?: return
        val shown = c.shownStateInsets.bottom
        val hidden = c.hiddenStateInsets.bottom
        val target = bottom.roundToInt().coerceIn(hidden, shown)
        c.setInsetsAndAlpha(Insets.of(0, 0, 0, target), 1f, if (shown == hidden) 1f else 1f - (target - hidden).toFloat() / (shown - hidden))
    }

    /** Settles open or shut; `velocity` is the finger's, px/s, down positive. */
    fun release(velocity: Float, dismissed: () -> Unit) {
        val c = controller
        if (c == null) { signal?.cancel(); signal = null; return }
        val shown = c.shownStateInsets.bottom
        val hidden = c.hiddenStateInsets.bottom
        val now = c.currentInsets.bottom
        val open = when {
            velocity > 400f -> false
            velocity < -400f -> true
            else -> now > (shown + hidden) / 2
        }
        if (now == shown && open) { c.finish(true); return }
        val target = if (open) shown else hidden
        val dist = kotlin.math.abs(target - now).toFloat()
        val speed = kotlin.math.abs(velocity)
        val ms = if (speed > 400f) ((dist / speed) * 1000f * 1.4f).roundToInt() else 240
        settling = ValueAnimator.ofInt(now, target).apply {
            duration = ms.coerceIn(110, 240).toLong()
            interpolator = PathInterpolatorCompat.create(0.2f, 0.9f, 0.3f, 1f)
            addUpdateListener { a ->
                controller?.setInsetsAndAlpha(Insets.of(0, 0, 0, a.animatedValue as Int), 1f, a.animatedFraction)
            }
            addListener(object : android.animation.AnimatorListenerAdapter() {
                override fun onAnimationEnd(animation: android.animation.Animator) {
                    controller?.finish(open)
                    if (!open) dismissed()
                }
            })
            start()
        }
    }
}

/**
 * The scroll view's `.scrollDismissesKeyboard(.interactively)`. Observes
 * drags without consuming them, so the list scrolls as usual underneath.
 */
@Composable
fun Modifier.interactiveKeyboardDismiss(): Modifier {
    val view = LocalView.current
    val focus = LocalFocusManager.current
    val clear = rememberUpdatedState { focus.clearFocus() }
    val grab = remember(view) { KeyboardGrab(view) }
    val origin = remember { FloatArray(1) }
    return this
        .onGloballyPositioned { origin[0] = it.boundsInWindow().top }
        .pointerInput(grab) {
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                if (grab.imeBottom == 0) return@awaitEachGesture
                val tracker = VelocityTracker()
                tracker.addPosition(down.uptimeMillis, down.position)
                val rootHeight = view.rootView.height.toFloat()
                // Grabbed only by a finger that crosses the edge moving down,
                // not one that lands on it.
                var armed = false
                var released = false
                try {
                    while (true) {
                        val event = awaitPointerEvent(PointerEventPass.Initial)
                        val change = event.changes.firstOrNull { it.id == down.id } ?: break
                        if (!change.pressed) break
                        tracker.addPosition(change.uptimeMillis, change.position)
                        val y = change.position.y + origin[0]
                        val keyboardTop = rootHeight - (grab.controller?.currentInsets?.bottom ?: grab.imeBottom)
                        if (!armed && y < keyboardTop) armed = true
                        if (armed && grab.controller == null && grab.signal == null && grab.imeBottom > 0 && y > keyboardTop) grab.take()
                        grab.follow(rootHeight - y)
                    }
                    released = true
                    grab.release(tracker.calculateVelocity().y) { clear.value() }
                } finally {
                    // A touch cut off (the gesture restarted, the screen
                    // left) still lets the keyboard go: one held by a
                    // finger that never lifted kept the window's insets.
                    if (!released) grab.release(0f) { clear.value() }
                }
            }
        }
}

/**
 * Whether a keyboard was put away by hand when its window is left. A field
 * keeps its focus under a keyboard closed with Back, and Compose shows the
 * keyboard for a focused field each time its window comes back to the
 * front, so every return to Alma opened it again (Discord: fan).
 */
internal class KeyboardPutAway {
    private var up = false
    private var shutAt: Long? = null

    /** One look at the window; true: it was just left with the keyboard put
     *  away, so the field must let go of its focus. */
    fun step(imeUp: Boolean, windowFocused: Boolean, nowMs: Long): Boolean {
        if (imeUp) shutAt = null
        else if (up && windowFocused) shutAt = nowMs
        up = imeUp
        if (windowFocused) return false
        val at = shutAt ?: return false
        shutAt = null
        // The system may take the keyboard down itself a moment before the
        // window goes (a swipe home): that one comes back with the window.
        return nowMs - at >= SYSTEM_MS
    }

    companion object { const val SYSTEM_MS = 400L }
}

/** Alma comes back with the keyboard as it was left: up if it was up, away
 *  if it was put away. Once in each window that holds text fields. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun KeyboardAsLeft() {
    val focus = LocalFocusManager.current
    val window = LocalWindowInfo.current
    val imeUp by rememberUpdatedState(WindowInsets.isImeVisible)
    LaunchedEffect(window, focus) {
        val state = KeyboardPutAway()
        snapshotFlow { imeUp to window.isWindowFocused }.collect { (ime, focused) ->
            if (state.step(ime, focused, android.os.SystemClock.uptimeMillis())) focus.clearFocus()
        }
    }
}
