// The Swarm panel of a herdr chat: the strip above the composer while the
// chat's pane is in a swarm, and the sheet it opens (Overview, Board,
// Members, Graph). Monochrome; the accent only for what is about the person
// (a post naming them, a member waiting on them). Port of the desktop's
// hdc_swarm.go; the model and words are in AgentSwarmModels.kt.

package me.yetone.alma.agents

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.HourglassEmpty
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import me.yetone.alma.chat.shimmer
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.IosSheet
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.LocalNav
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.floatingChrome
import me.yetone.alma.design.pressable
import me.yetone.alma.design.pressableRow
import me.yetone.alma.design.semibold
import me.yetone.alma.design.medium
import me.yetone.alma.design.sysFont
import me.yetone.alma.networking.Backend
import me.yetone.alma.support.JsonValue
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/** What the panel asks the computer to do; each is followed by a fresh read. */
class SwarmActions(
    val post: (String) -> Unit = {},
    val kill: (String) -> Unit = {},
    val end: () -> Unit = {},
    val openPane: (String) -> Unit = {},
)

/** The strip and its sheet for a herdr chat, following the pane's swarm
 *  while the chat is on screen. */
@Composable
fun AgentSwarmBar(
    backend: Backend, model: AgentSwarmModel, modifier: Modifier = Modifier,
    /** Folded away for now (a phone's keyboard is up); the panel stays. */
    hidden: Boolean = false,
) {
    val computer = LocalHerdrComputer.current
    val lifecycle = androidx.lifecycle.compose.LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(model, backend) {
        lifecycle.repeatOnLifecycle(androidx.lifecycle.Lifecycle.State.STARTED) { model.run(backend) }
    }
    var open by remember { mutableStateOf(false) }
    // The last swarm shown, so the strip can leave as it was.
    var last by remember { mutableStateOf(model.snap) }
    model.snap?.let { last = it }
    androidx.compose.animation.AnimatedVisibility(model.snap != null && !hidden, enter = floatUpEnter(), exit = floatUpExit()) {
        val snap = last ?: return@AnimatedVisibility
        Box(modifier) {
            AgentSwarmStrip(snap) {
                model.tab = if (snap.mentions > 0) "board" else "overview"
                model.jump++
                open = true
            }
        }
    }
    if (model.snap == null) open = false
    if (open) {
        val scope = rememberCoroutineScope()
        val nav = LocalNav.current
        val actions = remember(model, backend) {
            SwarmActions(
                post = { text ->
                    val body = model.postBody(text) ?: return@SwarmActions
                    model.draft = ""
                    model.jump++
                    scope.launch { model.call(backend, "/api/herdr/swarm/post", body) }
                },
                kill = { name ->
                    val id = model.snap?.swarm?.id ?: return@SwarmActions
                    scope.launch { model.call(backend, "/api/herdr/swarm/kill", JsonValue.of("as" to Swarm.YOU, "id" to id, "name" to name)) }
                },
                end = {
                    val id = model.snap?.swarm?.id ?: return@SwarmActions
                    scope.launch { model.call(backend, "/api/herdr/swarm/end", JsonValue.of("id" to id)) }
                },
                openPane = { pane -> open = false; nav?.push(AgentRoute.pane(HerdrScope.scoped(pane, computer))) },
            )
        }
        IosSheet(onDismiss = { open = false }, page = true) {
            AgentSwarmPanel(model, actions, Modifier.fillMaxWidth().fillMaxHeight(0.94f))
        }
    }
}

// ---- Colours ----

@Composable
internal fun swarmStateColor(state: String): Color = when (state) {
    "working" -> Theme.Palette.foreground
    "blocked" -> Theme.Palette.primary
    "starting" -> Theme.Palette.mutedForeground
    "stopped", "killed" -> Theme.Palette.mutedForeground.copy(alpha = 0.35f)
    else -> Theme.Palette.mutedForeground.copy(alpha = 0.55f)
}

private val hhmm = DateTimeFormatter.ofPattern("HH:mm")
internal fun swarmClock(t: Instant?): String = t?.atZone(ZoneId.systemDefault())?.format(hhmm) ?: ""

private val ease = Motion.enter

// ---- The strip ----

