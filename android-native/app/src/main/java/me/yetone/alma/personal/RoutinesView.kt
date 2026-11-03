// Routines: the computer's scheduled jobs, as things Alma does for you on
// a clock. One frosted card each (what, when, how the last run went) and a
// switch. Making one is a sentence in the chat, so the page ends with that,
// not a form. Port of Personal/RoutinesView.swift.

package me.yetone.alma.personal

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.*
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.ErrorText
import me.yetone.alma.support.Haptics
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

class RoutinesModel {
    var routines by mutableStateOf<List<Routine>>(emptyList())
    var loaded by mutableStateOf(false); private set
    var error by mutableStateOf<String?>(null); private set

    suspend fun load(api: AlmaApi?) {
        api ?: return
        try {
            val list = api.routines()
            routines = list.sortedWith(compareBy<Routine> { !it.enabled }.thenBy { RoutineSchedule.sortKey(it) })
            error = null
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Throwable) {
            if (!loaded) error = ErrorText.of(e, "Couldn't load routines.")
        }
        loaded = true
    }

    suspend fun set(r: Routine, enabled: Boolean, api: AlmaApi?) {
        api ?: return
        if (routines.none { it.id == r.id }) return
        routines = routines.map { if (it.id == r.id) it.copy(enabled = enabled) else it }
        try {
            val fresh = api.setRoutine(r.id, enabled)
            if (fresh != null) routines = routines.map { if (it.id == r.id) fresh else it }
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Throwable) {
            // The computer said no: put the switch back where it is.
            routines = routines.map { if (it.id == r.id) it.copy(enabled = !enabled) else it }
            Haptics.notify(Haptics.Notify.Error)
        }
    }

    suspend fun delete(r: Routine, api: AlmaApi?) {
        api ?: return
        val before = routines
        routines = routines.filter { it.id != r.id }
        try { api.deleteRoutine(r.id) } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Throwable) { routines = before }
    }
}

