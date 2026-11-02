// SF's "brain" is a side view: a lumpy cerebrum with a rounded cerebellum
// tucked under its back. Lucide's brain is seen from above, so this one is
// drawn by hand to the iOS 26 glyph's silhouette (the thinking-effort
// button and the memory chip).

package me.yetone.alma.design

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.dp

internal object BrainSymbol {
    private val paths = listOf(
        // Outline: lower-left lobe, three bumps over the top, the back, the cerebellum.
        "M6.6 16C3.9 16.2 2.2 14.1 2.6 11.8C2.9 10.3 3.9 9.4 4.8 9.3C4.2 7.2 5.8 5.5 7.8 5.8" +
            "C8.6 4.4 10.4 3.7 12 4.5C13.3 3.6 15.6 3.7 16.6 5.4C19 5.5 20.8 7.4 20.7 9.6" +
            "C21.9 10.9 22.1 13.6 21 15.2C21.2 18 19.8 20.1 17.9 20.1C16.4 20.1 15.2 19.2 15.1 17.9" +
            "C14.3 17.2 13.6 16.6 13.4 15.8C11.2 16.3 8.8 16.2 6.6 16Z",
        // Folds.
        "M4.8 9.3C6.5 10.3 8.3 9.8 8.6 8",
        "M10.4 8C10.6 9.4 11.4 10.2 12.5 10.2C13.6 10.2 14.3 9.4 14.4 8M12.5 10.2L12.5 11.9",
        "M16.6 7.4C17.6 8.6 17.5 10.4 16.2 11.3C15 12.1 13.6 13.3 13.4 15.8",
        "M16.9 15.3C18 14.7 19.6 14.7 21 15.2",
    )

    val Brain: ImageVector by lazy {
        ImageVector.Builder(
            name = "brain", defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f,
        ).apply {
            val ink = SolidColor(Color.Black)
            for (d in paths) addPath(
                addPathNodes(d), stroke = ink, strokeLineWidth = 1.5f,
                strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round,
            )
        }.build()
    }
}
