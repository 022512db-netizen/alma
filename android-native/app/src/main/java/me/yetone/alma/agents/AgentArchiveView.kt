// The archived chats: idle tabs the computer closed to free memory, or the
// user archived by hand. A tap opens one again; Forget takes it off the list.
// Above them, whether the computer archives idle chats by itself.

package me.yetone.alma.agents

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.DpOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.*
import me.yetone.alma.support.ErrorText
import me.yetone.alma.support.Haptics

@Composable
fun ArchivedChatsView(workspaceID: String? = null) {
    val app = LocalApp.current ?: return
    val nav = LocalNav.current
    val agents = app.agents
    val scope = rememberCoroutineScope()
    var loadError by remember { mutableStateOf<String?>(null) }
    /** An alert's title and message. */
    var failure by remember { mutableStateOf<Pair<String, String>?>(null) }
    /** The chat being opened again. */
    var reopening by remember { mutableStateOf<String?>(null) }
    var advanced by remember { mutableStateOf(false) }
    /** Tabs per workspace while the stepper is still being tapped. */
    var pendingTabs by remember { mutableStateOf<Int?>(null) }

    suspend fun load() {
        try {
            agents?.loadArchive()
            loadError = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Throwable) {
            loadError = ErrorText.of(e, e.toString())
        }
    }
    DisposableEffect(agents) {
        agents?.archiveShown = true
        onDispose { agents?.archiveShown = false }
    }
    LaunchedEffect(agents) { load() }

    fun change(enabled: Boolean? = null, maxTabs: Int? = null, idleHours: Double? = null) {
        val model = agents ?: return
        scope.launch {
            try {
                model.setArchiveSettings(enabled, maxTabs, idleHours)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                failure = "Couldn't change the setting" to ErrorText.of(e, e.toString())
            }
        }
    }
    // One write when the taps stop, not one a tap.
    LaunchedEffect(pendingTabs) {
        val v = pendingTabs ?: return@LaunchedEffect
        delay(400)
        change(maxTabs = v)
        pendingTabs = null
    }

    fun reopen(chat: ArchivedChat) {
        val model = agents ?: return
        if (reopening != null) return
        Haptics.impact(Haptics.Impact.Light)
        reopening = chat.id
        scope.launch {
            try {
                val pane = model.reopen(chat)
                if (pane != null && nav != null) {
                    // The chat takes this page's place: Back goes to the list it is in now.
                    val ids = nav.ids
                    if (ids.lastOrNull()?.let(AgentRoute::isArchived) == true) nav.set(ids.dropLast(1) + AgentRoute.pane(pane)) else nav.push(AgentRoute.pane(pane))
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                failure = "Couldn't reopen the chat" to ErrorText.of(e, e.toString())
            } finally {
                reopening = null
            }
        }
    }

    fun forget(chat: ArchivedChat) {
        val model = agents ?: return
        Haptics.selection()
        scope.launch {
            try {
                model.forget(chat)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                failure = "Couldn't forget the chat" to ErrorText.of(e, e.toString())
            }
        }
    }

    val archive = agents?.archive
    val snapshot = agents?.snapshot ?: HerdrSnapshot.empty
    val space = workspaceID?.let { id -> snapshot.workspaces.firstOrNull { it.id == id } }
    AgentListPage(
        title = space?.label ?: "Archived",
        onRefresh = { scope.launch { load() } },
        overlay = {
            if (archive == null) {
                val e = loadError
                if (e == null) Spinner() else ContentUnavailable("Couldn't load archived chats", "exclamationmark.triangle", e)
            }
        },
    ) {
        if (archive == null) return@AgentListPage
        val settings = archive.settings
        item("auto") {
            IosSection(modifier = Modifier.padding(top = 27.dp)) {
                IosRow(separator = false) {
                    T("Archive idle chats automatically", IosFont.body, Theme.Text.primary, Modifier.weight(1f), maxLines = 2)
                    Spacer(Modifier.width(10.dp))
                    IosToggle(settings.enabled, { change(enabled = it) })
                }
            }
        }
        item("advanced") {
            AdvancedSection(advanced, { advanced = !advanced }) {
                IosRow {
                    T("Tabs per workspace", IosFont.body, Theme.Text.primary, Modifier.weight(1f), maxLines = 1)
                    val tabs = pendingTabs ?: settings.maxTabs
                    T("$tabs", IosFont.body.copy(fontFeatureSettings = "tnum"), Sys.secondaryLabel)
                    Spacer(Modifier.width(12.dp))
                    CountStepper(tabs, ArchiveSettings.TAB_RANGE) { pendingTabs = it }
                }
                IdleRow(settings) { change(idleHours = it) }
            }
        }
        val groups = archiveGroups(archive.chats, space, snapshot)
        if (groups.isEmpty()) {
            item("none") {
                IosSection { IosRow(separator = false) { T("No archived chats", IosFont.body, Sys.secondaryLabel) } }
            }
        }
        // Each workspace's chats under its heading; one workspace's page
        // has it in the title.
        for (group in groups) {
            if (space == null) {
                item("head-" + group.key) {
                    // A workspace's name is the user's: drawn as is, not translated.
                    Raw(group.label, IosFont.headline, Theme.Text.primary, Modifier.animateItem().padding(start = 32.dp, end = 32.dp, bottom = 10.5.dp, top = 8.5.dp))
                }
            }
            val chats = group.chats
            chats.forEachIndexed { i, chat ->
                item("chat-" + chat.id) {
                val first = i == 0
                val last = i == chats.lastIndex
                val shape = RoundedCornerShape(
                    topStart = if (first) 26.dp else 0.dp, topEnd = if (first) 26.dp else 0.dp,
                    bottomStart = if (last) 26.dp else 0.dp, bottomEnd = if (last) 26.dp else 0.dp,
                )
                Column(Modifier.animateItem().fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = if (last) 18.dp else 0.dp)) {
                    Box(Modifier.fillMaxWidth().clip(shape)) {
                        ArchivedRow(chat, separator = !last, busy = reopening == chat.id, reopen = { reopen(chat) }, forget = { forget(chat) })
                    }
                }
                }
            }
        }
    }

    failure?.let { (title, message) ->
        IosAlert(title, message, listOf(AlertButton("OK", AlertButton.Role.Cancel)), onDismiss = { failure = null })
    }
}

