// Soft rounded blocks drawn behind words of a text: the find bar's matches
// in an agent's chat, and a quoted passage marked in its source for a
// moment after its cite card was tapped. Port of iOS's AgentFindRenderer
// and CiteMarkRenderer, which draw the same blocks behind the glyphs.

package me.yetone.alma.markdown

import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isSpecified

/** One block: the characters [start] until [end] (UTF-16, in the text as
 *  drawn) on [color], faded by [level] (read while drawing, so a fade
 *  redraws without recomposing). */
class TextMark(
    val start: Int,
    val end: Int,
    val color: Color,
    val radius: Dp = 3.dp,
    val outsetX: Dp = 1.5.dp,
    val outsetY: Dp = 1.dp,
    val level: () -> Float = { 1f },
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
    fun mark(start: Int, end: Int, color: Color, radius: Dp = 3.dp, outsetX: Dp = 1.5.dp, outsetY: Dp = 1.dp, level: () -> Float = { 1f }): TextMark? {
        if (start < 0 || end > at.size || start >= end) return null
        return TextMark(at[start], at[end - 1] + 1, color, radius, outsetX, outsetY, level)
    }
}

/**
 * Draws [marks] behind the text laid out as [layout], a block a line: as
 * tall as the font (not the line's leading), as the glyphs' bounds are on
 * iOS. [fontSize] is the text's own.
 */
fun Modifier.textMarks(marks: List<TextMark>, fontSize: TextUnit, layout: () -> TextLayoutResult?): Modifier {
    if (marks.isEmpty()) return this
    return drawBehind {
        val l = layout() ?: return@drawBehind
        val size = if (fontSize.isSpecified) fontSize.toPx() else 17.dp.toPx()
        // Past the last line shown, an ellipsized text draws nothing.
        val count = if (l.lineCount == 0) 0 else minOf(l.layoutInput.text.length, l.getLineEnd(l.lineCount - 1, visibleEnd = true))
        for (m in marks) {
            val level = m.level()
            if (level <= 0.001f) continue
            val color = m.color.copy(alpha = m.color.alpha * level.coerceIn(0f, 1f))
            val dx = m.outsetX.toPx()
            val dy = m.outsetY.toPx()
            val r = CornerRadius(m.radius.toPx())
            var line = -1
            var rect: Rect? = null
            fun flush() {
                val b = rect ?: return
                rect = null
                if (b.width <= 0f) return
                val base = l.getLineBaseline(line)
                val top = base - size * 0.96f - dy
                val bottom = base + size * 0.24f + dy
                drawRoundRect(color, Offset(b.left - dx, top), Size(b.width + 2 * dx, bottom - top), r)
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
        }
    }
}
