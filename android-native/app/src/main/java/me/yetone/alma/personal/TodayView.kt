// The Today page beside Chat and Routines: Today / Yesterday / Earlier, what
// needs the user pinned on top in its status colour, then one row a run
// (where it came from, a line of what came of it, its files, the time),
// and the runs with nothing to say folded into one line at the end. A row
// opens the message it was reported in. See PersonalToday.kt.

package me.yetone.alma.personal

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.positionInParent
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import me.yetone.alma.agents.HerdrSent
import me.yetone.alma.app.AppModel
import me.yetone.alma.artifacts.FileKind
import me.yetone.alma.design.*
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.roundToInt

/**
 * The page, loaded as it shows, on the computer coming back, on each
 * personal state change (a run ended, an approval came in) and on a pull.
 * [open] takes a tapped row.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TodayView(app: AppModel, model: TodayModel, top: Dp, open: (TodayRow) -> Unit) {
    val scope = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    val seeded = remember { DevFlags.env("ALMA_DEV_TODAY") }
    LaunchedEffect(seeded) {
        if (seeded == null) return@LaunchedEffect
        model.seed(TodaySpan.Today, TodaySamples.page(seeded))
        model.seed(TodaySpan.Earlier, TodaySamples.earlier)
    }
    val online = app.status.isOnline
    val tick = app.personalRuns.tick
    LaunchedEffect(model.span, online, tick, app.pairing?.id, app.connectionGeneration) {
        if (!online || seeded != null) return@LaunchedEffect
        model.load(app.api)
    }
    PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = {
            refreshing = true
            scope.launch {
                if (seeded == null) model.load(app.api)
                refreshing = false
            }
        },
        modifier = Modifier.fillMaxSize(),
    ) {
        TodayContent(model, top, open)
    }
}

@Composable
fun TodayContent(model: TodayModel, top: Dp, open: (TodayRow) -> Unit) {
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState())
            .padding(horizontal = Theme.Spacing.gutter)
            .padding(top = top + 12.dp, bottom = 32.dp)
            .navigationBarsPadding(),
    ) {
        SpanSwitch(model.span) { model.span = it }
        Spacer(Modifier.height(18.dp))
        val page = model.page
        when {
            page != null -> PageBody(model.span, page, open)
            model.needsMacUpdate -> Note("arrow.down.circle.fill", "Update Alma on your computer")
            model.error != null -> Note("exclamationmark.circle", model.error ?: "Couldn't load")
            else -> repeat(3) {
                Box(Modifier.fillMaxWidth().height(64.dp).clip(RoundedCornerShape(22.dp)).background(Theme.Personal.glassLight))
                Spacer(Modifier.height(8.dp))
            }
        }
    }
}

@Composable
private fun PageBody(span: TodaySpan, page: TodayPage, open: (TodayRow) -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(18.dp)) {
        if (page.attention.isNotEmpty()) {
            Group(if (L10n.chinese) L10n.tr("Needs you (Today)") else "Needs you", Theme.Personal.amber) {
                page.attention.forEachIndexed { i, r ->
                    key(r.id) { RowView(r, attention = true, open = open) }
                    if (i < page.attention.size - 1) Hairline0()
                }
            }
        }
        if (page.isEmpty) {
            Note("sun.max", span.emptyText)
        } else if (span == TodaySpan.Earlier) {
            for ((day, rows) in TodayModel.byDay(page.items)) {
                key(day?.toString() ?: "-") { Group(dayTitle(day), null) { Rows(rows, open) } }
            }
        } else if (page.items.isNotEmpty()) {
            Box(Modifier.fillMaxWidth().personalGlass(RoundedCornerShape(22.dp)).padding(horizontal = 14.dp)) {
                Column { Rows(page.items, open) }
            }
        }
        if (page.quiet.isNotEmpty()) Quiet(page.quiet, open)
    }
}

@Composable
private fun Rows(rows: List<TodayRow>, open: (TodayRow) -> Unit) {
    rows.forEachIndexed { i, r ->
        key(r.id) { RowView(r, attention = false, open = open) }
        if (i < rows.size - 1) Hairline0()
    }
}

/** A titled card of rows; [dot] marks what waits for the user. */
@Composable
private fun Group(title: String, dot: Color?, content: @Composable ColumnScope.() -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(Modifier.padding(start = 4.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            if (dot != null) Box(Modifier.size(7.dp).clip(CircleShape).background(dot))
            T(title, sysFont(13, FontWeight.Medium), Theme.Personal.mutedOnPage, maxLines = 1)
        }
        Column(Modifier.fillMaxWidth().personalGlass(RoundedCornerShape(22.dp)).padding(horizontal = 14.dp), content = content)
    }
}