/** A chat on the list: what it was about, its workspace and when it was archived. */
@Composable
private fun ArchivedRow(chat: ArchivedChat, separator: Boolean, busy: Boolean, reopen: () -> Unit, forget: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val anchor = rememberContextMenuAnchor()
    val fill = LocalSectionFill.current ?: Theme.Surface.cell
    Box(Modifier.contextMenuAnchor(anchor)) {
        SwipeRow(trailing = listOf(SwipeAction("Forget", "trash", Sys.red, forget))) {
            Box(Modifier.background(fill)) {
                IosRow(onClick = reopen, onLongClick = { Haptics.impact(Haptics.Impact.Light); menu = true }, separator = separator) {
                    ArchivedLines(chat, busy)
                }
            }
        }
        IosContextMenu(
            menu, { menu = false },
            listOf(
                MenuItem("Reopen", "arrow.uturn.backward", action = reopen),
                MenuItem("Forget", "trash", destructive = true, action = forget),
            ),
            anchor, previewBackground = fill,
        ) {
            Row(Modifier.fillMaxSize().padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) { ArchivedLines(chat, busy) }
        }
    }
}

@Composable
private fun RowScope.ArchivedLines(chat: ArchivedChat, busy: Boolean) {
    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Raw(chat.displayName, IosFont.body, Theme.Text.primary)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            AgentGlyph(chat.agent, Sys.secondaryLabel)
            val time = me.yetone.alma.threads.relative(chat.archivedAt)
            // The workspace is the heading above it, or the page's title.
            Raw(time, IosFont.footnote, Sys.secondaryLabel)
        }
    }
    if (busy) {
        Spacer(Modifier.width(8.dp))
        Spinner()
    }
}

/** "Idle for": how long a chat sits unused before it may be archived. */
@Composable
private fun IdleRow(settings: ArchiveSettings, pick: (Double) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        IosRow(onClick = { open = true }, separator = false) {
            T("Idle for", IosFont.body, Theme.Text.primary, Modifier.weight(1f), maxLines = 1)
            T(ArchiveSettings.idleLabel(settings.idleHours), IosFont.body, Sys.secondaryLabel, maxLines = 1)
            Spacer(Modifier.width(6.dp))
            Sym("chevron.up.chevron.down", IosFont.footnote, Sys.secondaryLabel)
        }
        IosMenu(
            open, { open = false },
            settings.idleChoices.map { h -> MenuItem(ArchiveSettings.idleLabel(h), checked = h == settings.idleHours) { pick(h) } },
            offset = DpOffset((-12).dp, 48.dp),
            alignment = Alignment.TopEnd,
        )
    }
}

/** UIStepper: a capsule split into − and +. */
@Composable
private fun CountStepper(value: Int, range: IntRange, onChange: (Int) -> Unit) {
    Row(
        Modifier.height(32.dp).clip(RoundedCornerShape(16.dp)).background(Theme.Surface.composer),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StepperHalf("minus", "Fewer", value > range.first) { onChange(value - 1) }
        Box(Modifier.width(1.dp).height(18.dp).background(Sys.separator))
        StepperHalf("plus", "More", value < range.last) { onChange(value + 1) }
    }
}

@Composable
private fun StepperHalf(symbol: String, label: String, enabled: Boolean, tap: () -> Unit) {
    Box(
        Modifier.width(47.dp).fillMaxHeight().pressable(enabled, scale = 1f, dim = 0.5f) {
            Haptics.selection()
            tap()
        },
        contentAlignment = Alignment.Center,
    ) {
        Sym(symbol, 15.dp, if (enabled) Theme.Text.primary else Sys.tertiaryLabel, contentDescription = label)
    }
}

/** User text, drawn as is: never looked up in the UI language's table. */
@Composable
private fun Raw(text: String, style: TextStyle, color: Color, modifier: Modifier = Modifier) =
    Text(text, modifier, color = color, style = style, maxLines = 1, overflow = TextOverflow.Ellipsis)
