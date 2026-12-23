package me.yetone.alma.threads

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import me.yetone.alma.app.AppModel
import me.yetone.alma.design.*
import me.yetone.alma.personal.BotAvatarCircle
import me.yetone.alma.personal.BotNewChat
import me.yetone.alma.personal.BotProfile
import me.yetone.alma.personal.BotRoom
import me.yetone.alma.personal.botMood
import me.yetone.alma.personal.personalPast
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n

/**
 * Bots and Rooms on top of the chat list, as on iOS (BotsSidebar.swift) and
 * the desktop's sidebar: every enabled bot one tap from its 1:1 chat, New
 * Room and Manage on the headers, and the rooms once there is one. Each
 * group folds on its own and keeps it.
 */
object BotsSidebar {
    /** The phone's {bots, rooms} → open, as "bots=1,rooms=0". */
    const val KEY = "botsSidebarSections"

    enum class Group(val id: String) { Bots("bots"), Rooms("rooms") }

    /** The bots listed: the enabled ones, Alma (the main one) first; none
     *  of her when her own card is already on top of the list. */
    fun shownBots(bots: List<BotProfile>, hidingAlma: Boolean = false): List<BotProfile> {
        val on = bots.filter { it.enabled }
        return (if (hidingAlma) emptyList() else on.filter { it.isDefault }) + on.filter { !it.isDefault }
    }

    /** Chats the chat list leaves to the rows above it, so none is there
     *  twice: every room's, and each listed bot's 1:1 chat (Alma's is her
     *  conversation, which has a place of its own). A search finds them all. */
    fun cardThreadIds(bots: List<BotProfile>, rooms: List<BotRoom>): Set<String> =
        rooms.mapTo(HashSet()) { it.threadId }.apply {
            shownBots(bots).filter { !it.isDefault }.mapNotNullTo(this) { it.dmThreadId }
        }

    /** The groups show once the computer answers for bots and has one on. */
    fun shows(supported: Boolean, loaded: Boolean, bots: List<BotProfile>): Boolean =
        supported && loaded && shownBots(bots).isNotEmpty()

    fun decode(raw: String): Map<Group, Boolean> = buildMap {
        for (pair in raw.split(",")) {
            val (k, v) = pair.split("=", limit = 2).takeIf { it.size == 2 } ?: continue
            val g = Group.entries.firstOrNull { it.id == k } ?: continue
            when (v) { "1" -> put(g, true); "0" -> put(g, false) }
        }
    }

    fun encode(m: Map<Group, Boolean>): String =
        Group.entries.mapNotNull { g -> m[g]?.let { "${g.id}=${if (it) 1 else 0}" } }.joinToString(",")

    /** Whether group g is open: as last left, else open when it holds
     *  something of the user's (a bot of their own, a proposal, a room).
     *  Alma alone starts folded. */
    fun isOpen(g: Group, raw: String, bots: List<BotProfile>, rooms: List<BotRoom>, proposals: Int): Boolean =
        decode(raw)[g] ?: when (g) {
            Group.Rooms -> rooms.isNotEmpty()
            Group.Bots -> rooms.isNotEmpty() || proposals > 0 || bots.any { !it.isDefault }
        }

    /** raw with group g set open or folded, the other group as it was. */
    fun setting(g: Group, open: Boolean, raw: String): String = encode(decode(raw) + (g to open))
}

/** What the rows on top of the list do. */
@Stable
internal class BotsHubActions(
    val openBot: (BotProfile) -> Unit,
    val openThread: (String) -> Unit,
    val newChat: (BotProfile) -> Unit,
    /** New Room, with the bot already in it when one is given. */
    val newRoom: (BotProfile?) -> Unit,
    val manage: () -> Unit,
    val setOpen: (BotsSidebar.Group, Boolean) -> Unit,
)

// On the page itself, with the chats' own edges: no fill, edge or corner
// behind the group, which looked stuck on (iOS's TopHubStyle).
private val hubGutter = Theme.Spacing.gutter
private val hubReach = 8.dp
private val hubIcon = 26.dp

