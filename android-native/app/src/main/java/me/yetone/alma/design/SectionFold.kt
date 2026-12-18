// Folding a list section (iOS Design/SectionFold.swift). One motion each
// way: folding, the rows are gone the frame after the tap and the sections
// below slide straight up into the space; unfolding, the space opens and the
// rows fade in as it opens. No empty block that stands, then shrinks, and no
// hollow space before the rows fill in. The header's chevron and count
// answer on the tap.

package me.yetone.alma.design

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.AnimationVector1D
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.lazy.LazyItemScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.IntOffset
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

@Stable
class SectionFolds(private val scope: CoroutineScope) {
    /** Sections whose rows are see-through, still in the list for a frame. */
    private val closing = mutableStateMapOf<String, Unit>()
    /** Each section's rows' opacity: 0 while folding, fading in on unfolding. */
    private val rows = HashMap<String, Animatable<Float, AnimationVector1D>>()
    private val pending = HashMap<String, Job>()

    private fun rows(key: String) = rows.getOrPut(key) { Animatable(1f) }

    /** The rows of [key]'s opacity now (read it while drawing). */
    fun alpha(key: String): Float = rows[key]?.value ?: 1f

    /** Whether the rows of [key] are see-through now. */
    fun hidden(key: String): Boolean = alpha(key) < 1f

    /** Whether the header of [key] shows the section folded: it turns on the tap. */
    fun looksFolded(key: String, folded: Boolean): Boolean = folded || key in closing

    fun toggle(key: String, folded: Boolean, setFolded: (Boolean) -> Unit) {
        pending.remove(key)?.cancel()
        val a = rows(key)
        pending[key] = scope.launch {
            if (key in closing) {
                // Tapped again before the rows left: they come straight back.
                closing.remove(key)
                a.animateTo(1f, fadeIn())
            } else if (folded) {
                a.snapTo(0f)
                setFolded(false)
                // They fade in while the space is still opening, once the
                // header below has mostly passed them.
                delay(60)
                a.animateTo(1f, fadeIn())
            } else {
                // See-through at once, with no fade for the header below to
                // run across; the next frame they leave.
                a.snapTo(0f)
                closing[key] = Unit
                // A frame, not 16ms: at 120Hz that was two.
                androidx.compose.runtime.withFrameNanos { }
                setFolded(true)
                closing.remove(key)
                a.snapTo(1f)
            }
        }
    }

    companion object {
        /** The sections below moving into place, or out of the way. */
        val placement: FiniteAnimationSpec<IntOffset> = tween(260, easing = Motion.move)
        fun fadeIn(): FiniteAnimationSpec<Float> = tween(200, easing = Motion.enter)
    }
}

@Composable
fun rememberSectionFolds(): SectionFolds {
    val scope = rememberCoroutineScope()
    return remember(scope) { SectionFolds(scope) }
}

/** The rows of a folding section: see-through, and not to be touched,
 *  while their section folds or unfolds. */
fun Modifier.foldingRows(folds: SectionFolds, key: String): Modifier = this
    .graphicsLayer { alpha = folds.alpha(key) }
    .pointerInput(folds, key) {
        awaitPointerEventScope {
            while (true) {
                val e = awaitPointerEvent(PointerEventPass.Initial)
                if (folds.hidden(key)) e.changes.forEach { it.consume() }
            }
        }
    }

/** A folding section's item, and every item that moves with it: the
 *  sections below slide on the fold's curve, on the page's colour (as a
 *  List's cells are on iOS), so a header passing over rows that are fading
 *  in covers them instead of mixing its text with theirs. */
@Composable
fun LazyItemScope.foldingSection(): Modifier =
    Modifier.animateItem(placementSpec = SectionFolds.placement).background(Theme.Surface.background)