@Composable
fun AgentSwarmStrip(snap: SwarmSnap, onOpen: () -> Unit) {
    val s = snap.swarm
    val done = s.done != null
    val needs = !done && snap.mentions + snap.blocked > 0
    val workers = snap.workers.size
    val fg = Theme.Palette.foreground
    val muted = Theme.Palette.mutedForeground
    Row(
        Modifier.fillMaxWidth().height(44.dp)
            .floatingChrome(CircleShape)
            .pressable(scale = 0.98f, onClick = onOpen)
            .semantics { contentDescription = SwarmL.open }
            .padding(start = 16.dp, end = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        val live = snap.members.filter { !it.killed }
        Row(horizontalArrangement = Arrangement.spacedBy(3.dp), verticalAlignment = Alignment.CenterVertically) {
            live.take(8).forEach { m ->
                me.yetone.alma.design.BreathingDot(swarmStateColor(m.state), 7.dp, breathing = m.state == "working" && !me.yetone.alma.design.plainEffects)
            }
            if (live.size > 8) T("+${live.size - 8}", sysFont(11, FontWeight.Medium), muted)
        }
        // Title over its counts: a phone's strip has no room for both in a line.
        Column(Modifier.weight(1f)) {
            T(snap.title, sysFont(13, FontWeight.SemiBold), fg, maxLines = 1)
            val meta = if (done) SwarmL.done
            else SwarmL.working(s.count("working") + s.count("starting")) + " · " + SwarmL.waiting(s.count("waiting"))
            T(meta, sysFont(11), muted, maxLines = 1)
        }
        if (needs) {
            Row(
                Modifier.clip(CircleShape).background(Theme.Palette.primary.copy(alpha = 0.12f)).padding(horizontal = 8.dp, vertical = 3.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Box(Modifier.size(5.dp).background(Theme.Palette.primary, CircleShape))
                T(SwarmL.needsYou, sysFont(12, FontWeight.SemiBold), Theme.Palette.primary, maxLines = 1)
            }
        }
        SwarmRing(snap.doneWorkers, workers, 16.dp)
        T("${snap.doneWorkers}/$workers", sysFont(12, FontWeight.Medium).copy(fontFeatureSettings = "tnum"), muted)
        Sym("chevron.right", 13.dp, muted)
    }
}

@Composable
private fun SwarmRing(done: Int, total: Int, size: Dp) {
    val target = if (total > 0) done.toFloat() / total else 0f
    val f by animateFloatAsState(target, tween(280, easing = ease), label = "swarm-ring")
    val track = Theme.Palette.muted
    val fg = Theme.Palette.foreground
    Canvas(Modifier.size(size)) {
        val w = 2.2.dp.toPx()
        drawCircle(track, radius = (this.size.minDimension - w) / 2, style = Stroke(w))
        if (f > 0f) drawArc(fg, -90f, 360f * f, false, topLeft = Offset(w / 2, w / 2), size = androidx.compose.ui.geometry.Size(this.size.width - w, this.size.height - w), style = Stroke(w, cap = StrokeCap.Round))
    }
}

// ---- The sheet ----

private val tabs = listOf("overview", "board", "members", "graph")

@Composable
fun AgentSwarmPanel(model: AgentSwarmModel, actions: SwarmActions, modifier: Modifier = Modifier) {
    val snap = model.snap ?: return
    Column(modifier) {
        SwarmHeader(model, snap)
        Box(Modifier.weight(1f).fillMaxWidth()) {
            when (model.tab) {
                "board" -> SwarmBoard(model, snap, actions)
                "members" -> SwarmMembers(model, snap, actions)
                "graph" -> AgentSwarmGraph(model, snap, Modifier.fillMaxSize())
                else -> SwarmOverview(model, snap, actions)
            }
        }
    }
}

@Composable
private fun SwarmHeader(model: AgentSwarmModel, snap: SwarmSnap) {
    val muted = Theme.Palette.mutedForeground
    Column(Modifier.fillMaxWidth().padding(start = 20.dp, end = 20.dp, top = 6.dp, bottom = 10.dp)) {
        T(snap.title, IosFont.title3.semibold, Theme.Palette.foreground, maxLines = 2)
        val meta = buildList {
            add(SwarmL.workers(snap.workers.size))
            add(SwarmL.posts(snap.total))
            snap.swarm.createdAt?.let { add(SwarmL.since(swarmClock(it))) }
        }.joinToString(" · ")
        T(meta, IosFont.footnote, muted, maxLines = 1, modifier = Modifier.padding(top = 2.dp))
        model.error?.let { T(it, IosFont.footnote, Theme.Palette.destructive, modifier = Modifier.padding(top = 4.dp)) }
        Spacer(Modifier.height(12.dp))
        // Segmented tabs, the thumb sliding between them.
        BoxWithConstraints(
            Modifier.fillMaxWidth().height(34.dp).clip(RoundedCornerShape(10.dp)).background(Theme.Palette.muted).padding(2.dp),
        ) {
            val w = maxWidth / tabs.size
            val i = tabs.indexOf(model.tab).coerceAtLeast(0)
            val x by animateDpAsState(w * i, tween(240, easing = Motion.move), label = "swarm-tab")
            Box(
                Modifier.offset(x = x).width(w).fillMaxHeight()
                    .clip(RoundedCornerShape(8.dp))
                    .background(if (LocalDark.current) Color(0xFF3A3D42) else Color.White),
            )
            Row(Modifier.fillMaxSize()) {
                tabs.forEach { id ->
                    var label = SwarmL.tab(id)
                    if (id == "board" && snap.mentions > 0) label += " · ${snap.mentions}"
                    val on = model.tab == id
                    Box(
                        Modifier.weight(1f).fillMaxHeight().pressable(scale = 1f, dim = 0.7f) {
                            if (id == "board" && model.tab != "board") model.jump++
                            model.tab = id
                        },
                        contentAlignment = Alignment.Center,
                    ) {
                        T(
                            label,
                            sysFont(13, if (on) FontWeight.SemiBold else FontWeight.Medium),
                            if (id == "board" && snap.mentions > 0) Theme.Palette.primary
                            else if (on) Theme.Palette.foreground else muted,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}

// ---- Overview ----

@Composable
private fun SwarmOverview(model: AgentSwarmModel, snap: SwarmSnap, actions: SwarmActions) {
    val s = snap.swarm
    val fg = Theme.Palette.foreground
    val muted = Theme.Palette.mutedForeground
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).padding(bottom = 32.dp),
        verticalArrangement = Arrangement.spacedBy(18.dp),
    ) {
        val goal = snap.plan
        if (goal?.goalTitle != null || goal?.goalLine != null) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                goal.goalTitle?.let { T(it, sysFont(19, FontWeight.SemiBold), fg) }
                goal.goalLine?.let { T(it, IosFont.subheadline, muted) }
            }
        }
        s.done?.let { d ->
            Row(
                Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(Theme.Palette.muted).padding(12.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Sym("checkmark.circle.fill", 18.dp, fg)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    T(SwarmL.finished, IosFont.subheadline.semibold, fg)
                    if (d.summary.isNotEmpty()) T(d.summary, IosFont.footnote, muted)
                }
            }
        }
        // Progress
        val total = snap.workers.size
        val done = snap.doneWorkers
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                T(SwarmL.progress, IosFont.footnote.semibold, fg, modifier = Modifier.weight(1f))
                T(SwarmL.ofDone(done, total), IosFont.footnote, muted)
            }
            val f by animateFloatAsState(if (total > 0) done.toFloat() / total else 0f, tween(280, easing = ease), label = "swarm-progress")
            Box(Modifier.fillMaxWidth().height(5.dp).clip(CircleShape).background(Theme.Palette.muted)) {
                Box(Modifier.fillMaxWidth(f).fillMaxHeight().clip(CircleShape).background(fg))
            }
        }
        // Tiles
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            listOf(
                "working" to s.count("working") + s.count("starting"),
                "waiting" to s.count("waiting"),
                "blocked" to s.count("blocked"),
                "stopped" to s.count("stopped"),
            ).forEach { (k, n) -> SwarmTile(k, n, Modifier.weight(1f)) }
        }
        // Plan threads and their tasks
        for (sec in Swarm.sections(snap)) {
            Column {
                T(sec.title.uppercase(), sysFont(12, FontWeight.SemiBold), muted, modifier = Modifier.padding(bottom = 2.dp))
                if (sec.goal.isNotEmpty()) T(sec.goal, IosFont.footnote, muted, modifier = Modifier.padding(bottom = 4.dp))
                sec.members.forEach { m -> SwarmTaskRow(snap, m, actions) }
            }
        }
        if (s.done == null) SwarmEndButton(model, actions)
    }
}

@Composable
private fun SwarmTile(state: String, n: Int, modifier: Modifier) {
    val primary = Theme.Palette.primary
    val hot = state == "blocked" && n > 0
    val shape = RoundedCornerShape(12.dp)
    Column(
        modifier.clip(shape)
            .background(if (hot) primary.copy(alpha = 0.08f) else Theme.Palette.muted.copy(alpha = 0.6f))
            .then(if (hot) Modifier.border(1.dp, primary.copy(alpha = 0.3f), shape) else Modifier)
            .padding(horizontal = 10.dp, vertical = 9.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        val numColor = when {
            hot -> primary
            n == 0 -> Theme.Palette.mutedForeground.copy(alpha = 0.6f)
            else -> Theme.Palette.foreground
        }
        T("$n", sysFont(20, FontWeight.SemiBold).copy(fontFeatureSettings = "tnum"), numColor)
        T(SwarmL.state(state), sysFont(11, FontWeight.Medium), if (hot) primary else Theme.Palette.mutedForeground, maxLines = 1)
    }
}

@Composable
private fun SwarmTaskRow(snap: SwarmSnap, m: SwarmMember, actions: SwarmActions) {
    val fg = Theme.Palette.foreground
    val muted = Theme.Palette.mutedForeground
    Row(
        Modifier.fillMaxWidth()
            .then(if (m.pane != null) Modifier.pressableRow { actions.openPane(m.pane) } else Modifier)
            .semantics { contentDescription = SwarmL.openChat(m.name) }
            .padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(Modifier.size(16.dp).padding(top = 2.dp), contentAlignment = Alignment.Center) {
            if (m.done) Sym("checkmark.circle.fill", 15.dp, fg)
            else me.yetone.alma.design.BreathingDot(swarmStateColor(m.state), 8.dp, breathing = m.state == "working" && !me.yetone.alma.design.plainEffects)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(m.name, IosFont.subheadline.semibold, fg, maxLines = 1)
            val text = if (m.state == "working" && m.activity != null) m.activity else snap.plan?.tasks?.get(m.name) ?: m.brief
            text?.let { T(it, IosFont.footnote, muted, maxLines = 2) }
        }
        val label = if (m.done) SwarmL.done else SwarmL.state(m.state)
        val color = when {
            m.done -> muted.copy(alpha = 0.75f)
            m.state == "blocked" -> Theme.Palette.primary
            m.state == "working" -> fg.copy(alpha = 0.75f)
            else -> muted.copy(alpha = 0.75f)
        }
        T(label, sysFont(12, FontWeight.Medium), color, maxLines = 1, modifier = Modifier.padding(top = 2.dp))
    }
}

@Composable
private fun SwarmEndButton(model: AgentSwarmModel, actions: SwarmActions) {
    val armed = model.armed == "end"
    LaunchedEffect(armed) { if (armed) { delay(3_000); if (model.armed == "end") model.armed = null } }
    val d = Theme.Palette.destructive
    val shape = RoundedCornerShape(12.dp)
    Box(
        Modifier.fillMaxWidth().height(44.dp).clip(shape)
            .background(if (armed) d.copy(alpha = 0.08f) else Theme.Palette.muted.copy(alpha = 0.6f))
            .border(1.dp, if (armed) d else Color.Transparent, shape)
            .pressable(enabled = !model.sending, scale = 0.98f) {
                if (armed) { model.armed = null; actions.end() } else model.armed = "end"
            },
        contentAlignment = Alignment.Center,
    ) {
        T(if (armed) SwarmL.endConfirm else SwarmL.end, IosFont.subheadline.semibold, if (armed) d else Theme.Palette.foreground)
    }
}

// ---- Avatars ----

@Composable
internal fun SwarmAvatar(snap: SwarmSnap, name: String, size: Dp) {
    val fg = Theme.Palette.foreground
    val bg = Theme.Palette.background
    val m = snap.member(name)
    val coord = m?.isCoordinator == true || name == Swarm.COORD
    val (fill, ink) = when {
        name == Swarm.YOU -> Theme.Palette.primary to Theme.Palette.primaryForeground
        coord -> fg to bg
        else -> Theme.Palette.muted to fg
    }
    val ring = m?.state?.takeIf { it == "working" || it == "blocked" }
    Box(
        Modifier.size(size).clip(CircleShape).background(fill)
            .then(if (ring != null) Modifier.border(1.5.dp, swarmStateColor(ring), CircleShape) else Modifier),
        contentAlignment = Alignment.Center,
    ) {
        if (name == Swarm.MONITOR) Icon(Icons.Outlined.HourglassEmpty, null, Modifier.size(size * 0.56f), tint = ink)
        else T(Swarm.initial(name), sysFont((size.value * 0.46f).toInt(), FontWeight.SemiBold), ink)
    }
}

// ---- Board ----

@Composable
private fun SwarmBoard(model: AgentSwarmModel, snap: SwarmSnap, actions: SwarmActions) {
    val muted = Theme.Palette.mutedForeground
    val chans = snap.channels.filter { !it.archived && it.name != "main" }
    val channel = model.channel.ifEmpty { "main" }
    val posts = remember(snap, channel) { snap.posts.filter { it.channelName == channel } }
    val list = rememberLazyListState()
    val atEnd by remember { derivedStateOf { val l = list.layoutInfo; val last = l.visibleItemsInfo.lastOrNull(); last == null || last.index >= l.totalItemsCount - 2 } }
    // Follow new posts when already at the end; jump there when asked.
    var wasAtEnd by remember { mutableStateOf(true) }
    LaunchedEffect(list) { snapshotFlow { atEnd }.distinctUntilChanged().collect { wasAtEnd = it } }
    LaunchedEffect(posts.lastOrNull()?.seq) {
        if (posts.isNotEmpty() && wasAtEnd) list.animateScrollToItem(posts.size)
    }
    LaunchedEffect(model.jump, channel) { if (posts.isNotEmpty()) list.scrollToItem(posts.size) }
    Column(Modifier.fillMaxSize()) {
        if (chans.isNotEmpty()) {
            Row(
                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 20.dp, vertical = 4.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                SwarmChip("#main", channel == "main") { model.channel = "main" }
                chans.forEach { c -> SwarmChip("#${c.name}", channel == c.name) { model.channel = c.name } }
            }
        }
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), state = list) {
            if (posts.isEmpty()) {
                item { T(SwarmL.noPosts, IosFont.subheadline, muted, modifier = Modifier.fillMaxWidth().padding(40.dp), align = androidx.compose.ui.text.style.TextAlign.Center) }
            } else if (posts.first().seq > 1 && snap.total > snap.posts.size) {
                item { T(SwarmL.older, IosFont.caption2, muted, modifier = Modifier.padding(horizontal = 20.dp, vertical = 8.dp)) }
            }
            items(posts.size, key = { posts[it].seq }) { i ->
                val p = posts[i]
                val prev = posts.getOrNull(i - 1)
                val grouped = prev != null && prev.agent == p.agent && p.kind == null && prev.kind == null &&
                    p.time != null && prev.time != null && java.time.Duration.between(prev.time, p.time).seconds < 120
                SwarmPostRow(snap, p, grouped, model.arrived[p.seq])
            }
            item { Spacer(Modifier.height(8.dp)) }
        }
        SwarmComposer(model, snap, channel, actions)
    }
}

