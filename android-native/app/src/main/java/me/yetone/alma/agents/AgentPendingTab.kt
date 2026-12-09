// A new tab in a workspace whose worktree is on: making the worktree takes
// the computer a while (a fetch, a checkout), so the tab's page opens at
// once and says so, and the tab's own page takes its place when it is
// there. A failure stays on the page with Try again and Open without
// worktree. Desktop: hds_worktree.go (hdsCreating); iOS: AgentsHomeView.

package me.yetone.alma.agents

import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import me.yetone.alma.design.*
import me.yetone.alma.support.ErrorText
import me.yetone.alma.support.Haptics

/** One new tab on its way. [create] opens it (with a worktree or not) and
 *  gives the pane's id as the list knows it. */
internal class PendingTab(
    val id: String,
    /** The workspace's name: the page's title. */
    val title: String,
    /** The branch the worktree starts from; empty for the default. */
    val base: String,
    /** The stack the page was pushed on. */
    val launchedFrom: NavPath?,
    private val create: suspend (worktree: Boolean) -> String?,
) {
    val route: String get() = AgentRoute.NEW_PREFIX + id
    /** Why the last try failed; null while it runs or once it worked. */
    var failed by mutableStateOf<String?>(null)
        private set
    /** The tab's page, once it is open. */
    var pane by mutableStateOf<String?>(null)
        private set
    /** Pages showing it now. */
    var shown = 0
    /** The tab's page took this one's place. */
    var swapped = false
    /** The stack the page sits in, as the page last saw it. */
    var nav: NavPath? = null
    private var job: Job? = null
    val busy: Boolean get() = job?.isActive == true

    /** Asks for the tab: [worktree] false opens it without one. */
    fun run(scope: CoroutineScope, worktree: Boolean = true) {
        if (busy || pane != null) return
        failed = null
        job = scope.launch {
            val error = try {
                val p = create(worktree)
                if (p != null) {
                    pane = AgentRoute.pane(p)
                    null
                } else "That computer isn't answering."
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                ErrorText.of(e, e.toString())
            }
            failed = error
            PendingTabs.settled(this@PendingTab)
        }
    }
}

/** Every new tab whose page is up or whose computer is still at it. */
internal object PendingTabs {
    private val all = mutableStateMapOf<String, PendingTab>()
    private var next = 0L
    /** A failure nobody saw: the user left the page before it came. The
     *  agents list shows it. */
    var lost by mutableStateOf<String?>(null)

    operator fun get(id: String): PendingTab? = all[id]

    fun begin(title: String, base: String, nav: NavPath?, create: suspend (worktree: Boolean) -> String?): PendingTab {
        val t = PendingTab("wt" + (++next).toString(36) + "-" + System.nanoTime().toString(36), title, base.trim(), nav, create)
        all[t.id] = t
        return t
    }

    /** A try ended: the tab's page takes the pending one's place; with
     *  the page gone, the tab just stays in the list, or the failure goes
     *  to [lost]. */
    fun settled(t: PendingTab) {
        val pane = t.pane
        if (pane != null) {
            if (swapPage(t.nav, t.route, pane) || swapPage(t.launchedFrom, t.route, pane)) {
                t.swapped = true
                return
            }
            if (t.shown == 0) all.remove(t.id)
            return
        }
        if (t.shown == 0) {
            all.remove(t.id)
            lost = t.failed
        }
    }

    /** The page left the screen. */
    fun left(t: PendingTab) {
        if (t.shown == 0 && !t.busy) all.remove(t.id)
    }

    internal fun clear() { all.clear(); lost = null }
}

/** Puts page [to] where [from] is on top of [nav], without a slide (the
 *  same page, ready): false when [from] isn't the page shown there. */
internal fun swapPage(nav: NavPath?, from: String, to: String): Boolean {
    if (nav == null) return false
    if (nav is SidebarPath) {
        if (nav.shown != from) return false
        nav.push(to)
        return true
    }
    val ids = nav.ids
    if (ids.lastOrNull() != from) return false
    nav.cut { set(ids.dropLast(1) + to) }
    return true
}

