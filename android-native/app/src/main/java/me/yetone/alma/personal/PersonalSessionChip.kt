// Under a personal-agent message that some background work stands behind
// (a dispatched job, a routed message's work thread, a run asking for an
// OK): one quiet line with the session's name and how it is doing, live.
// Tapped, the session opens; when the message is about a herdr chat (a
// follow-up on work Alma handed to one), the chat itself opens instead.
// A message with nothing behind it shows nothing.
//
// Where the reference comes from: the notice's `metadata.personal`
// (`runId` / `threadId`), or the turn's own tool output when the main
// conversation dispatched work itself (`alma personal dispatch` prints
// `Dispatched "<title>" (run <id>) to thread <id>.`). Herdr chats a turn
// started already end the reply as a PersonalHerdrCard, so they get no chip.
//
// The status comes from the computer's run list, refetched on its
// `personal_state_changed` broadcast, and from the thread socket's
// generating flags. Nothing polls.
// Port of Personal/PersonalSessionChip.swift.

package me.yetone.alma.personal

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.layout
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import me.yetone.alma.agents.AgentRoute
import me.yetone.alma.agents.AgentsModel
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.ConnectionStatus
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.Part
import me.yetone.alma.chat.PartKind
import me.yetone.alma.design.*
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.Log

data class PersonalSessionRef(
    val threadId: String?,
    val runId: String?,
    val title: String?,
    /** The status the notice was posted with: a stand-in until the run list
     *  arrives, and the answer for a run the computer no longer keeps. */
    val noticeStatus: String?,
    /** The herdr chat the message is about, when it is: a tap opens that
     *  chat rather than the Alma session. null on older messages. */
    val paneId: String? = null,
    val workspaceId: String? = null,
) {
    val id: String get() = runId ?: threadId ?: paneId?.let(AgentRoute::pane) ?: ""

    companion object {
        private val dispatched = Regex("""Dispatched "([^"\n]*)" \(run (\S+)\) to thread (\S+?)\.(?:\s|$)""")

        /** Everything a finished message points at, each once. [ownThread] is
         *  the conversation the message is in: it never links to itself. */
        fun find(notice: PersonalNotice?, parts: List<Part>, ownThread: String): List<PersonalSessionRef> {
            val out = mutableListOf<PersonalSessionRef>()
            fun add(r: PersonalSessionRef) {
                if (r.runId == null && r.threadId == null && r.paneId == null || r.threadId == ownThread) return
                if (out.any {
                        (it.runId != null && it.runId == r.runId) || (it.threadId != null && it.threadId == r.threadId) ||
                            (it.paneId != null && it.paneId == r.paneId)
                    }
                ) return
                out.add(r)
            }
            if (notice != null && notice.type != "routine" && (notice.runId != null || notice.threadId != null || notice.herdrPaneId != null)) {
                add(PersonalSessionRef(notice.threadId, notice.runId, notice.title, notice.status, notice.herdrPaneId, notice.herdrWorkspaceId))
            }
            // Only a call that dispatched is read: tool output can be long, and
            // this runs for every finished row.
            for (p in parts) {
                if (p.kind != PartKind.Tool || p.input["command"]?.string?.contains("personal dispatch") != true) continue
                parseDispatch(HerdrChatMade.text(p.output)).forEach(::add)
            }
            return out
        }

        fun parseDispatch(s: String): List<PersonalSessionRef> = dispatched.findAll(s).map {
            val (title, run, thread) = it.destructured
            PersonalSessionRef(thread, run, title, "running")
        }.toList()
    }
}

/** How a session is doing, in the fewest words. */
enum class PersonalSessionPhase {
    Running, Waiting, Done, Failed, Skipped, Idle;

    val label: String
        get() = when (this) {
            Running -> "Running"
            Waiting -> "Waiting"
            Done -> "Done"
            Failed -> "Failed"
            Skipped -> "Skipped"
            Idle -> "Idle"
        }