/** [top] is the room the header floating over the page takes. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RoutinesView(top: Dp, onNew: () -> Unit) {
    val app = LocalApp.current ?: return
    val model = remember { RoutinesModel() }
    val activity = remember { PersonalActivityModel() }
    var open by remember { mutableStateOf<Routine?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(app.connectionGeneration) {
        val personal = async { activity.load(app.api) }
        model.load(app.api)
        personal.await()
        if (DevFlags.env("ALMA_DEV_SCREEN") == "routine") open = model.routines.firstOrNull()
    }
    // Background runs move while this page is open; keep it current.
    LaunchedEffect(app.connectionGeneration) {
        while (true) {
            delay(15_000)
            activity.load(app.api)
        }
    }

    PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = {
            refreshing = true
            scope.launch {
                val personal = async { activity.load(app.api) }
                model.load(app.api)
                personal.await()
                refreshing = false
            }
        },
        modifier = Modifier.fillMaxSize(),
    ) {
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState())
                .padding(horizontal = Theme.Spacing.gutter)
                .padding(top = top + 12.dp, bottom = 32.dp)
                .navigationBarsPadding()
                .animateContentSize(),
        ) {
            Box(Modifier.padding(horizontal = 4.dp).padding(bottom = 18.dp)) { Headline(model) }
            PersonalActivitySection(app, activity)
            if (activity.available || activity.needsMacUpdate) Spacer(Modifier.height(18.dp))
            if (!model.loaded) {
                repeat(3) {
                    Box(Modifier.fillMaxWidth().height(76.dp).clip(RoundedCornerShape(22.dp)).background(Theme.Personal.glassLight))
                    Spacer(Modifier.height(8.dp))
                }
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    model.routines.forEach { r ->
                        key(r.id) {
                            RoutineCard(r, toggle = { on ->
                                Haptics.selection()
                                scope.launch { model.set(r, on, app.api) }
                            }, open = { open = r })
                        }
                    }
                }
            }
            Spacer(Modifier.height(14.dp))
            NewCard(onNew)
        }
    }

    open?.let { r ->
        IosSheet(onDismiss = { open = null }, background = Theme.Personal.page) {
            RoutineDetailView(app, r, model) { open = null }
        }
    }
}

@Composable
private fun Headline(model: RoutinesModel) {
    val on = model.routines.count { it.enabled }
    val err = model.error
    when {
        err != null -> TwoTone("Routines aren’t reachable.", err)
        model.loaded && model.routines.isEmpty() -> TwoTone("No routines yet.", "Ask Alma to do something on a schedule and it shows up here.")
        model.loaded -> TwoTone(if (on == 1) "1 routine." else "$on routines.", "Alma tells you in the chat when one is done.")
        else -> TwoTone("Routines", "")
    }
}

@Composable
private fun NewCard(onNew: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().height(54.dp)
            .pressable {
                Haptics.impact(Haptics.Impact.Light)
                onNew()
            }
            .personalGlass(RoundedCornerShape(21.dp))
            .padding(start = 9.dp, end = 14.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.height(36.dp).personalChip(RoundedCornerShape(12.dp)).padding(horizontal = 12.dp), contentAlignment = Alignment.Center) {
            T("New", sysFont(15, FontWeight.SemiBold), Theme.Personal.ink)
        }
        T("Or just say it in the chat", sysFont(15), Theme.Personal.ink, Modifier.weight(1f), maxLines = 1)
    }
}

@Composable
private fun RoutineCard(routine: Routine, toggle: (Boolean) -> Unit, open: () -> Unit) {
    val look = RoutineLook.of(routine)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 76.dp)
            .personalGlass(RoundedCornerShape(22.dp))
            .padding(start = 12.dp, end = 14.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier.weight(1f).heightIn(min = 76.dp).pressableRow(onClick = open),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            // `.saturation(0.2)` when off.
            val grey = Color(0.299f * look.tint.red + 0.587f * look.tint.green + 0.114f * look.tint.blue, 0.299f * look.tint.red + 0.587f * look.tint.green + 0.114f * look.tint.blue, 0.299f * look.tint.red + 0.587f * look.tint.green + 0.114f * look.tint.blue)
            PersonalTile(look.symbol, if (routine.enabled) look.tint else lerp(grey, look.tint, 0.2f))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                T(routine.name, sysFont(16, FontWeight.SemiBold), Theme.Personal.ink, maxLines = 1)
                T(RoutineSchedule.line(routine), sysFont(13), Theme.Personal.muted, maxLines = 1)
            }
        }
        IosToggle(routine.enabled, toggle)
    }
}

/**
 * What a routine is about, guessed from its name: a glyph and a colour,
 * so a list of them can be told apart at a glance.
 */
object RoutineLook {
    data class Look(val symbol: String, val tint: Color)

    @Composable
    fun of(r: Routine): Look {
        // The name decides; the prompt only when the name says nothing.
        match(r.name.lowercase())?.let { return it }
        match(r.prompt.take(80).lowercase())?.let { return it }
        val palette = listOf(Theme.Personal.blue, Theme.Personal.teal, Theme.Personal.violet, Theme.Personal.amber, Theme.Personal.coral)
        var h = 0
        r.id.codePoints().forEach { h = (h * 31 + it) and 0xffff }
        return Look(if (r.kind == Routine.Kind.Every) "arrow.clockwise" else "clock.fill", palette[h % palette.size])
    }

