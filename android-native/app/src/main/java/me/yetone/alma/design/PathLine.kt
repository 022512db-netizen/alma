// A folder path on one line. What tells folders apart is the end of the
// path, so when it doesn't fit, whole leading folders give way to "…"
// (`~/…/projects/alma`), never a cut through the middle of a name
// (`~/workspa…rojects/alma` read as neither). Only a last folder too long
// on its own is cut, at its end.
// Port of Design/PathLine.swift.

package me.yetone.alma.design

import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints

object PathTail {
    /** The path, then shorter and shorter forms that keep its anchor
     *  (`~`, `/` or nothing for a relative path) and its last folders. */
    fun candidates(path: String): List<String> {
        var p = path
        while (p.length > 1 && p.endsWith("/")) p = p.dropLast(1)
        val anchor: String
        val rest: String
        when {
            p == "~" || p.startsWith("~/") -> { anchor = "~/"; rest = p.drop(minOf(2, p.length)) }
            p.startsWith("/") -> { anchor = "/"; rest = p.drop(1) }
            else -> { anchor = ""; rest = p }
        }
        val parts = rest.split("/").filter { it.isNotEmpty() }
        val out = mutableListOf(p)
        if (parts.size <= 1) return out
        for (keep in parts.size - 1 downTo 1) out.add(anchor + "…/" + parts.takeLast(keep).joinToString("/"))
        return out
    }
}

/** The longest form of [path] that fits the width offered; the shortest
 *  takes whatever room is left, cut at its end. */
@Composable
fun PathLine(path: String, style: TextStyle, color: Color, modifier: Modifier = Modifier) {
    val forms = remember(path) { PathTail.candidates(path) }
    val measurer = rememberTextMeasurer()
    BoxWithConstraints(modifier.semantics { contentDescription = path }) {
        val max = constraints.maxWidth
        val form = if (max == Constraints.Infinity) forms.first() else forms.firstOrNull { f ->
            measurer.measure(f, style, maxLines = 1, softWrap = false).size.width <= max
        } ?: forms.last()
        T(form, style, color, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