@Composable
private fun SwarmChip(label: String, on: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.clip(CircleShape)
            .background(if (on) Theme.Palette.foreground else Theme.Palette.muted)
            .pressable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 6.dp),
    ) {
        T(label, sysFont(13, FontWeight.Medium), if (on) Theme.Palette.background else Theme.Palette.foreground, maxLines = 1)
    }
}

@Composable
private fun SwarmPostRow(snap: SwarmSnap, p: SwarmPost, grouped: Boolean, arrivedAt: Long?) {
    val fg = Theme.Palette.foreground
    val muted = Theme.Palette.mutedForeground
    val primary = Theme.Palette.primary
    val reduce = LocalReduceMotion.current
    // A post that just came in rises into place.
    val fresh = arrivedAt != null && System.currentTimeMillis() - arrivedAt < 1_500
    val rise = remember(p.seq) { Animatable(if (fresh) 0f else 1f) }
    LaunchedEffect(p.seq) { if (rise.value < 1f) rise.animateTo(1f, tween(260, easing = ease)) }
    val px = with(LocalDensity.current) { 10.dp.toPx() }
    val forYou = p.agent != Swarm.YOU && p.names(Swarm.YOU)
    val quiet = p.kind == "stall" || p.kind == "nudge" || p.kind == "system"
    Row(
        Modifier.fillMaxWidth()
            .graphicsLayer {
                alpha = rise.value * (if (quiet) 0.8f else 1f)
                if (!reduce) translationY = (1f - rise.value) * px
            }
            .background(if (forYou) primary.copy(alpha = 0.10f) else Color.Transparent)
            .padding(start = 20.dp, end = 20.dp, top = if (grouped) 2.dp else 10.dp, bottom = 2.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(Modifier.width(24.dp)) { if (!grouped) SwarmAvatar(snap, p.agent, 24.dp) }
        Column(Modifier.weight(1f)) {
            if (!grouped) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    T(if (p.agent == Swarm.YOU) SwarmL.you else p.agent, IosFont.footnote.semibold, if (p.agent == Swarm.YOU) primary else fg, maxLines = 1)
                    if (p.channelName != "main") T("#${p.channelName}", IosFont.caption2, muted, maxLines = 1)
                    T(swarmClock(p.time), IosFont.caption2, muted)
                    SwarmL.badge(p.kind)?.let { b ->
                        T(b, sysFont(10, FontWeight.SemiBold), fg, maxLines = 1,
                            modifier = Modifier.clip(RoundedCornerShape(4.dp)).background(Theme.Palette.muted).padding(horizontal = 5.dp, vertical = 1.dp))
                    }
                    Spacer(Modifier.weight(1f))
                    T("#${p.seq}", IosFont.caption2, muted.copy(alpha = 0.6f))
                }
            }
            SwarmRichText(p.text)
        }
    }
}