/** The page of a new tab while its worktree is made. */
@Composable
fun AgentPendingTabView(route: String) {
    val nav = LocalNav.current
    val t = PendingTabs[route.removePrefix(AgentRoute.NEW_PREFIX)]
    if (t == null) {
        // Nothing on its way (the app was rebuilt under it): back to the list.
        LaunchedEffect(Unit) { if (nav != null && nav.ids.lastOrNull() == route) nav.pop() }
        Box(Modifier.fillMaxSize().background(Theme.Surface.background))
        return
    }
    val app = me.yetone.alma.app.LocalApp.current
    SideEffect { t.nav = nav }
    DisposableEffect(t) {
        t.shown++
        onDispose {
            t.shown--
            PendingTabs.left(t)
        }
    }
    val pane = t.pane
    if (pane != null && t.swapped) {
        // On its way out: the tab's page is already in its place.
        Box(Modifier.fillMaxSize().background(Theme.Surface.background))
        return
    }
    if (pane != null) {
        // Not swapped (another page went on top meanwhile): the tab's page, here.
        CompositionLocalProvider(LocalHerdrComputer provides AgentRoute.computer(pane)) {
            val local = HerdrScope.local(pane.removePrefix(AgentRoute.PANE_PREFIX))
            AgentPaneSeen(local)
            AgentPaneView(paneID = local)
        }
        return
    }
    val failed = t.failed
    LaunchedEffect(failed) { if (failed != null) Haptics.notify(Haptics.Notify.Error) }
    val own = rememberCoroutineScope()
    // The app's: a try outlives the page (Back while it runs).
    val scope = app?.scope ?: own
    Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
        Crossfade(failed, Modifier.align(Alignment.Center), animationSpec = tween(200), label = "pending") { error ->
            Column(
                Modifier.widthIn(max = 320.dp).padding(horizontal = 32.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                if (error == null) {
                    T("Creating worktree…", IosFont.body.medium, Theme.Text.primary, maxLines = 1)
                    Spacer(Modifier.height(4.dp))
                    T(if (t.base.isEmpty()) "From the default branch" else "From ${t.base}", IosFont.footnote, Theme.Text.secondary, maxLines = 1)
                    Spacer(Modifier.height(20.dp))
                    WorktreeProgress()
                } else {
                    T("Couldn't create the worktree", IosFont.body.medium, Theme.Text.primary, align = TextAlign.Center)
                    Spacer(Modifier.height(6.dp))
                    T(error, IosFont.footnote, Theme.Text.secondary, maxLines = 6, align = TextAlign.Center)
                    Spacer(Modifier.height(20.dp))
                    ProminentButton(height = 44.dp, radius = 22.dp, padding = 22.dp, onClick = { t.run(scope) }) {
                        T("Try again", IosFont.body.medium, LocalContentColor.current)
                    }
                    Spacer(Modifier.height(14.dp))
                    UnavailableActionButton("Open without worktree") { t.run(scope, worktree = false) }
                }
            }
        }
        NavBar(
            title = { NavTitle(t.title) },
            leading = {
                if (nav != null && nav.canPop) NavCircleButton("chevron.left", "Back") { nav.pop() }
                SidebarBackButton()
            },
        )
    }
}

/** An indeterminate bar: a third of it sweeps across, steadily. */
@Composable
private fun WorktreeProgress() {
    val sweep = rememberInfiniteTransition(label = "worktree")
    val p by sweep.animateFloat(0f, 1f, infiniteRepeatable(tween(1200, easing = LinearEasing), RepeatMode.Restart), label = "p")
    val ink = Theme.Text.primary
    Box(
        Modifier.size(160.dp, 2.dp).clip(RoundedCornerShape(1.dp)).background(ink.copy(alpha = 0.08f))
            .drawBehind {
                val w = size.width / 3
                drawRect(ink.copy(alpha = 0.5f), Offset(-w + p * (size.width + w), 0f), Size(w, size.height))
            },
    )
}
