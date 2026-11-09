// The SF Symbols the Simulator viewer (agents/SimulatorView.kt) uses that
// the main map in Sym.kt has no Lucide glyph for yet. Same recipe as
// SymIcons.kt: Lucide 1.66 outlines (rects and circles written out as
// paths), 24-unit viewport, SYM_STROKE round-capped. `symbol()` falls back
// here before its question mark.

package me.yetone.alma.design

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.unit.dp

internal object SimulatorSymbols {
    private val ink = SolidColor(Color.Black)

    private fun icon(name: String, strokes: List<String>, fills: List<String> = emptyList()): ImageVector =
        ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f).apply {
            for (d in fills) addPath(addPathNodes(d), fill = ink)
            for (d in strokes) addPath(addPathNodes(d), stroke = ink, strokeLineWidth = SYM_STROKE, strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round)
        }.build()

    /** An SVG `<rect>` as a path. */
    private fun rect(x: Float, y: Float, w: Float, h: Float, r: Float) =
        "M${x + r} ${y}H${x + w - r}A$r $r 0 0 1 ${x + w} ${y + r}V${y + h - r}A$r $r 0 0 1 ${x + w - r} ${y + h}" +
            "H${x + r}A$r $r 0 0 1 $x ${y + h - r}V${y + r}A$r $r 0 0 1 ${x + r} ${y}Z"

    /** An SVG `<circle>` as a path. */
    private fun circle(cx: Float, cy: Float, r: Float) =
        "M${cx - r} ${cy}A$r $r 0 1 0 ${cx + r} ${cy}A$r $r 0 1 0 ${cx - r} ${cy}Z"

    private const val SPEAKER = "M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z"

    private val Smartphone by lazy { icon("smartphone", listOf(rect(5f, 2f, 14f, 20f, 2f), "M12 18h.01")) }
    private val Tablet by lazy { icon("tablet", listOf(rect(4f, 2f, 16f, 20f, 2f), "M12 18h.01")) }
    private val SmartphoneSlash by lazy { icon("smartphone-slash", listOf(rect(5f, 2f, 14f, 20f, 2f), "M12 18h.01", "M2 2l20 20")) }
    /** SF's `circle.grid.2x2.fill`: four solid dots. */
    private val Grid2x2Fill by lazy {
        icon("circle-grid-2x2-fill", emptyList(), listOf(circle(7f, 7f, 3.5f), circle(17f, 7f, 3.5f), circle(7f, 17f, 3.5f), circle(17f, 17f, 3.5f)))
    }
    private val SpeakerPlus by lazy { icon("volume-plus", listOf(SPEAKER, "M16 12h6", "M19 9v6")) }
    private val SpeakerMinus by lazy { icon("volume-minus", listOf(SPEAKER, "M16 12h6")) }
    /** The Screen tab's sound toggle (Lucide volume-2 / volume-x). */
    private val SpeakerWave by lazy { icon("volume-2", listOf(SPEAKER, "M16 9a5 5 0 0 1 0 6", "M19.364 18.364a9 9 0 0 0 0-12.728")) }
    private val SpeakerSlash by lazy { icon("volume-x", listOf(SPEAKER, "m22 9-6 6", "m16 9 6 6")) }
    private val RotateLeft by lazy {
        icon("rotate-ccw-square", listOf("M20 9V7a2 2 0 0 0-2-2h-6", "m15 2-3 3 3 3", "M20 13v5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h2"))
    }
    private val Vibrate by lazy { icon("vibrate", listOf("m2 8 2 2-2 2 2 2-2 2", "m22 8-2 2 2 2-2 2 2 2", rect(8f, 5f, 8f, 14f, 1f))) }
    private val Lock by lazy { icon("lock", listOf(rect(3f, 11f, 18f, 11f, 2f), "M7 11V7a5 5 0 0 1 10 0v4")) }
    private val Power by lazy { icon("power", listOf("M12 2v10", "M18.4 6.6a9 9 0 1 1-12.77.04")) }
    private val ChevronLeft by lazy { icon("chevron-left", listOf("m15 18-6-6 6-6")) }
    private val Sun by lazy {
        icon(
            "sun",
            listOf(
                circle(12f, 12f, 4f), "M12 2v2", "M12 20v2", "m4.93 4.93 1.41 1.41", "m17.66 17.66 1.41 1.41",
                "M2 12h2", "M20 12h2", "m6.34 17.66-1.41 1.41", "m19.07 4.93-1.41 1.41",
            ),
        )
    }
    private val Moon by lazy { icon("moon", listOf("M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401")) }
    private val ArrowLeftRight by lazy { icon("arrow-left-right", listOf("M8 3 4 7l4 4", "M4 7h16", "m16 21 4-4-4-4", "M20 17H4")) }

    operator fun get(name: String): ImageVector? = when (name) {
        "iphone", "smartphone" -> Smartphone
        "ipad" -> Tablet
        "iphone.slash" -> SmartphoneSlash
        "circle.grid.2x2.fill" -> Grid2x2Fill
        "speaker.plus" -> SpeakerPlus
        "speaker.minus" -> SpeakerMinus
        "speaker.wave.2.fill", "speaker.wave.2" -> SpeakerWave
        "speaker.slash.fill", "speaker.slash" -> SpeakerSlash
        "rotate.left" -> RotateLeft
        "iphone.radiowaves.left.and.right" -> Vibrate
        "lock" -> Lock
        "power" -> Power
        "chevron.backward" -> ChevronLeft
        "sun.max" -> Sun
        "moon" -> Moon
        "arrow.left.arrow.right" -> ArrowLeftRight
        else -> null
    }
}