@Composable
internal fun swarmAnnotated(text: String): AnnotatedString {
    val fg = Theme.Palette.foreground
    val muted = Theme.Palette.mutedForeground
    val primary = Theme.Palette.primary
    return remember(text, fg, muted, primary) {
        buildAnnotatedString {
            for ((tok, s) in Swarm.runs(text)) when (tok) {
                Swarm.Tok.Text -> append(s)
                Swarm.Tok.Mention -> withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = fg)) { append(s) }
                Swarm.Tok.You -> withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = primary, background = primary.copy(alpha = 0.12f))) { append(s) }
                Swarm.Tok.Ref -> withStyle(SpanStyle(color = muted, textDecoration = TextDecoration.Underline)) { append(s) }
            }
        }
    }
}

@Composable
private fun SwarmRichText(text: String) {
    val rich = swarmAnnotated(text)
    var expanded by remember(text) { mutableStateOf(false) }
    var over by remember(text) { mutableStateOf(text.length > 900) }
    BasicText(
        rich,
        style = IosFont.subheadline.copy(color = Theme.Palette.foreground),
        maxLines = if (expanded) Int.MAX_VALUE else 8,
        overflow = TextOverflow.Ellipsis,
        onTextLayout = { if (it.hasVisualOverflow) over = true },
    )
    if (over && !expanded) {
        T(SwarmL.more, IosFont.footnote.semibold, Theme.Palette.mutedForeground,
            modifier = Modifier.padding(top = 2.dp).pressable { expanded = true })
    }
}