    /** Picked for both appearances: the dark variants are lifted so a 6dp
     *  dot still reads on the near-black page. */
    val color: Color
        @Composable get() = when (this) {
            Running -> dyn(0x2F7BF6, 0x5B9BFF)
            Done -> dyn(0x2E9E5B, 0x46C27C)
            Failed -> dyn(0xE5534B, 0xFF6F66)
            Waiting, Skipped, Idle -> dyn(0x8C929B, 0x737A85)
        }.value

    companion object {
        /** [loaded]: the run list has arrived, so a missing run means the
         *  computer no longer has it, not that we haven't asked yet. */
        fun resolve(run: BackgroundRun?, noticeStatus: String?, generating: Boolean, loaded: Boolean): PersonalSessionPhase {
            if (generating) return Running
            if (run != null) return when (run.status) {
                BackgroundRun.Status.Running -> Running
                BackgroundRun.Status.Waiting -> Waiting
                BackgroundRun.Status.Done -> Done
                BackgroundRun.Status.Failed -> Failed
                BackgroundRun.Status.Skipped -> Skipped
            }
            return when (noticeStatus) {
                "done" -> Done
                "failed" -> Failed
                "skipped" -> Skipped
                "pending" -> Waiting
                // Said when the notice was posted; without a run to confirm it and
                // with nothing generating, it isn't running now.
                "running", "progress" -> if (loaded) Idle else Running
                else -> Idle
            }
        }
    }
}

/**
 * What the chip can do right now. Never a silent no-op: a chip either
 * opens its session, says why it can't, or shows plainly that it leads
 * nowhere.
 */
sealed interface PersonalSessionChipState {
    /** Tapped, the session's thread opens. */
    data class Open(val threadId: String) : PersonalSessionChipState
    /** Tapped, the herdr chat the message is about opens (its agent page). */
    data class OpenAgent(val paneId: String) : PersonalSessionChipState
    /** The computer isn't reachable (still connecting, or offline). Dimmed;
     *  a tap says so instead of doing nothing. */
    data object Offline : PersonalSessionChipState
    /** The computer no longer has the run, the run has no thread to open,
     *  or the herdr chat it points at is closed. Dimmed, not tappable. */
    data object Unavailable : PersonalSessionChipState
    /** The run list hasn't answered yet and nothing names the thread: no
     *  chip until it does, so none flickers from grey to live. */
    data object Resolving : PersonalSessionChipState

    /** Whether the herdr chat a ref names is still open on the computer. */
    enum class Pane {
        /** The live herdr snapshot has it. */
        Present,
        /** The live herdr snapshot doesn't: the chat was closed. */
        Gone,
        /** No live snapshot to ask (connecting, herdr down, nothing listed
         *  yet): the chat's page says for itself once it loads. */
        Unknown,
        /** This computer's Alma serves no herdr chats: the Alma session is
         *  all there is to open. */
        Unsupported,
    }

