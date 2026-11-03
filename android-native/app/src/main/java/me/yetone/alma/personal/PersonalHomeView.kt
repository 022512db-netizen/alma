// Home: one long-lived conversation with Alma, opened first. Over it
// float, with no bar under them: Alma herself at the top (her face and
// name, the way a chat shows who you are talking to) with the Chat |
// Routines switch hanging under her, search on the left (every other chat
// and project) and "About you" (what Alma remembers) on the right.
// Port of Personal/PersonalHomeView.swift.

package me.yetone.alma.personal

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.onPlaced
import androidx.compose.ui.layout.positionInParent
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.ChatView
import me.yetone.alma.design.*
import me.yetone.alma.networking.ApiError
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.ErrorText
import me.yetone.alma.support.Haptics
import kotlin.math.roundToInt

object PersonalRoute {
    /** The full chat list, pushed from the search circle. */
    const val THREADS = "alma-route:threads"
    const val MEMORY = "alma-route:memory"
    /**
     * The conversation as a page beside the list (a tablet, a foldable open
     * like a book), where the list rather than the conversation is home.
     */
    const val HOME = "alma-route:home"
    /** Her Routines as a page beside the list, the list's second row. */
    const val ROUTINES = "alma-route:routines"

    fun isPersonalPage(id: String) = id == THREADS || id == MEMORY || id == HOME || id == ROUTINES
}

enum class PersonalTab { Chat, Routines }

/** Which thread is "the" conversation, per paired computer. */
object PersonalThread {
    private fun key(pairingId: String?) = "personal.thread.${pairingId ?: "none"}"
    fun stored(pairingId: String?): String? = Defaults.string(key(pairingId))
    fun store(id: String, pairingId: String?) = Defaults.set(key(pairingId), id)

    /**
     * Debug screenshot runs talk to the reader's real computer: they never
     * create the conversation or register it as the main one there.
     * `ALMA_DEV_PERSONAL_THREAD=<id>` opens an existing thread as home.
     */
    val readOnly: Boolean get() = DevFlags.isDevLaunch
    val devThread: String? get() = DevFlags.env("ALMA_DEV_PERSONAL_THREAD")?.takeIf { it.isNotEmpty() }

    /**
     * One creation per computer at a time, owned by no view: home can be
     * rebuilt (pairing, window size) while the request is in flight, and a
     * second view must join it rather than make a second conversation. It
     * is not cancelled with the view either, so the id is always stored.
     */
    private val inflight = HashMap<String, Deferred<String>>()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    suspend fun create(app: AppModel): String {
        val pairing = app.pairing?.id
        val k = key(pairing)
        inflight[k]?.let { return it.await() }
        val task = scope.async {
            try {
                val t = app.createThread("Alma")
                store(t.id, pairing)
                t.id
            } finally {
                inflight.remove(k)
            }
        }
        inflight[k] = task
        return task.await()
    }
}

/** Header: 2 top + the 100dp mascot + 8 + the 44dp Chat | Routines switch + 6 bottom. */
val PersonalHeaderHeight = 160.dp

/** Beside the list there is no switch under her: 2 + 100 + 6. */
private val PersonalHeaderHeightNoSwitch = 108.dp

/**
 * [onSearch] is null beside the list (a tablet, a book-open foldable): the
 * list is already on show.
 *
 * [sidebarTab]: beside the list, the list picks Chat or Routines (its two
 * rows) and [setSidebarTab] moves it, so the page draws no switch of its own.
 */
