// Quiet monochrome hitstop & impact-frame primitives (Android).
// Port of iOS Design/ImpactFrame.swift and desktop ux_principles.go.
//
// Strictly honors Alma's visual language: monochrome foreground alpha +
// hairline border only — zero gradients, zero neon glow, zero saturated wash.
// Respects LocalReduceMotion / plainEffects by collapsing hitstop to 0ms.

package me.yetone.alma.design

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.tween
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

object Hitstop {
    /** Crisp 3-frame (45ms) tactile commit pause on high-commitment decisions
     *  (tool approvals, user questions) before the card transitions away. */
    const val COMMIT_MS = 45L

    suspend fun commit(reduceMotion: Boolean) {
        if (reduceMotion) return
        delay(COMMIT_MS)
    }
}

object ImpactFrameSpec {
    const val PEAK_RIM_ALPHA = 0.28f
    const val PEAK_FILL_ALPHA = 0.06f
    const val PEAK_DURATION_MS = 45L
    const val DECAY_DURATION_MS = 280
    val decayEasing = CubicBezierEasing(0.22f, 1f, 0.36f, 1f)
}

/**
 * A 2-frame quiet monochrome hairline rim + subtle foreground surface lift
 * that locks the eye onto a jumped-to row (Turn Rail, quote jump, search land)
 * and decays cleanly over ~280ms.
 */
fun Modifier.impactFrame(token: Int?, cornerRadius: Dp = 16.dp): Modifier = composed {
    val reduceMotion = LocalReduceMotion.current || plainEffects
    val progress = remember { Animatable(0f) }
    LaunchedEffect(token) {
        if (token == null || token <= 0) {
            progress.snapTo(0f)
            return@LaunchedEffect
        }
        if (reduceMotion) {
            progress.snapTo(0.7f)
            delay(180)
            progress.animateTo(0f, tween(180))
            return@LaunchedEffect
        }
        progress.snapTo(1f)
        delay(ImpactFrameSpec.PEAK_DURATION_MS)
        progress.animateTo(0f, tween(ImpactFrameSpec.DECAY_DURATION_MS, easing = ImpactFrameSpec.decayEasing))
    }
    val ink = Theme.Text.primary
    this.drawWithContent {
        drawContent()
        val p = progress.value
        if (p > 0.005f) {
            val r = CornerRadius(cornerRadius.toPx(), cornerRadius.toPx())
            drawRoundRect(ink.copy(alpha = ImpactFrameSpec.PEAK_FILL_ALPHA * p), cornerRadius = r)
            drawRoundRect(ink.copy(alpha = ImpactFrameSpec.PEAK_RIM_ALPHA * p), cornerRadius = r, style = Stroke(width = 1.dp.toPx()))
        }
    }
}
