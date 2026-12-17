// Every change the agent made to one file, oldest first, each as a line
// diff. A rewrite with a known previous version diffs against it; a fresh
// write shows all lines as added; an edit diffs old string against new.

package me.yetone.alma.artifacts

import me.yetone.alma.design.iosBottomSafeArea
import me.yetone.alma.design.iosBottomInset
import android.text.format.DateFormat
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.produceState
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.rememberTextMeasurer
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.material3.Text
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.ContentUnavailable
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.LocalNav
import me.yetone.alma.design.NavCircleButton
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Sys
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.bold
import me.yetone.alma.design.monospaced
import me.yetone.alma.design.LocalDark
import me.yetone.alma.markdown.Highlighter
import me.yetone.alma.design.semibold
import java.util.Date

@Composable
fun FileChangesView(ws: WorkspaceModel, filePath: String) {
    val nav = LocalNav.current
    val group = ws.groups.firstOrNull { it.filePath == filePath }
    val context = LocalContext.current
    val dark = LocalDark.current
    val diffs = remember(group, dark) { mutableStateMapOf<String, PreparedDiff>() }
    val scrolls = remember(group) { HashMap<String, ScrollState>() }
    LaunchedEffect(group, dark) {
        val writes = group?.writes ?: return@LaunchedEffect
        val language = Highlighter.language(filePath)
        for (w in writes) {
            if (diffs.containsKey(w.id)) continue
            diffs[w.id] = withContext(Dispatchers.Default) { prepareDiff(w, language, dark) }
        }
    }
    WorkspacePage(
        filePath.substringAfterLast('/'),
        trailing = {
            val rel = group?.relativePath
            if (rel != null && ws.workspaceId != null) {
                NavCircleButton("doc.text", "Open file") { nav?.push(WorkspaceRoute.File(rel)) }
            }
        },
    ) {
        if (group == null) {
            Box(Modifier.fillMaxSize().iosBottomSafeArea(), contentAlignment = Alignment.Center) {
                ContentUnavailable("No changes", "pencil.slash")
            }
            return@WorkspacePage
        }
        val timeFormat = remember(context) { DateFormat.getTimeFormat(context) }
        val font = IosFont.footnote.monospaced
        val measurer = rememberTextMeasurer()
        val density = LocalDensity.current
        val charWidth = remember(font, density) { with(density) { measurer.measure("0", font).size.width.toDp() } }
        val viewport = LocalConfiguration.current.screenWidthDp.dp - Theme.Spacing.gutter * 2
        // A lazy list, every diff line its own item, with the diffs and their
        // colours worked out off the main thread: a file written whole (a few
        // thousand lines, several times over) composed at once and measured
        // for its widest line froze the app until Android closed it.
        LazyColumn(
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = Theme.Spacing.gutter, end = Theme.Spacing.gutter, top = 12.dp, bottom = 12.dp + iosBottomInset),
        ) {
            item(key = "summary") {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    DiffCount(group.added, group.removed, IosFont.footnote)
                    if (group.folder.isNotEmpty()) {
                        me.yetone.alma.design.PathLine(group.folder, IosFont.footnote, Sys.secondaryLabel)
                    }
                }
            }
            group.writes.forEachIndexed { i, w ->
                item(key = "h-${w.id}") {
                    Row(
                        Modifier.padding(top = 20.dp, bottom = 8.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Sym(if (w.isEdit) "pencil.line" else "square.and.pencil", IosFont.caption.semibold, Sys.label)
                        T(if (w.isEdit) "Edited" else "Wrote", IosFont.subheadline.semibold, Sys.label)
                        T(timeFormat.format(Date.from(w.timestamp)), IosFont.footnote, Sys.secondaryLabel)
                        Spacer(Modifier.weight(1f))
                        if (group.writes.size > 1) {
                            T(
                                "${i + 1} of ${group.writes.size}",
                                IosFont.caption.copy(fontFeatureSettings = "tnum"), Sys.tertiaryLabel,
                            )
                        }
                    }
                }
                val diff = diffs[w.id]
                if (diff == null) {
                    item(key = "p-${w.id}") {
                        Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(Theme.Radius.code)).background(Theme.Surface.code).padding(16.dp), contentAlignment = Alignment.Center) {
                            CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp, color = Sys.secondaryLabel)
                        }
                    }
                } else {
                    val width = maxOf(viewport, diff.gutter * 2 + 18.dp + 12.dp + charWidth * diff.columns)
                    val last = diff.rows.size - 1
                    itemsIndexed(diff.rows, key = { _, row -> "r-${w.id}-${row.id}" }) { j, row ->
                        val top = if (j == 0) Theme.Radius.code else 0.dp
                        val bottom = if (j == last) Theme.Radius.code else 0.dp
                        val scroll = scrolls.getOrPut(w.id) { ScrollState(0) }
                        Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(top, top, bottom, bottom)).background(Theme.Surface.code)) {
                            when (row) {
                                is LineDiff.Row.LineRow -> Box(Modifier.horizontalScroll(scroll)) {
                                    val l = row.line
                                    val side = if (l.op == LineDiff.Op.Delete) diff.oldLines else diff.newLines
                                    val n = (if (l.op == LineDiff.Op.Delete) l.oldNumber else l.newNumber) ?: 0
                                    val colored = side.getOrNull(n - 1)?.takeIf { l.text.isNotEmpty() && it.text == l.text }
                                    Box(Modifier.width(width)) { DiffLine(l, diff.gutter, colored) }
                                }
                                is LineDiff.Row.Gap -> DiffGap(row.count, diff.gutter)
                            }
                        }
                    }
                }
            }
        }
    }
}