    companion object {
        /** [run]: the run the store holds for the ref, if any. [runsLoaded]:
         *  the list has arrived once. [runGone]: the computer answered 404. */
        fun resolve(
            ref: PersonalSessionRef, run: BackgroundRun?, runsLoaded: Boolean, runGone: Boolean,
            pane: Pane = Pane.Unknown, status: ConnectionStatus,
        ): PersonalSessionChipState {
            // A message about a herdr chat opens the chat, not the Alma run
            // that reported on it.
            if (ref.paneId != null && pane != Pane.Unsupported) {
                if (!status.isOnline) return Offline
                return if (pane == Pane.Gone) Unavailable else OpenAgent(ref.paneId)
            }
            val tid = ref.threadId ?: run?.threadId
            if (tid != null) return if (status.isOnline) Open(tid) else Offline
            // Nothing to open, and the computer has said so: the run is gone,
            // it never got a thread, or the list came back without it.
            if (run != null || runGone || runsLoaded) return Unavailable
            // Not asked yet. Offline, we can't ask: say that rather than nothing.
            return if (status.isOnline) Resolving else Offline
        }

        fun of(ref: PersonalSessionRef, app: AppModel): PersonalSessionChipState {
            val store = app.personalRuns
            return resolve(
                ref,
                run = store.run(ref.runId, ref.threadId),
                runsLoaded = store.loaded,
                runGone = store.isGone(ref.runId),
                pane = ref.paneId?.let { pane(it, app.agents) } ?: Pane.Unknown,
                status = app.status,
            )
        }

        fun pane(id: String, agents: AgentsModel?): Pane {
            if (agents == null || agents.available == false) return Pane.Unsupported
            // The same test as the running-tasks list: only a snapshot herdr
            // is live-feeding says a chat is closed (the cached one may be old).
            if (!agents.connected || !agents.herdrOnline || agents.snapshot.panes.isEmpty()) return Pane.Unknown
            return if (agents.snapshot.pane(id) != null) Pane.Present else Pane.Gone
        }

        /** What a tap on an offline chip says. */
        fun offlineHint(status: ConnectionStatus): String = when (status) {
            ConnectionStatus.Connecting -> "Connecting to your computer…"
            else -> "Your computer is offline"
        }
    }
}

/**
 * One quiet chip per session behind the message; nothing when none. While
 * on screen, the runs it points at stay live.
 */
@Composable
fun PersonalSessionChips(refs: List<PersonalSessionRef>) {
    val app = LocalApp.current ?: return
    if (refs.isEmpty()) return
    val store = app.personalRuns
    DisposableEffect(refs.map { it.id }) {
        store.appeared(refs.mapNotNull { it.runId }, app.api)
        onDispose { store.disappeared() }
    }
    // A report that names just its run waits for the run list to say which
    // thread; once it has answered, a run with no thread to open still gets
    // its (greyed) chip rather than none.
    val shown = refs.filter { PersonalSessionChipState.of(it, app) != PersonalSessionChipState.Resolving }
    if (shown.isEmpty()) return
    // The 36dp hit area already spaces it; pull it up to its bubble.
    Column(Modifier.pullUp(top = 10.dp, bottom = 6.dp)) {
        shown.forEach { key(it.id) { PersonalSessionChip(it) } }
    }
}

/** Negative padding: [top] and [bottom] come off the measured height, so
 *  the chip sits closer to the bubble above and the rows below close up. */
private fun Modifier.pullUp(top: androidx.compose.ui.unit.Dp, bottom: androidx.compose.ui.unit.Dp) = layout { m, c ->
    val p = m.measure(c)
    val t = top.roundToPx()
    val h = (p.height - t - bottom.roundToPx()).coerceAtLeast(0)
    layout(p.width, h) { p.place(0, -t) }
}

