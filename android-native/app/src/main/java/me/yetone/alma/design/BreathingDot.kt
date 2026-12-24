// A status dot that breathes without recomposing. An animated value read in
// composition re-runs the composable every frame for as long as it is on
// screen; a row of "running" dots that stay up for hours kept the phone busy
// (and warm) doing nothing. Here the opacity is read only in the layer block,
// so each frame just updates the dot's render node, and the animation stops
// altogether when it doesn't breathe. Port of Design/BreathingDot.swift.

package me.yetone.alma.design

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.unit.Dp

@Composable
fun BreathingDot(
    color: Color,
    size: Dp,
    breathing: Boolean,
    /** Opacity at the bottom of a breath. */
    low: Float = 0.35f,
    modifier: Modifier = Modifier,
) {
    val at = rememberAmbient(Ambient.Fade, breathing)
    Box(
        modifier.size(size)
            .graphicsLayer { alpha = 1f - (1f - low) * FastOutSlowInEasing.transform(ambientSwing(at.longValue, 900)) }
            .background(color, CircleShape),
    )
}