/** One write's diff, ready to draw. */
private class PreparedDiff(
    val rows: List<LineDiff.Row>,
    val oldLines: List<AnnotatedString>,
    val newLines: List<AnnotatedString>,
    val gutter: androidx.compose.ui.unit.Dp,
    /** The widest line, in monospace cells (a wide character counts two). */
    val columns: Int,
)

/** Lines past this many cells are clipped, not scrolled to. */
private const val MAX_COLUMNS = 1_000

private fun prepareDiff(w: FileWrite, language: String, dark: Boolean): PreparedDiff {
    val (old, new) = diffSides(w)
    val rows = LineDiff.rows(LineDiff.diff(old, new))
    var maxNo = 1
    var columns = 1
    for (r in rows) {
        val l = (r as? LineDiff.Row.LineRow)?.line ?: continue
        maxNo = maxOf(maxNo, l.oldNumber ?: 0, l.newNumber ?: 0)
        if (columns < MAX_COLUMNS) {
            var c = 0
            for (ch in l.text) c += if (ch.code >= 0x1100) 2 else if (ch == '\t') 4 else 1
            columns = minOf(MAX_COLUMNS, maxOf(columns, c))
        }
    }
    return PreparedDiff(
        rows,
        highlightedLines(old, language, dark),
        highlightedLines(new, language, dark),
        (maxOf(2, maxNo.toString().length) * 8 + 10).dp,
        columns,
    )
}

private fun diffSides(w: FileWrite): Pair<String, String> = when (val k = w.kind) {
    is FileWrite.Kind.Write -> (k.previous ?: "") to k.content
    is FileWrite.Kind.Edit -> k.old to k.new
}

/** Past this a side stays plain, as the file preview does. */
private const val HIGHLIGHT_CAP = 40_000

/**
 * Each side highlighted whole (a line alone loses the string or comment it
 * sits inside) for the file's language, then split into lines as
 * `LineDiff.lines` splits it; empty when there is no language.
 */
private fun highlightedLines(text: String, language: String, dark: Boolean): List<AnnotatedString> {
    if (language.isEmpty() || text.isEmpty() || text.length > HIGHLIGHT_CAP) return emptyList()
    val attr = Highlighter.attributed(text, language, dark)
    val out = ArrayList<AnnotatedString>()
    var start = 0
    for (i in attr.text.indices) {
        if (attr.text[i] == '\n') {
            out.add(attr.subSequence(start, i))
            start = i + 1
        }
    }
    if (start < attr.length) out.add(attr.subSequence(start, attr.length))
    return out
}

/**
 * A line diff; with the file's [path] and the two sides diffed, each line
 * takes its colours from the side it is on. The gutter counts from
 * [firstLine] (an edit's start_line); the colours still go by the sides' lines.
 */