internal fun LazyListScope.botsHub(
    app: AppModel,
    bots: List<BotProfile>,
    rooms: List<BotRoom>,
    raw: String,
    proposals: Int,
    a: BotsHubActions,
) {
    val botsOpen = bots.isNotEmpty() && BotsSidebar.isOpen(BotsSidebar.Group.Bots, raw, app.bots.bots, rooms, proposals)
    val roomsOpen = rooms.isNotEmpty() && BotsSidebar.isOpen(BotsSidebar.Group.Rooms, raw, app.bots.bots, rooms, proposals)
    item(key = "hub-bots", contentType = "hub-header") {
        HubHeader(
            if (proposals > 0) "Bots ($proposals new)" else "Bots",
            bots.size,
            dot = proposals > 0,
            open = if (bots.isEmpty()) null else botsOpen,
            toggle = { a.setOpen(BotsSidebar.Group.Bots, !botsOpen) },
            // On Rooms once there is one; until then here, so the first
            // room is one tap away too.
            newRoom = if (rooms.isEmpty() && app.status.isOnline) ({ a.newRoom(null) }) else null,
            manage = a.manage,
        )
    }
    if (botsOpen) items(bots, key = { "hub-bot-${it.id}" }, contentType = { "hub-row" }) { bot ->
        Box(Modifier.animateItem()) { HubBotRow(app, bot, a) }
    }
    if (rooms.isNotEmpty()) {
        item(key = "hub-rooms", contentType = "hub-header") {
            HubHeader(
                "Rooms", rooms.size,
                open = roomsOpen,
                toggle = { a.setOpen(BotsSidebar.Group.Rooms, !roomsOpen) },
                newRoom = if (app.status.isOnline) ({ a.newRoom(null) }) else null,
            )
        }
        if (roomsOpen) items(rooms, key = { "hub-room-${it.threadId}" }, contentType = { "hub-row" }) { room ->
            Box(Modifier.animateItem()) { HubRoomRow(app, room, a) }
        }
    }
    item(key = "hub-end") { Spacer(Modifier.height(10.dp)) }
}

/** The plain list's own title under the hub: which rows are chats. */
internal fun LazyListScope.hubChatsTitle() {
    item(key = "hub-chats") {
        Box(Modifier.padding(start = hubGutter, end = hubGutter, top = 4.dp, bottom = 2.dp).semantics { heading() }) {
            T("Chats", IosFont.footnote.semibold, Theme.Text.tertiary, maxLines = 1)
        }
    }
}