@Composable
private fun SwarmComposer(model: AgentSwarmModel, snap: SwarmSnap, channel: String, actions: SwarmActions) {
    if (snap.swarm.done != null) return
    val fg = Theme.Palette.foreground
    val muted = Theme.Palette.mutedForeground
    val can = model.draft.isNotBlank() && !model.sending
    val send = { if (can) actions.post(model.draft.trim()) }
    Row(
        Modifier.fillMaxWidth().imePadding().padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.Bottom,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            Modifier.weight(1f).heightIn(min = 40.dp).clip(RoundedCornerShape(20.dp))
                .background(Theme.Palette.muted.copy(alpha = 0.7f)).padding(horizontal = 16.dp, vertical = 10.dp),
            contentAlignment = Alignment.CenterStart,
        ) {
            if (model.draft.isEmpty()) {
                T(if (channel == "main") SwarmL.placeholder else SwarmL.placeholderIn(channel), IosFont.subheadline, muted, maxLines = 1)
            }
            BasicTextField(
                model.draft, { model.draft = it },
                Modifier.fillMaxWidth(),
                textStyle = IosFont.subheadline.copy(color = fg),
                cursorBrush = SolidColor(Theme.Palette.primary),
                maxLines = 5,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                keyboardActions = KeyboardActions(onSend = { send() }),
            )
        }
        Box(
            Modifier.size(40.dp).clip(CircleShape)
                .background(if (can) fg else Theme.Palette.muted)
                .pressable(enabled = can) { send() }
                .semantics { contentDescription = SwarmL.send },
            contentAlignment = Alignment.Center,
        ) {
            Sym("arrow.up", 18.dp, if (can) Theme.Palette.background else muted)
        }
    }
}