    @Composable
    private fun match(n: String): Look? {
        fun has(vararg words: String) = words.any { n.contains(it) }
        return when {
            has("morning", "brief", "digest", "早", "汇总", "日报") -> Look("sun.max.fill", Theme.Personal.amber)
            has("memory", "sleep", "night", "记忆", "整理", "夜") -> Look("moon.fill", Theme.Personal.violet)
            has("depend", "update", "upgrade", "git", "pr ", "release", "build", "依赖", "发布") -> Look("arrow.triangle.branch", Theme.Personal.graphite)
            has("read", "article", "news", "rss", "读", "文章", "新闻") -> Look("book.fill", Theme.Personal.coral)
            has("bill", "invoice", "archive", "receipt", "账单", "归档", "发票") -> Look("archivebox.fill", Theme.Personal.teal)
            has("mail", "email", "inbox", "邮件") -> Look("envelope.fill", Theme.Personal.blue)
            has("calendar", "meeting", "日历", "会议") -> Look("calendar", Theme.Personal.red)
            has("flight", "travel", "trip", "机票", "出行") -> Look("airplane", Theme.Personal.navy)
            else -> null
        }
    }
}

/** Cron and interval schedules, said the way a person would. */
object RoutineSchedule {
    private val weekdays = listOf("Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat")

    fun describe(r: Routine): String = when (r.kind) {
        Routine.Kind.Every -> "Every " + interval(r.schedule)
        Routine.Kind.At -> {
            val d = me.yetone.alma.support.Iso.parse(r.schedule)
            if (d == null) r.schedule
            else DateTimeFormatter.ofPattern("MMM d, HH:mm", Locale.getDefault()).format(d.atZone(ZoneId.systemDefault()))
        }
        Routine.Kind.Cron -> cron(r.schedule) ?: r.schedule
    }

    /** "Daily 07:30 · 2 hr. ago", or "… · Paused". */
    fun line(r: Routine): String {
        val time = describe(r)
        if (!r.enabled) return "$time · Paused"
        val last = r.lastRunAt ?: return "$time · Not run yet"
        return "$time · " + me.yetone.alma.threads.relative(last.toEpochMilli())
    }

    /** Enabled-first lists are then ordered by time of day. */
    fun sortKey(r: Routine): String {
        if (r.kind != Routine.Kind.Cron) return "9" + r.name
        val f = r.schedule.split(" ").filter { it.isNotEmpty() }
        val m = f.getOrNull(0)?.toIntOrNull()
        val h = f.getOrNull(1)?.toIntOrNull()
        if (f.size < 5 || m == null || h == null) return "8" + r.name
        return "%d%02d%02d".format(if (f[4] == "*" && f[2] == "*") 0 else 1, h, m)
    }

    private fun interval(s: String): String {
        if (s.isEmpty()) return s
        val n = s.dropLast(1)
        return when (s.last()) {
            'm' -> if (n == "1") "minute" else "$n min"
            'h' -> if (n == "1") "hour" else "$n hours"
            'd' -> if (n == "1") "day" else "$n days"
            's' -> "$n s"
            else -> s
        }
    }

    private fun cron(s: String): String? {
        val f = s.split(" ").filter { it.isNotEmpty() }
        if (f.size != 5) return null
        val m = f[0].toIntOrNull() ?: return null
        val (hour, dom, month, dow) = listOf(f[1], f[2], f[3], f[4])
        if (hour == "*") return if (m == 0) "Hourly" else "Hourly at :%02d".format(m)
        if (hour.startsWith("*/")) hour.drop(2).toIntOrNull()?.let { return "Every $it hours" }
        val h = hour.toIntOrNull() ?: return null
        if (month != "*") return null
        val time = "%02d:%02d".format(h, m)
        if (dom == "*" && dow == "*") return "Daily $time"
        if (dom == "*") {
            if (dow == "1-5") return "Weekdays $time"
            if (dow == "0,6" || dow == "6,0") return "Weekends $time"
            val days = dow.split(",").mapNotNull { it.toIntOrNull() }.map { weekdays[it % 7] }
            if (days.isEmpty()) return null
            return days.joinToString(", ") + " " + time
        }
        if (dow == "*") dom.toIntOrNull()?.let { return "Monthly, ${ordinal(it)} $time" }
        return null
    }

    private fun ordinal(n: Int): String {
        val suffix = when {
            n % 10 == 1 && n % 100 != 11 -> "st"
            n % 10 == 2 && n % 100 != 12 -> "nd"
            n % 10 == 3 && n % 100 != 13 -> "rd"
            else -> "th"
        }
        return "$n$suffix"
    }
}

