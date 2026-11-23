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
import androidx.compose.runtime.Composable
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
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                .padding(horizontal = Theme.Spacing.gutter)
                .padding(top = 12.dp, bottom = 12.dp + iosBottomInset),
            verticalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                DiffCount(group.added, group.removed, IosFont.footnote)
                if (group.folder.isNotEmpty()) {
                    me.yetone.alma.design.PathLine(group.folder, IosFont.footnote, Sys.secondaryLabel)
                }
            }
            group.writes.forEachIndexed { i, w ->
                key(w.id) {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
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
                        val (old, new) = remember(w) { diffSides(w) }
                        DiffView(remember(w) { LineDiff.rows(LineDiff.diff(old, new)) }, filePath, old, new)
                    }
                }
            }
        }
    }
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
 * takes its colours from the side it is on.
 */
@Composable
fun DiffView(rows: List<LineDiff.Row>, path: String = "", old: String = "", new: String = "") {
    val dark = LocalDark.current
    val language = remember(path) { Highlighter.language(path) }
    val oldLines = remember(old, language, dark) { highlightedLines(old, language, dark) }
    val newLines = remember(new, language, dark) { highlightedLines(new, language, dark) }
    val gutterWidth = remember(rows) {
        val maxNo = rows.mapNotNull { r -> (r as? LineDiff.Row.LineRow)?.line?.let { maxOf(it.oldNumber ?: 0, it.newNumber ?: 0) } }.maxOrNull() ?: 1
        (maxOf(2, maxNo.toString().length) * 8 + 10).dp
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
                                DiffLine(l, gutterWidth, colored)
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
private fun DiffLine(l: LineDiff.Line, gutterWidth: androidx.compose.ui.unit.Dp, colored: AnnotatedString? = null) {
    val font = IosFont.footnote.monospaced
    val fill = when (l.op) {
        LineDiff.Op.Insert -> Diff.addedFill.value.copy(alpha = Diff.fillAlpha)
        LineDiff.Op.Delete -> Diff.removedFill.value.copy(alpha = Diff.fillAlpha)
        else -> Color.Transparent
    }
    Row(Modifier.fillMaxWidth().background(fill).padding(vertical = 1.5.dp)) {
        T(l.oldNumber?.toString() ?: "", font, Sys.tertiaryLabel, Modifier.width(gutterWidth), maxLines = 1, align = TextAlign.End)
        T(l.newNumber?.toString() ?: "", font, Sys.tertiaryLabel, Modifier.width(gutterWidth), maxLines = 1, align = TextAlign.End)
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