/** Where a row came from, as a glyph. */
private fun symbol(r: TodayRow): String = when {
    r.kind == "approval" -> "hand.raised.fill"
    r.status == "failed" -> "exclamationmark.triangle.fill"
    r.kind == "herdr" || r.herdrPaneId != null -> "terminal"
    r.kind == "dispatch" -> "paperplane.fill"
    r.kind == "inbound" -> "envelope.fill"
    else -> "clock"
}

@Composable
private fun tint(r: TodayRow, attention: Boolean): Color = when {
    !attention -> Theme.Personal.ink
    r.isFailure -> Theme.Personal.red
    else -> Theme.Personal.amber
}

private val timeFormat = DateTimeFormatter.ofPattern("HH:mm")

@Composable
private fun RowView(r: TodayRow, attention: Boolean, open: (TodayRow) -> Unit) {
    val opens = r.messageId != null || r.herdrPaneId != null || r.runThreadId != null
    val tint = tint(r, attention)
    Row(
        Modifier.fillMaxWidth()
            .pressableRow(enabled = opens) {
                Haptics.selection()
                open(r)
            }
            .padding(vertical = 11.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(
            Modifier.size(28.dp).clip(CircleShape).background(tint.copy(alpha = if (attention) 0.16f else 0.07f)),
            contentAlignment = Alignment.Center,
        ) {
            Sym(symbol(r), 13.dp, if (attention) tint else Theme.Personal.muted)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                T(r.title, sysFont(15, FontWeight.Medium), Theme.Personal.ink, Modifier.weight(1f), maxLines = 1)
                r.at?.let { T(it.atZone(ZoneId.systemDefault()).format(timeFormat), sysFont(13), Theme.Personal.muted, maxLines = 1) }
            }
            if (r.summary.isNotEmpty()) {
                T(r.summary, sysFont(13), if (attention && r.isFailure) tint else Theme.Personal.muted, Modifier.fillMaxWidth(), maxLines = 1)
            }
            if (r.files.isNotEmpty()) Files(r.files)
        }
    }
}