@Composable
fun PersonalHomeView(
    app: AppModel,
    onSearch: (() -> Unit)?,
    onMemory: () -> Unit,
    sidebarTab: PersonalTab? = null,
    setSidebarTab: ((PersonalTab) -> Unit)? = null,
) {
    var ownTab by remember { mutableStateOf(PersonalTab.Chat) }
    val tab = sidebarTab ?: ownTab
    val setTab: (PersonalTab) -> Unit = { t -> if (setSidebarTab != null) setSidebarTab(t) else ownTab = t }
    var threadId by remember { mutableStateOf<String?>(null) }
    var failed by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    /**
     * Open the stored conversation straight away; once the thread list is
     * in, make sure it still exists, and create it the first time.
     */
    suspend fun resolve() {
        val pairing = app.pairing?.id
        PersonalThread.devThread?.let { threadId = it; failed = null; return }
        val stored = PersonalThread.stored(pairing)
        if (threadId == null && stored != null) threadId = stored
        if (!app.threadsLoaded) return
        if (stored != null && app.threads.any { it.id == stored }) {
            threadId = stored
            return
        }
        val api = app.api
        if (!app.status.isOnline || api == null) return
        if (stored != null) {
            // Only the computer saying "no such thread" means it is gone;
            // any other failure keeps the conversation we have.
            try {
                api.thread(stored)
                threadId = stored
                return
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: ApiError) {
                if (e.status != 404) return
            } catch (_: Throwable) {
                return
            }
            if (PersonalThread.stored(pairing) != stored) return resolve()
            threadId = null
        }
        // The computer may already have a main conversation: use it rather
        // than starting a second one.
        val main = runCatching { api.personalOverview()?.threadId }.getOrNull()
        if (main != null && main != stored && runCatching { api.thread(main) }.isSuccess) {
            PersonalThread.store(main, pairing)
            failed = null
            threadId = main
            return
        }
        if (PersonalThread.readOnly) {
            failed = "A debug launch doesn't create the conversation. Pass ALMA_DEV_PERSONAL_THREAD to open one."
            return
        }
        try {
            val id = PersonalThread.create(app)
            failed = null
            threadId = id
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Throwable) {
            if (threadId == stored) threadId = null
            failed = ErrorText.of(e, "Couldn't create the conversation.")
        }
    }

    /**
     * The computer's personal agent reports background results into one
     * main conversation; it should be this one. If the computer already has
     * a main conversation that still exists (set from another phone or the
     * computer itself), home follows it, so every device reads the same
     * place. A computer without the personal agent (404) is left alone.
     */
    suspend fun syncMain() {
        val id = threadId ?: return
        if (id.startsWith("draft-") || !app.status.isOnline) return
        val api = app.api ?: return
        val overview = runCatching { api.personalOverview() }.getOrNull() ?: return
        val pairing = app.pairing?.id
        val main = overview.threadId
        if (main != null && main != id && PersonalThread.devThread == null) {
            var exists = app.threads.any { it.id == main }
            if (!exists) exists = runCatching { api.thread(main) }.isSuccess
            if (exists) {
                PersonalThread.store(main, pairing)
                threadId = main
                return
            }
        }
        if (PersonalThread.readOnly) return
        if (overview.threadId != id) runCatching { api.setPersonalMain(id) }
    }

    LaunchedEffect(app.threadsLoaded, app.status.isOnline, app.pairing?.id) { resolve() }
    LaunchedEffect(threadId, app.status.isOnline) { syncMain() }
    // Missing from a list is not proof it was deleted: a refresh that
    // started before it was created comes back without it. resolve() asks
    // the computer about this one thread first.
    val ids = app.threads.map { it.id }
    LaunchedEffect(ids) {
        val id = threadId ?: return@LaunchedEffect
        if (app.threadsLoaded && id !in ids && !id.startsWith("draft-")) resolve()
    }
    LaunchedEffect(Unit) {
        when (DevFlags.env("ALMA_DEV_SCREEN")) {
            "routines", "routine", "rules" -> setTab(PersonalTab.Routines)
            "memory" -> onMemory()
            "chats" -> onSearch?.invoke()
        }
    }

    // The header is laid over whichever page shows, once: Alma is a WebView,
    // and one built per page meant two loading at once (and a blank face on
    // some GPUs). The chat gets an empty slot of the same height, so its
    // first row starts below the header. The controls float over the rows
    // like a messenger's: no bar, no band, no fade under them.
    val headerHeight = if (sidebarTab == null) PersonalHeaderHeight else PersonalHeaderHeightNoSwitch
    val slot: @Composable () -> Unit = { Spacer(Modifier.fillMaxWidth().height(headerHeight)) }
    val statusTop = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()

    CompositionLocalProvider(LocalApp provides app) {
        Box(Modifier.fillMaxSize().background(Theme.Personal.page)) {
            AnimatedContent(tab to threadId, transitionSpec = { fadeIn() togetherWith fadeOut() }, label = "personal-tab") { (t, id) ->
                when (t) {
                    PersonalTab.Chat ->
                        if (id != null) {
                            key(id) {
                                CompositionLocalProvider(LocalPersonalChat provides true) {
                                    ChatView(app, app.threadModel(id), header = slot, headerHeight = headerHeight)
                                }
                            }
                        } else {
                            Starting(failed) { scope.launch { resolve() } }
                        }
                    PersonalTab.Routines ->
                        RoutinesView(top = statusTop + headerHeight) { setTab(PersonalTab.Chat) }
                }
            }
            Box(Modifier.fillMaxWidth().statusBarsPadding()) {
                PersonalHeader(app, tab, threadId, onSearch, onMemory, showSwitch = sidebarTab == null, setTab = setTab)
            }
        }
    }
}

