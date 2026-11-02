// SF's rectangle.landscape.rotate / rectangle.portrait.rotate, drawn by hand
// from the iOS 26 glyph (Lucide has no match): the rectangle, with a hooked
// arrow off its top-right corner pointing left and one off its bottom-left
// corner pointing right.

package me.yetone.alma.design

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.dp

internal object RotateSymbols {
    private const val ARROWS =
        "M23.6 8.2C23.6 5.2 21.8 3.6 18.2 3.6M20 1.8L18.2 3.6L20 5.4" +
            "M2.4 17.8C2.4 20.8 4.2 22.4 7.8 22.4M6 20.6L7.8 22.4L6 24.2"

    private fun build(name: String, rect: String) = ImageVector.Builder(
        name = name, defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 26f, viewportHeight = 26f,
    ).apply {
        val ink = SolidColor(Color.Black)
        for (d in listOf(rect, ARROWS)) addPath(
            addPathNodes(d), stroke = ink, strokeLineWidth = SYM_STROKE * 1.2f,
            strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round,
        )
    }.build()

    val Landscape: ImageVector by lazy {
        build("rectangle.landscape.rotate", "M8.2 8.6H17.8A2 2 0 0 1 19.8 10.6V15.4A2 2 0 0 1 17.8 17.4H8.2A2 2 0 0 1 6.2 15.4V10.6A2 2 0 0 1 8.2 8.6Z")
    }
    val Portrait: ImageVector by lazy {
        build("rectangle.portrait.rotate", "M10.6 6.2H15.4A2 2 0 0 1 17.4 8.2V17.8A2 2 0 0 1 15.4 19.8H10.6A2 2 0 0 1 8.6 17.8V8.2A2 2 0 0 1 10.6 6.2Z")
    }
}
