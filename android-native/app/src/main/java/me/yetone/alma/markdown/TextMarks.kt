// Soft rounded blocks drawn behind words of a text: the find bar's matches
// in an agent's chat, and a quoted passage marked in its source for a
// moment after its cite card was tapped. Port of iOS's AgentFindRenderer
// and CiteMarkRenderer, which draw the same blocks behind the glyphs. A
// find match's words are drawn in a dark ink over its block, and the
// current match grows for a moment, its words with it (its pop).

package me.yetone.alma.markdown

import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.ClipOp
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified

/** One block: the characters [start] until [end] (UTF-16, in the text as
 *  drawn) on [color], faded by [level] (read while drawing, so a fade
 *  redraws without recomposing). With [ink], the words on it are drawn in
 *  that colour, and the block and its words grow by [scale] about their
 *  middle (read while drawing too). */
class TextMark(
    val start: Int,
    val end: Int,
    val color: Color,
    val radius: Dp = 3.dp,
    val outsetX: Dp = 1.5.dp,
    val outsetY: Dp = 1.dp,
    val level: () -> Float = { 1f },
    val ink: Color? = null,
    val scale: () -> Float = { 1f },
)

/** The marks a text gets, given what it reads as ([MarkText]). */
fun interface TextMarker {
    fun marks(text: MarkText): List<TextMark>
}

/** Set on a row whose texts are marked: the markdown's paragraphs and a
 *  bubble's text read it. */
val LocalTextMarker = compositionLocalOf<TextMarker?> { null }

/**
 * A text as drawn, and as find and quotes read it: the breaks put after
 * hyphens and the slots in front of links (their favicons) left out.
 * [plain] is that reading; ranges in it map back to the drawn text.
 */
class MarkText(drawn: String) {
    val plain: String
    private val at: IntArray

    init {
        val sb = StringBuilder(drawn.length)
        val map = IntArray(drawn.length)
        var n = 0
        for (i in drawn.indices) {
            val c = drawn[i]
            if (c == '​' || c == '⁠') continue
            sb.append(c)
            map[n++] = i
        }
        plain = sb.toString()
        at = map.copyOf(n)
    }

    /** A mark over [start] until [end] of [plain], in the drawn text. */
    fun mark(
        start: Int, end: Int, color: Color, radius: Dp = 3.dp, outsetX: Dp = 1.5.dp, outsetY: Dp = 1.dp,
        level: () -> Float = { 1f }, ink: Color? = null, scale: () -> Float = { 1f },
    ): TextMark? {
        if (start < 0 || end > at.size || start >= end) return null
        return TextMark(at[start], at[end - 1] + 1, color, radius, outsetX, outsetY, level, ink, scale)
    }
}

/** A mark's block on one line: [mark] the rounded block drawn, [words] the
 *  line's height across it, where its words are inked. */
private class MarkBlock(val mark: Rect, val words: Rect)

/** The blocks of [m] in [l], a block a line: as tall as the font (not the
 *  line's leading), as the glyphs' bounds are on iOS. */
private fun DrawScope.blocks(m: TextMark, l: TextLayoutResult, size: Float, count: Int): List<MarkBlock> {
    val dx = m.outsetX.toPx()
    val dy = m.outsetY.toPx()
    val out = ArrayList<MarkBlock>(1)
    var line = -1
    var rect: Rect? = null
    fun flush() {
        val b = rect ?: return
        rect = null
        if (b.width <= 0f) return
        val base = l.getLineBaseline(line)
        out += MarkBlock(
            Rect(b.left - dx, base - size * 0.96f - dy, b.right + dx, base + size * 0.24f + dy),
            Rect(b.left - dx, l.getLineTop(line), b.right + dx, l.getLineBottom(line)),
        )
    }
    for (i in m.start until minOf(m.end, count)) {
        val c = l.layoutInput.text[i]
        if (c == '\n') continue
        val li = l.getLineForOffset(i)
        if (li != line) {
            flush()
            line = li
        }
        val b = l.getBoundingBox(i)
        rect = rect?.let { Rect(minOf(it.left, b.left), it.top, maxOf(it.right, b.right), it.bottom) } ?: b
    }
    flush()
    return out
}

/**
 * Draws [marks] behind the text laid out as [layout], a block a line: as
 * tall as the font (not the line's leading), as the glyphs' bounds are on
 * iOS. [fontSize] is the text's own. Marks with an ink draw the words on
 * them in it, and grow by their scale.
 */
fun Modifier.textMarks(marks: List<TextMark>, fontSize: TextUnit, layout: () -> TextLayoutResult?): Modifier {
    if (marks.isEmpty()) return this
    if (marks.none { it.ink != null }) return drawBehind {
        val l = layout() ?: return@drawBehind
        val size = if (fontSize.isSpecified) fontSize.toPx() else 17.dp.toPx()
        // Past the last line shown, an ellipsized text draws nothing.
        val count = if (l.lineCount == 0) 0 else minOf(l.layoutInput.text.length, l.getLineEnd(l.lineCount - 1, visibleEnd = true))
        for (m in marks) {
            val level = m.level()
            if (level <= 0.001f) continue
            val color = m.color.copy(alpha = m.color.alpha * level.coerceIn(0f, 1f))
            val r = CornerRadius(m.radius.toPx())
            for (b in blocks(m, l, size, count)) drawRoundRect(color, b.mark.topLeft, b.mark.size, r)
        }
    }
    return drawWithContent {
        val l = layout() ?: return@drawWithContent drawContent()
        val size = if (fontSize.isSpecified) fontSize.toPx() else 17.dp.toPx()
        val count = if (l.lineCount == 0) 0 else minOf(l.layoutInput.text.length, l.getLineEnd(l.lineCount - 1, visibleEnd = true))
        val shown = marks.mapNotNull { m ->
            val level = m.level()
            if (level <= 0.001f) null else Triple(m, m.color.copy(alpha = m.color.alpha * level.coerceIn(0f, 1f)), blocks(m, l, size, count))
        }
        // The plain marks behind, then the words but where they are inked.
        for ((m, color, bs) in shown) {
            if (m.ink != null) continue
            val r = CornerRadius(m.radius.toPx())
            for (b in bs) drawRoundRect(color, b.mark.topLeft, b.mark.size, r)
        }
        val inked = Path()
        for ((m, _, bs) in shown) if (m.ink != null) for (b in bs) inked.addRect(b.words)
        if (inked.isEmpty) drawContent() else clipPath(inked, ClipOp.Difference) { this@drawWithContent.drawContent() }
        // The inked marks over them, those growing last, each block about
        // its middle: the block, then its words in the ink.
        for ((m, color, bs) in shown.sortedBy { if (it.first.scale() != 1f) 1 else 0 }) {
            val ink = m.ink ?: continue
            val s = m.scale()
            val r = CornerRadius(m.radius.toPx())
            val paint = Paint().apply { colorFilter = ColorFilter.tint(ink, BlendMode.SrcIn) }
            for (b in bs) {
                withTransform({ if (s != 1f) scale(s, s, b.mark.center) }) {
                    drawRoundRect(color, b.mark.topLeft, b.mark.size, r)
                    clipRect(b.words.left, b.words.top, b.words.right, b.words.bottom) {
                        drawIntoCanvas { cv ->
                            cv.saveLayer(b.words, paint)
                            this@drawWithContent.drawContent()
                            cv.restore()
                        }
                    }
                }
            }
        }
    }
}