@Composable
private fun PersonalSessionChip(ref: PersonalSessionRef) {
    val app = LocalApp.current ?: return
    val store = app.personalRuns
    val state = PersonalSessionChipState.of(ref, app)
    if (state == PersonalSessionChipState.Resolving) return
    val tid = store.threadId(ref)
    val run = store.run(ref.runId, ref.threadId)
    val phase = PersonalSessionPhase.resolve(run, ref.noticeStatus, tid != null && tid in app.generatingIds, store.loaded)
    val title = run?.title?.takeIf { it.isNotEmpty() }
        ?: ref.title?.takeIf { it.isNotEmpty() }
        ?: tid?.let { t -> app.threads.firstOrNull { it.id == t } }?.title?.takeIf { it.isNotEmpty() }
        ?: "Session"
    /** The offline hint, shown in place of the status for a moment. */
    var hint by remember { mutableStateOf<String?>(null) }
    var hintSeq by remember { mutableIntStateOf(0) }
    LaunchedEffect(hintSeq) {
        if (hintSeq == 0) return@LaunchedEffect
        delay(2500)
        hint = null
    }
    LaunchedEffect(state) { if (state != PersonalSessionChipState.Offline) hint = null }

    val tap: (() -> Unit)?
    val a11y: String
    val action: String?
    when (state) {
        is PersonalSessionChipState.Open -> {
            tap = {
                Haptics.selection()
                Log.app.info("session chip open ${state.threadId.takeLast(8)} run=${ref.runId ?: "-"}")
                app.open(state.threadId, push = true)
            }
            a11y = "$title, ${phase.label}"
            action = "Opens the session"
        }
        is PersonalSessionChipState.OpenAgent -> {
            tap = {
                Haptics.selection()
                Log.app.info("session chip open herdr pane ${state.paneId} run=${ref.runId ?: "-"}")
                app.open(AgentRoute.pane(state.paneId), push = true)
            }
            a11y = "$title, ${phase.label}"
            action = "Opens the herdr chat"
        }
        PersonalSessionChipState.Offline -> {
            tap = {
                Haptics.notify(Haptics.Notify.Warning)
                Log.app.info("session chip tapped while ${app.status}; hinting")
                hint = PersonalSessionChipState.offlineHint(app.status)
                hintSeq++
            }
            a11y = "$title, ${PersonalSessionChipState.offlineHint(app.status)}"
            action = null
        }
        else -> {
            tap = null
            a11y = "$title, Unavailable"
            action = null
        }
    }
    val status = when (state) {
        PersonalSessionChipState.Offline -> hint
        PersonalSessionChipState.Unavailable -> "Unavailable"
        else -> null
    }
    val dim = state == PersonalSessionChipState.Offline || state == PersonalSessionChipState.Unavailable

    // The capsule stays 24dp; the tap target is a comfortable 36.
    Box(
        Modifier.widthIn(max = 300.dp).padding(vertical = 6.dp)
            .then(if (tap != null) Modifier.pressable { tap() } else Modifier)
            .clearAndSetSemantics {
                contentDescription = a11y
                if (tap != null) onClick(action) { tap(); true }
            },
    ) {
        Row(
            Modifier.height(24.dp)
                .alpha(if (dim) 0.55f else 1f)
                .background(Theme.Personal.well, CircleShape)
                .border(0.5.dp, Theme.Personal.hairline, CircleShape)
                .padding(start = 9.dp, end = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Icon(SymIcons.Link, null, Modifier.size(11.dp), tint = Theme.Personal.muted)
            // A step under the bubble's ink: it names the session, it doesn't speak.
            T(
                title, sysFont(12, FontWeight.Medium).copy(fontSize = 12.5.sp), Theme.Personal.ink.copy(alpha = 0.82f),
                Modifier.weight(1f, fill = false), maxLines = 1,
            )
            T("·", sysFont(12), Theme.Personal.muted.copy(alpha = 0.6f), maxLines = 1)
            if (status == null) SessionDot(phase)
            T(status ?: phase.label, sysFont(12), Theme.Personal.muted, maxLines = 1)
            if (tap != null) Sym("chevron.right", 8.dp, Theme.Personal.muted.copy(alpha = 0.7f))
        }
    }
}

/** The status dot. Running breathes (still under Reduce Motion). */
@Composable
private fun SessionDot(phase: PersonalSessionPhase) {
    val color by animateColorAsState(phase.color, Motion.snappy(), label = "session-dot")
    BreathingDot(color, 6.dp, breathing = phase == PersonalSessionPhase.Running && !LocalReduceMotion.current, low = 0.3f)
}

/**
 * The computer's background runs, for the chips on screen. Fetched when the
 * first row with a chip shows and again (coalesced) on each
 * `personal_state_changed` while any is visible; a run older than the
 * list is fetched by id.
 */
class PersonalRunStore(private val scope: CoroutineScope) {
    var runs by mutableStateOf<Map<String, BackgroundRun>>(emptyMap()); private set
    /** The newest run working in each thread. */
    var byThread by mutableStateOf<Map<String, String>>(emptyMap()); private set
    /** The list has arrived at least once from this computer. */
    var loaded by mutableStateOf(false); private set

    private var watchers = 0
    private var stale = true
    private val wanted = mutableSetOf<String>()
    /** Ids the computer answered 404 for; not asked again. Observed: a chip
     *  waiting on one turns "Unavailable" when the answer comes. */
    private val gone = mutableStateListOf<String>()
    private var task: Job? = null
    private var again = false
    private var lastAPI: AlmaApi? = null

    fun run(id: String?, thread: String?): BackgroundRun? {
        id?.let { runs[it] }?.let { return it }
        return thread?.let { byThread[it] }?.let { runs[it] }
    }

    /** The computer answered 404 for this run. */
    fun isGone(id: String?): Boolean = id != null && id in gone

    /** The thread a chip opens: the one the message named, else its run's. */
    fun threadId(ref: PersonalSessionRef): String? = ref.threadId ?: ref.runId?.let { runs[it]?.threadId }

    /** A row pointing at these runs came on screen. */
    fun appeared(runIds: List<String>, api: AlmaApi?) {
        watchers++
        var fresh = false
        for (id in runIds) {
            if (!wanted.add(id)) continue
            if (runs[id] == null && id !in gone) fresh = true
        }
        if (stale || (fresh && loaded)) schedule(api, 150)
    }

    fun disappeared() { watchers = maxOf(0, watchers - 1) }

    /**
     * Bumped when the computer says its personal agent's runs, approvals or
     * followed herdr chats changed: what the running-tasks list reloads on
     * instead of polling.
     */
    var tick by mutableIntStateOf(0); private set

    /** The computer said something changed (or the socket came back). */
    fun changed(api: AlmaApi?) {
        tick++
        stale = true
        if (watchers > 0) schedule(api, 500)
    }

    /** Another computer, or none: nothing here belongs to it. */
    fun reset() {
        task?.cancel()
        task = null
        again = false
        runs = emptyMap()
        byThread = emptyMap()
        loaded = false
        stale = true
        wanted.clear()
        gone.clear()
    }

    private fun schedule(api: AlmaApi?, afterMs: Long) {
        val a = api ?: lastAPI ?: return
        lastAPI = a
        if (task != null) { again = true; return }
        task = scope.launch {
            delay(afterMs)
            fetch(a)
        }
    }

    private suspend fun fetch(api: AlmaApi) {
        stale = false
        val next = runs.toMutableMap()
        var ok = false
        val list = try { api.personalActivity(60).runs } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Throwable) { null }
        if (list != null) {
            ok = true
            for (r in list) next[r.id] = r
            // A chip for a run past the list's end: fetched by id, unless it
            // has settled (done / failed / skipped don't change back).
            val listed = list.map { it.id }.toSet()
            for (id in wanted - listed - gone) {
                val known = next[id]
                if (known != null && known.status != BackgroundRun.Status.Running && known.status != BackgroundRun.Status.Waiting) continue
                if (!kotlin.coroutines.coroutineContext.isActive) break
                when (val r = api.personalRun(id)) {
                    is RunLookup.Found -> next[id] = r.run
                    RunLookup.Missing -> if (id !in gone) gone.add(id)
                    RunLookup.Failed -> {}
                }
            }
        }
        if (next != runs) {
            runs = next
            byThread = next.values.sortedBy { it.startedAt ?: java.time.Instant.EPOCH }
                .mapNotNull { r -> r.threadId?.let { it to r.id } }.toMap()
        }
        if (ok && !loaded) loaded = true
        task = null
        // Only while a chip is still on screen to want it.
        if (again && watchers > 0) {
            again = false
            schedule(api, 500)
        }
        again = false
    }
}