// ---- Members ----

@Composable
private fun SwarmMembers(model: AgentSwarmModel, snap: SwarmSnap, actions: SwarmActions) {
    val rows = remember(snap) { Swarm.tree(snap) }
    LazyColumn(Modifier.fillMaxSize()) {
        items(rows, key = { it.first.name }) { (m, depth) -> SwarmMemberRow(model, snap, m, depth, actions) }
        item { Spacer(Modifier.height(24.dp)) }
    }
}

@Composable
private fun SwarmMemberRow(model: AgentSwarmModel, snap: SwarmSnap, m: SwarmMember, depth: Int, actions: SwarmActions) {
    val fg = Theme.Palette.foreground
    val muted = Theme.Palette.mutedForeground
    val armed = model.armed == m.name
    LaunchedEffect(armed) { if (armed) { delay(3_000); if (model.armed == m.name) model.armed = null } }
    Row(
        Modifier.fillMaxWidth()
            .graphicsLayer { alpha = if (m.killed) 0.45f else 1f }
            .then(if (m.pane != null && !m.killed) Modifier.pressableRow { actions.openPane(m.pane) } else Modifier)
            .padding(start = 20.dp + 19.5.dp * depth, end = 16.dp, top = 9.dp, bottom = 9.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        SwarmAvatar(snap, m.name, 28.dp)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                BasicText(
                    m.name,
                    style = IosFont.subheadline.semibold.copy(color = fg, textDecoration = if (m.killed) TextDecoration.LineThrough else null),
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (m.isCoordinator && m.name != Swarm.COORD) T(SwarmL.coordinator, IosFont.caption2, muted, maxLines = 1)
                if (m.done) Sym("checkmark.circle.fill", 13.dp, fg)
                Box(Modifier.size(6.dp).background(swarmStateColor(m.state), CircleShape))
                T(if (m.done) SwarmL.done else SwarmL.state(m.state), sysFont(12, FontWeight.Medium),
                    if (m.state == "blocked" && !m.done) Theme.Palette.primary else muted, maxLines = 1)
            }
            val line = if (m.state == "working" && m.activity != null) m.activity else m.brief
            line?.let {
                T(it, IosFont.footnote, muted, maxLines = 2,
                    modifier = Modifier.shimmer(m.state == "working"))
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                val who = listOfNotNull(m.agent, m.model?.let { HerdrAgentSettings.displayName(it) }).joinToString(" · ")
                if (who.isNotEmpty()) T(who, IosFont.caption2, muted, maxLines = 1, modifier = Modifier.weight(1f, fill = false))
                Sym("bubble.left", 11.dp, muted)
                T("${m.posts}", IosFont.caption2, muted)
                if (m.unread > 0) {
                    T("${m.unread}", sysFont(10, FontWeight.SemiBold), Theme.Palette.background,
                        modifier = Modifier.clip(CircleShape).background(fg).padding(horizontal = 6.dp, vertical = 1.dp))
                }
            }
        }
        if (!m.isCoordinator && !m.killed && snap.swarm.done == null) {
            Box(
                Modifier.padding(top = 2.dp).clip(CircleShape)
                    .then(if (armed) Modifier.border(1.dp, Theme.Palette.destructive, CircleShape) else Modifier)
                    .pressable(enabled = !model.sending) {
                        if (armed) { model.armed = null; actions.kill(m.name) } else model.armed = m.name
                    }
                    .semantics { contentDescription = SwarmL.kill(m.name) }
                    .padding(horizontal = if (armed) 10.dp else 6.dp, vertical = 5.dp),
                contentAlignment = Alignment.Center,
            ) {
                if (armed) T(SwarmL.killConfirm, sysFont(12, FontWeight.SemiBold), Theme.Palette.destructive)
                else Sym("xmark", 13.dp, muted)
            }
        }
    }
}