@Composable
private fun HubHeader(
    title: String,
    count: Int,
    dot: Boolean = false,
    /** null: nothing to fold. */
    open: Boolean?,
    toggle: () -> Unit,
    newRoom: (() -> Unit)? = null,
    manage: (() -> Unit)? = null,
) {
    val angle by animateFloatAsState(if (open == true) 90f else 0f, Motion.snappy(), label = "hub-fold")
    val state = when (open) { true -> L10n.tr("Expanded"); false -> L10n.tr("Collapsed"); null -> "" }
    Row(
        Modifier.fillMaxWidth().padding(start = hubGutter, end = hubGutter, top = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier.weight(1f).pressableRow(enabled = open != null, onClick = toggle)
                .semantics { heading(); if (state.isNotEmpty()) stateDescription = state }
                .heightIn(min = 36.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            T(title, IosFont.footnote.semibold, Theme.Text.tertiary, maxLines = 1)
            if (count > 0) T("$count", IosFont.footnote.copy(fontFeatureSettings = "tnum"), Theme.Text.tertiary, maxLines = 1)
            if (dot) Box(Modifier.size(6.dp).background(Theme.Personal.ochre, CircleShape))
            if (open != null) Box(Modifier.width(12.dp).rotate(angle), contentAlignment = Alignment.Center) {
                Sym("chevron.right", 9.5.dp, Theme.Text.tertiary)
            }
        }
        if (newRoom != null) {
            val label = L10n.tr("New Room")
            Box(
                Modifier.pressableRow(onClick = newRoom).size(width = 44.dp, height = 36.dp).semantics { contentDescription = label },
                contentAlignment = Alignment.CenterEnd,
            ) { Sym("plus", 15.dp, Theme.Text.secondary) }
        }
        if (manage != null) {
            Box(
                Modifier.pressableRow(onClick = manage).widthIn(min = 44.dp).heightIn(min = 36.dp).padding(start = 8.dp),
                contentAlignment = Alignment.CenterEnd,
            ) { T("Manage", IosFont.footnote, Theme.Text.secondary, maxLines = 1) }
        }
    }
}

/** One line, sized as a chat's; the open chat's mark reaches past the text. */
@Composable
private fun HubRow(picked: Boolean, onClick: () -> Unit, onLongClick: (() -> Unit)? = null, ready: (() -> Unit)? = null, content: @Composable RowScope.() -> Unit) {
    Row(
        Modifier.fillMaxWidth().padding(horizontal = hubGutter - hubReach)
            .clip(RoundedCornerShape(10.dp))
            .then(if (picked) Modifier.background(Sys.fill) else Modifier)
            .then(if (ready != null) Modifier.beforeTap(ready) else Modifier)
            .pressableRow(onLongClick = onLongClick, onClick = onClick)
            .padding(horizontal = hubReach, vertical = 6.dp)
            .heightIn(min = 32.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        content = content,
    )
}

@Composable
private fun RowScope.HubTitle(name: String, tag: String? = null) {
    Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        T(name, IosFont.callout.copy(fontWeight = FontWeight.Medium), Theme.Text.primary, Modifier.weight(1f, fill = false), maxLines = 1)
        if (tag != null) T(tag, IosFont.caption, Theme.Text.tertiary, maxLines = 1)
    }
}

/** Quiet teal pulse: this bot or room is at work. */
@Composable
private fun HubActivityDot() = BreathingDot(Theme.Personal.teal, 6.5.dp, breathing = !LocalReduceMotion.current)

@Composable
private fun HubBotRow(app: AppModel, bot: BotProfile, a: BotsHubActions) {
    val dm = bot.dmThreadId
    val working = dm != null && (app.bots.speakingBot(dm) != null || dm in app.generatingIds)
    val selected = LocalSidebarSelection.current
    val picked = selected != null && selected == dm
    var menu by remember { mutableStateOf(false) }
    // Looked up as the menu opens. Alma's are her own past conversations.
    var past by remember(bot.id) { mutableStateOf<List<Pair<String, String>>>(emptyList()) }
    LaunchedEffect(menu) {
        if (!menu) return@LaunchedEffect
        past = if (bot.isDefault) {
            runCatching { app.api?.personalPast() }.getOrNull()?.take(BotNewChat.PAST_MAX)
                ?.map { it.threadId to it.title.ifEmpty { "New Chat" } } ?: past
        } else {
            BotNewChat.past(bot, app.threads).map { it.id to BotNewChat.title(it.title, bot) }
        }
    }
    val row: @Composable (Boolean, (() -> Unit)?) -> Unit = { marked, onLong ->
        HubRow(marked, { a.openBot(bot) }, onLong, ready = bot.dmThreadId?.let { id -> { app.ready(id) } }) {
            BotAvatarCircle(avatar = bot.avatar, colorHex = bot.color, size = hubIcon, seed = bot.slug, mood = app.botMood(bot))
            HubTitle(bot.name, if (bot.isDefault) "Default" else null)
            if (working) HubActivityDot()
        }
    }
    val anchor = rememberContextMenuAnchor()
    Box(Modifier.contextMenuAnchor(anchor)) {
        row(picked) { Haptics.impact(Haptics.Impact.Medium); menu = true }
        val online = app.status.isOnline
        IosContextMenu(menu, { menu = false }, listOfNotNull(
            if (online) MenuItem("New Chat", "square.and.pencil") { a.newChat(bot) } else null,
            if (past.isNotEmpty()) MenuItem("Past Chats", "clock.arrow.circlepath", children = past.map { (id, title) ->
                MenuItem(title, "bubble.left") { a.openThread(id) }
            }) else null,
            if (online) MenuItem("New Room with @${bot.slug}", "plus") { a.newRoom(bot) } else null,
            MenuItem("Manage Bots", "person.2") { a.manage() },
        ), anchor, previewBackground = Theme.Surface.background) { row(false, null) }
    }
}

@Composable
private fun HubRoomRow(app: AppModel, room: BotRoom, a: BotsHubActions) {
    val selected = LocalSidebarSelection.current
    HubRow(selected != null && selected == room.threadId, { a.openThread(room.threadId) }, ready = { app.ready(room.threadId) }) {
        Box(Modifier.size(hubIcon), contentAlignment = Alignment.Center) {
            T("#", IosFont.callout.copy(fontWeight = FontWeight.Medium, fontSize = 17.sp), Theme.Text.tertiary, maxLines = 1)
        }
        HubTitle(room.title)
        if (room.threadId in app.generatingIds || app.bots.thinkingBots(room.threadId).isNotEmpty()) HubActivityDot()
        HubFaces(room)
    }
}

/** A room's members, the first three faces side by side, then +n. */
@Composable
private fun HubFaces(room: BotRoom, size: Dp = 18.dp) {
    val n = room.members.size
    val label = L10n.tr(if (n == 1) "1 bot" else "$n bots")
    Row(
        Modifier.semantics { contentDescription = label },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        room.members.take(3).forEach { m -> BotAvatarCircle(avatar = m.avatar, colorHex = m.color, size = size, seed = m.slug) }
        if (n > 3) T("+${n - 3}", IosFont.caption2.copy(fontWeight = FontWeight.Medium, fontFeatureSettings = "tnum"), Theme.Text.tertiary, maxLines = 1)
    }
}