/** Up to three files, then "+N"; one shrinks before the next is dropped. */
@Composable
private fun Files(files: List<TodayFile>) {
    val shown = files.take(3)
    Row(Modifier.fillMaxWidth().padding(top = 4.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        shown.forEach { f -> key(f.path) { FileChip(f, Modifier.weight(1f, fill = false)) } }
        if (files.size > shown.size) T("+${files.size - shown.size}", sysFont(12, FontWeight.Medium), Theme.Personal.muted, maxLines = 1)
    }
}

/** A file the run handed over: tapping fetches it from the computer and opens it, as in the chat. */
@Composable
private fun FileChip(f: TodayFile, modifier: Modifier) {
    val app = me.yetone.alma.app.LocalApp.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember(f.path) { mutableStateOf(false) }
    val route = AlmaApi.backendImagePath(f.path)
    Row(
        modifier.widthIn(max = 160.dp).height(26.dp).clip(RoundedCornerShape(9.dp)).background(Theme.Personal.well)
            .semantics { contentDescription = f.name }
            .pressable(enabled = !busy && route != null) {
                val backend = app?.backend ?: return@pressable
                busy = true
                scope.launch {
                    try {
                        HerdrSent.open(context, HerdrSent.downloadFrom(context, backend, route!!, f.path))
                    } catch (e: kotlinx.coroutines.CancellationException) {
                        throw e
                    } catch (_: Throwable) {
                        Haptics.notify(Haptics.Notify.Error)
                    }
                    busy = false
                }
            }
            .padding(horizontal = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(5.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (busy) Spinner(11.dp, Theme.Personal.muted) else Sym(FileKind.of(f.name, isDirectory = false).symbol, 11.dp, Theme.Personal.muted)
        // The end of a name goes, never its middle.
        T(f.name, sysFont(12, FontWeight.Medium), Theme.Personal.ink, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** "N more with nothing to report", folded; opened, the rows show dimmed. */
@Composable
private fun Quiet(rows: List<TodayRow>, open: (TodayRow) -> Unit) {
    var shown by rememberSaveable(rows.size) { mutableStateOf(false) }
    val reduce = LocalReduceMotion.current
    val turn by animateFloatAsState(if (shown) 90f else 0f, tween(if (reduce) 0 else 200, easing = Motion.move), label = "quiet-chevron")
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
                .pressableRow {
                    Haptics.selection()
                    shown = !shown
                }
                .padding(horizontal = 4.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            T("${rows.size} more with nothing to report", sysFont(13, FontWeight.Medium), Theme.Personal.mutedOnPage, Modifier.weight(1f, fill = false), maxLines = 1)
            Box(Modifier.graphicsLayer { rotationZ = turn }) { Sym("chevron.right", 10.dp, Theme.Personal.mutedOnPage) }
        }
        AnimatedVisibility(
            shown,
            enter = if (reduce) fadeIn(tween(150)) else fadeIn(tween(220, easing = Motion.enter)) + expandVertically(tween(240, easing = Motion.enter)),
            exit = if (reduce) fadeOut(tween(120)) else fadeOut(tween(150, easing = Motion.enter)) + shrinkVertically(tween(180, easing = Motion.enter)),
        ) {
            Column(Modifier.fillMaxWidth().personalGlass(RoundedCornerShape(22.dp), shadow = false).padding(horizontal = 14.dp).alpha(0.6f)) {
                Rows(rows, open)
            }
        }
    }
}

@Composable
private fun Note(symbol: String, text: String) {
    Column(
        Modifier.fillMaxWidth().padding(vertical = 44.dp, horizontal = 16.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Sym(symbol, 26.dp, Theme.Personal.mutedOnPage)
        T(text, sysFont(16, FontWeight.SemiBold), Theme.Personal.mutedOnPage, maxLines = 2)
    }
}

/** "Mon, Nov 23" / "11月23日 周一". */
private fun dayTitle(day: LocalDate?): String {
    day ?: return ""
    return if (L10n.chinese) day.format(DateTimeFormatter.ofPattern("M月d日 EEE", Locale.SIMPLIFIED_CHINESE))
    else day.format(DateTimeFormatter.ofPattern("EEE, MMM d", Locale.US))
}

/** Today | Yesterday | Earlier: the tab switch's capsule, smaller, at the page's start. */
@Composable
private fun SpanSwitch(span: TodaySpan, set: (TodaySpan) -> Unit) {
    val density = LocalDensity.current
    val bounds = remember { mutableStateMapOf<TodaySpan, Pair<Float, Float>>() }
    val b = bounds[span]
    val x by animateFloatAsState(b?.first ?: 0f, Motion.snappy(), label = "span-chip-x")
    val w by animateFloatAsState(b?.second ?: 0f, Motion.snappy(), label = "span-chip-w")
    Box(Modifier.personalGlass(CircleShape).padding(2.dp)) {
        if (b != null) {
            Box(Modifier.offset { IntOffset(x.roundToInt(), 0) }.width(with(density) { w.toDp() }).height(30.dp).personalChip(CircleShape))
        }
        Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
            for (s in TodaySpan.entries) {
                val on = s == span
                Box(
                    Modifier.height(30.dp)
                        .onPlaced { c -> bounds[s] = c.positionInParent().x to c.size.width.toFloat() }
                        .clip(CircleShape)
                        .pressable(scale = 1f, dim = 1f) {
                            if (s == span) return@pressable
                            Haptics.selection()
                            set(s)
                        }
                        .padding(horizontal = 14.dp)
                        .semantics { selected = on },
                    contentAlignment = Alignment.Center,
                ) {
                    T(s.label, sysFont(14, if (on) FontWeight.SemiBold else FontWeight.Medium), if (on) Theme.Personal.ink else Theme.Personal.muted, maxLines = 1)
                }
            }
        }
    }
}
