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
                    T(group.folder, IosFont.footnote, Sys.secondaryLabel, maxLines = 1, overflow = TextOverflow.StartEllipsis)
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
                        DiffView(remember(w) { diffRows(w) })
                    }
                }
            }
        }
    }
}

private fun diffRows(w: FileWrite): List<LineDiff.Row> = when (val k = w.kind) {
    is FileWrite.Kind.Write ->
        if (k.previous != null) LineDiff.rows(LineDiff.diff(k.previous, k.content))
        else LineDiff.rows(LineDiff.diff("", k.content))
    is FileWrite.Kind.Edit -> LineDiff.rows(LineDiff.diff(k.old, k.new))
}

@Composable
fun DiffView(rows: List<LineDiff.Row>) {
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
                            is LineDiff.Row.LineRow -> DiffLine(row.line, gutterWidth)
                            is LineDiff.Row.Gap -> DiffGap(row.count, gutterWidth)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun DiffLine(l: LineDiff.Line, gutterWidth: androidx.compose.ui.unit.Dp) {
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
        T(l.text.ifEmpty { " " }, font, Sys.label, Modifier.padding(end = 12.dp), maxLines = 1, overflow = TextOverflow.Clip)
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
