// SF Symbols the threads screens use that the shared Lucide table
// (design/SymIcons.kt, generated) has no entry for. Drawn the way the
// generated ones are (24-unit Lucide outlines, the same stroke and box), so
// they sit beside `Sym` glyphs unchanged. `ThreadSym` falls back to `Sym`
// for every other name.

package me.yetone.alma.threads

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.Sym

private val Ink = SolidColor(Color.Black)

private fun glyph(name: String, vararg strokes: String, fills: List<String> = emptyList()): ImageVector =
    ImageVector.Builder(name = name, defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f).apply {
        fills.forEach { addPath(addPathNodes(it), fill = Ink) }
        strokes.forEach {
            // design/SymIcons.kt SYM_STROKE.
            addPath(addPathNodes(it), stroke = Ink, strokeLineWidth = 1.55f, strokeLineCap = StrokeCap.Round, strokeLineJoin = StrokeJoin.Round)
        }
    }.build()

private object ThreadGlyphs {
    // Lucide "house".
    val house by lazy {
        glyph(
            "house",
            "M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8",
            "M3 10a2 2 0 0 1 .709-1.528l7-5.999a2 2 0 0 1 2.582 0l7 5.999A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
        )
    }
    // Lucide "eye".
    val eye by lazy {
        glyph(
            "eye",
            "M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0",
            "M9 12a3 3 0 1 0 6 0a3 3 0 1 0-6 0",
        )
    }
    // Lucide "play", filled: the mark on a video attachment.
    val playFill by lazy {
        glyph(
            "play.fill",
            "M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z",
            fills = listOf("M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z"),
        )
    }
    // Lucide "inbox", its tray filled for `tray.fill` ("No project").
    val trayFill by lazy {
        glyph(
            "tray.fill",
            "M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z",
            fills = listOf("M2 12h6l2 3h4l2-3h6v6a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2z"),
        )
    }
}

private fun localGlyph(name: String): ImageVector? = when (name) {
    "house" -> ThreadGlyphs.house
    "eye" -> ThreadGlyphs.eye
    "tray.fill" -> ThreadGlyphs.trayFill
    "play.fill" -> ThreadGlyphs.playFill
    else -> null
}

/** `Sym`, with the few glyphs above added. Same 1.25 box / 1.35 canvas as design/Sym.kt. */
@Composable
fun ThreadSym(name: String, size: Dp, tint: Color, modifier: Modifier = Modifier) {
    val v = localGlyph(name) ?: return Sym(name, size, tint, modifier)
    Box(modifier.size(size * 1.25f), contentAlignment = Alignment.Center) {
        Icon(v, null, Modifier.requiredSize(size * 1.35f), tint = tint)
    }
}

@Composable
fun ThreadSym(name: String, style: TextStyle, tint: Color, modifier: Modifier = Modifier) {
    val dp = with(LocalDensity.current) { style.fontSize.toDp() }
    ThreadSym(name, dp, tint, modifier)
}

/** A menu row's mark for a glyph only `ThreadSym` has (`MenuItem.icon`), at the menu's 16pt. */
fun threadMenuIcon(name: String): @Composable (Color) -> Unit = { c -> ThreadSym(name, 16.dp, c) }
