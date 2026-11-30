// Magpie's light look casts no shadow: what floats over the page (a menu, a
// dialog, a dragged row, a switch's knob) is told apart by a hairline in
// --line instead. Dark keeps the shadow, where a hairline alone reads flat.

package me.yetone.alma.design

import androidx.compose.foundation.border
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.DefaultShadowColor
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** One device pixel: Magpie's 1px hairline. */
val hairlineWidth: Dp @Composable @ReadOnlyComposable get() = with(LocalDensity.current) { 1f.toDp() }

/**
 * A shadow in dark; in light none, and (unless [edge] is off, for something
 * that already has its own edge) a hairline around [shape].
 */
fun Modifier.lift(
    elevation: Dp,
    shape: Shape = RectangleShape,
    ambientColor: Color = DefaultShadowColor,
    spotColor: Color = DefaultShadowColor,
    edge: Boolean = true,
): Modifier = composed {
    when {
        LocalDark.current -> shadow(elevation, shape, ambientColor = ambientColor, spotColor = spotColor)
        edge && elevation > 0.dp -> border(hairlineWidth, Theme.P.border.light, shape)
        else -> this
    }
}