@Composable
fun DiffView(rows: List<LineDiff.Row>, path: String = "", old: String = "", new: String = "", firstLine: Int = 1) {
    val dark = LocalDark.current
    val language = remember(path) { Highlighter.language(path) }
    val highlighted by produceState(
        initialValue = emptyList<AnnotatedString>() to emptyList(),
        old, new, language, dark,
    ) {
        if (language.isEmpty() || (old.isEmpty() && new.isEmpty())) {
            value = emptyList<AnnotatedString>() to emptyList()
        } else {
            value = withContext(Dispatchers.Default) {
                highlightedLines(old, language, dark) to highlightedLines(new, language, dark)
            }
        }
    }
    val (oldLines, newLines) = highlighted
    val gutterWidth = remember(rows) {
        val maxNo = rows.mapNotNull { r -> (r as? LineDiff.Row.LineRow)?.line?.let { maxOf(it.oldNumber ?: 0, it.newNumber ?: 0) } }.maxOrNull() ?: 1
        (maxOf(2, (maxNo + firstLine - 1).toString().length) * 8 + 10).dp
    }
    val screenWidth = LocalConfiguration.current.screenWidthDp.dp
    val shape = RoundedCornerShape(Theme.Radius.code)
    Box(
        Modifier.fillMaxWidth().clip(shape).background(Theme.Surface.code)
            .border(1.dp, Theme.Surface.separator.copy(alpha = 0.5f), shape),
    ) {
        Box(Modifier.horizontalScroll(rememberScrollState())) {
            Column(Modifier.widthIn(min = screenWidth - Theme.Spacing.gutter * 2).width(IntrinsicSize.Max)) {
                rows.forEach { row ->
                    key(row.id) {
                        when (row) {
                            is LineDiff.Row.LineRow -> {
                                val l = row.line
                                val side = if (l.op == LineDiff.Op.Delete) oldLines else newLines
                                val n = (if (l.op == LineDiff.Op.Delete) l.oldNumber else l.newNumber) ?: 0
                                val colored = side.getOrNull(n - 1)?.takeIf { l.text.isNotEmpty() && it.text == l.text }
                                DiffLine(l, gutterWidth, colored, firstLine)
                            }
                            is LineDiff.Row.Gap -> DiffGap(row.count, gutterWidth)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun DiffLine(l: LineDiff.Line, gutterWidth: androidx.compose.ui.unit.Dp, colored: AnnotatedString? = null, firstLine: Int = 1) {
    val font = IosFont.footnote.monospaced
    val fill = when (l.op) {
        LineDiff.Op.Insert -> Diff.addedFill.value.copy(alpha = Diff.fillAlpha)
        LineDiff.Op.Delete -> Diff.removedFill.value.copy(alpha = Diff.fillAlpha)
        else -> Color.Transparent
    }
    Row(Modifier.fillMaxWidth().background(fill).padding(vertical = 1.5.dp)) {
        T(l.oldNumber?.let { (it + firstLine - 1).toString() } ?: "", font, Sys.tertiaryLabel, Modifier.width(gutterWidth), maxLines = 1, align = TextAlign.End)
        T(l.newNumber?.let { (it + firstLine - 1).toString() } ?: "", font, Sys.tertiaryLabel, Modifier.width(gutterWidth), maxLines = 1, align = TextAlign.End)
        T(
            when (l.op) { LineDiff.Op.Insert -> "+"; LineDiff.Op.Delete -> "−"; else -> " " },
            font,
            when (l.op) { LineDiff.Op.Insert -> Diff.addedText.value; LineDiff.Op.Delete -> Diff.removedText.value; else -> Color.Transparent },
            Modifier.width(18.dp), maxLines = 1, align = TextAlign.Center,
        )
        if (colored != null) {
            Text(colored, Modifier.padding(end = 12.dp), style = font, maxLines = 1, softWrap = false, overflow = TextOverflow.Clip)
        } else {
            T(l.text.ifEmpty { " " }, font, Sys.label, Modifier.padding(end = 12.dp), maxLines = 1, overflow = TextOverflow.Clip)
        }
    }
}

@Composable
private fun DiffGap(count: Int, gutterWidth: androidx.compose.ui.unit.Dp) {
    Row(
        Modifier.fillMaxWidth().background(Theme.Surface.separator.copy(alpha = 0.25f))
            .padding(vertical = 5.dp).padding(start = gutterWidth * 2 + 18.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Sym("ellipsis", IosFont.caption2.bold, Sys.tertiaryLabel)
        T("$count unchanged line${if (count == 1) "" else "s"}", IosFont.caption, Sys.tertiaryLabel)
    }
}