/** One routine: what it asks Alma, when, how its last runs went; run it now or remove it. */
@Composable
internal fun RoutineDetailView(app: AppModel, routine: Routine, model: RoutinesModel, dismiss: () -> Unit) {
    val look = RoutineLook.of(routine)
    var runs by remember { mutableStateOf<List<RoutineRun>>(emptyList()) }
    var running by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(routine.id) {
        runs = try { app.api?.routineRuns(routine.id) ?: emptyList() } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Throwable) { emptyList() }
    }

    Column(
        Modifier.fillMaxWidth().verticalScroll(rememberScrollState())
            .padding(horizontal = Theme.Spacing.gutter).padding(bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Row(Modifier.padding(top = 22.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
            PersonalTile(look.symbol, look.tint)
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                T(routine.name, sysFont(20, FontWeight.SemiBold), Theme.Personal.ink)
                T(RoutineSchedule.describe(routine), sysFont(14), Theme.Personal.muted)
            }
        }

        if (routine.prompt.isNotEmpty()) {
            Column(
                Modifier.fillMaxWidth().personalGlass(RoundedCornerShape(24.dp)).padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                T("What Alma does", sysFont(13, FontWeight.Medium), Theme.Personal.muted)
                SelectionContainer {
                    T(
                        routine.prompt, sysFont(15), Theme.Personal.ink,
                        Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Theme.Personal.well)
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                    )
                }
            }
        }

        if (runs.isNotEmpty()) {
            Column(
                Modifier.fillMaxWidth().personalGlass(RoundedCornerShape(24.dp)).padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                T("Recent runs", sysFont(13, FontWeight.Medium), Theme.Personal.muted)
                Column(
                    Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Theme.Personal.well)
                        .padding(horizontal = 12.dp, vertical = 2.dp),
                ) {
                    val shown = runs.take(5)
                    val fmt = DateTimeFormatter.ofPattern("M/d, HH:mm", Locale.getDefault())
                    shown.forEachIndexed { i, run ->
                        Row(Modifier.fillMaxWidth().padding(vertical = 9.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            T(
                                run.startedAt?.let { fmt.format(it.atZone(ZoneId.systemDefault())) } ?: "—",
                                sysFont(13), Theme.Personal.muted, Modifier.width(92.dp).padding(top = 2.dp), maxLines = 1,
                            )
                            T(
                                run.error ?: run.result ?: if (run.completedAt == null) "Running…" else "Done",
                                sysFont(15), if (run.error == null) Theme.Personal.ink else Theme.Text.destructive,
                                Modifier.weight(1f), maxLines = 2,
                            )
                        }
                        if (i < shown.size - 1) Hairline0()
                    }
                }
            }
        }

        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            PrimaryCapsule("Run now", 50.dp, Modifier.weight(1f), enabled = app.status.isOnline, busy = running) {
                Haptics.impact(Haptics.Impact.Light)
                running = true
                scope.launch {
                    try { app.api?.runRoutineNow(routine.id) } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Throwable) {}
                    running = false
                    model.load(app.api)
                    dismiss()
                }
            }
            Box(
                Modifier.size(50.dp).pressable { confirmDelete = true }.personalGlass(CircleShape)
                    .semantics { contentDescription = "Delete routine" },
                contentAlignment = Alignment.Center,
            ) { Sym("trash", 17.dp, Theme.Text.destructive) }
        }
    }

    if (confirmDelete) {
        IosConfirmationDialog(
            title = "Delete “${routine.name}”?",
            buttons = listOf(
                AlertButton("Delete", AlertButton.Role.Destructive) {
                    scope.launch { model.delete(routine, app.api); dismiss() }
                },
                AlertButton("Cancel", AlertButton.Role.Cancel),
            ),
            onDismiss = { confirmDelete = false },
        )
    }
}

@Suppress("unused")
private fun Instant.ms() = toEpochMilli()