@Composable
private fun Starting(failed: String?, retry: () -> Unit) {
    Column(
        Modifier.fillMaxSize().padding(32.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (failed != null) {
            T("Couldn't start the conversation", IosFont.headline, Theme.Personal.ink)
            T(failed, IosFont.subheadline, Theme.Personal.muted, align = TextAlign.Center)
            Spacer(Modifier.height(6.dp))
            PrimaryCapsule("Try Again", 44.dp, Modifier.padding(horizontal = 0.dp).widthIn(min = 120.dp), onClick = retry)
        } else {
            Spinner(20.dp, Theme.Personal.muted)
        }
    }
}

@Composable
private fun PersonalHeader(
    app: AppModel,
    tab: PersonalTab,
    threadId: String?,
    onSearch: (() -> Unit)?,
    onMemory: () -> Unit,
    showSwitch: Boolean,
    setTab: (PersonalTab) -> Unit,
) {
    Box(
        Modifier.fillMaxWidth().height(if (showSwitch) PersonalHeaderHeight else PersonalHeaderHeightNoSwitch)
            .padding(horizontal = Theme.Spacing.gutter).padding(top = 2.dp, bottom = 6.dp),
    ) {
        Row(Modifier.fillMaxWidth().padding(top = 11.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (onSearch != null) {
                GlassCircleButton("magnifyingglass", "Chats and search", badge = app.agents?.anyBlocked == true, action = onSearch)
            }
            Spacer(Modifier.weight(1f))
            GlassCircleButton("person", "About you", action = onMemory)
        }
        // She is the top of the page; the switch hangs under her.
        Column(
            Modifier.align(Alignment.TopCenter),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            MascotBadge(threadId?.let { app.threadModel(it) })
            if (showSwitch) PersonalTabSwitch(tab, setTab)
        }
    }
}

/** Chat | Routines: one frosted capsule, the current page a raised chip. */
@Composable
private fun PersonalTabSwitch(tab: PersonalTab, setTab: (PersonalTab) -> Unit) {
    val density = LocalDensity.current
    // Where each item sits, so the chip can slide from one to the other.
    val bounds = remember { mutableStateMapOf<PersonalTab, Pair<Float, Float>>() }
    val b = bounds[tab]
    val x by animateFloatAsState(b?.first ?: 0f, Motion.snappy(), label = "tab-chip-x")
    val w by animateFloatAsState(b?.second ?: 0f, Motion.snappy(), label = "tab-chip-w")
    Box(Modifier.personalGlass(CircleShape).padding(3.dp)) {
        if (b != null) {
            Box(
                Modifier.offset { IntOffset(x.roundToInt(), 0) }
                    .width(with(density) { w.toDp() }).height(38.dp)
                    .personalChip(CircleShape),
            )
        }
        Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
            for ((t, title) in listOf(PersonalTab.Chat to "Chat", PersonalTab.Routines to "Routines")) {
                val on = tab == t
                Box(
                    Modifier.height(38.dp)
                        .onPlaced { c -> bounds[t] = c.positionInParent().x to c.size.width.toFloat() }
                        .clip(CircleShape)
                        .pressable(scale = 1f, dim = 1f) {
                            if (tab == t) return@pressable
                            Haptics.selection()
                            setTab(t)
                        }
                        .padding(horizontal = 16.dp)
                        .semantics { selected = on },
                    contentAlignment = Alignment.Center,
                ) {
                    T(title, sysFont(15, if (on) FontWeight.SemiBold else FontWeight.Medium), if (on) Theme.Personal.ink else Theme.Personal.muted, maxLines = 1)
                }
            }
        }
    }
}
