// SF's "scribble" is one stroke: a long diagonal up to a hairpin, back down,
// then a smaller zigzag with a hook at the end. Lucide's line-squiggle loops
// instead, so the annotation editor's Draw tool draws this by hand to the
// iOS glyph.

package me.yetone.alma.design

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.dp

internal object ScribbleSymbol {
    private const val D = "M3.2 14.3L13.3 5.3C14.8 4 17.2 4.6 16.4 6.8L9 16.3C8.2 17.5 9.4 18.6 10.4 17.7" +
        "L16.2 12.9C17.4 12 18.6 13.2 17.8 14.4L16.6 17.6C16.1 19 17.8 20.2 18.9 19.3L20.6 17.8"

    val Scribble: ImageVector by lazy {
        ImageVector.Builder(
            name = "scribble", defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f,
        ).apply {
            addPath(
                addPathNodes(D), stroke = SolidColor(Color.Black), strokeLineWidth = 1.9f,
                strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round,
            )
        }.build()
    }
}
