// The Swarm panel's Graph tab: who @mentions whom. The coordinator in the
// middle, workers on a ring, helpers just outside next to their parent, and
// the person on top once they take part. Edges curve, thicker for more posts,
// fainter for older ones; each new post flies along its edge as a dot.
// Replay plays the board back one post every 260 ms. Port of the desktop's
// hdc_swarm.go graph.

package me.yetone.alma.agents

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import me.yetone.alma.design.Ambient
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.ambientFrames
import me.yetone.alma.design.pressable
import me.yetone.alma.design.sysFont
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.ln
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.sin

internal const val SWARM_REPLAY_STEP = 260L

/** A node of the graph, in dp from the canvas's top left. */
internal data class SwarmNode(val name: String, val x: Float, val y: Float, val r: Float, val member: SwarmMember?, val angle: Float)

/** Where each member sits, for a canvas `w` × `h` dp. */
internal fun swarmLayout(s: SwarmSnap, w: Float, h: Float): List<SwarmNode> {
    val short = min(w, h)
    val cx = w / 2
    val cy = h / 2 + 8
    val r1 = short * 0.30f
    val r2 = short * 0.45f
    val out = ArrayList<SwarmNode>()
    val live = s.members.filter { !it.killed }
    val coord = live.firstOrNull { it.isCoordinator }
    coord?.let { out += SwarmNode(it.name, cx, cy, 21f, it, 0f) }
    val names = live.map { it.name }.toSet()
    // A helper hangs off a non-coordinator member who is still there.
    fun isHelper(m: SwarmMember) = m.parent != null && m.parent != coord?.name && m.parent in names && m.parent != m.name
    val ring = live.filter { !it.isCoordinator && !isHelper(it) }
    val n = ring.size
    ring.forEachIndexed { i, m ->
        val a = (-PI / 2 + 2 * PI * i / n + (if (n > 1) PI / n else 0.0)).toFloat()
        out += SwarmNode(m.name, cx + r1 * cos(a), cy + r1 * sin(a), 17f, m, a)
    }
    // Helpers, ring by ring outwards, spread around their parent's angle.
    var parents = out.filter { it.member?.isCoordinator == false }
    var d = 2
    val placed = out.map { it.name }.toMutableSet()
    while (parents.isNotEmpty() && d < 6) {
        val next = ArrayList<SwarmNode>()
        for (p in parents) {
            val kids = live.filter { it.parent == p.name && it.name !in placed }
            val k = kids.size
            kids.forEachIndexed { i, m ->
                val a = p.angle + (0.42f / d) * (i - (k - 1) / 2f)
                val rad = r2 + (d - 2) * short * 0.1f
                val node = SwarmNode(m.name, cx + rad * cos(a), cy + rad * sin(a), 13f, m, a)
                out += node; next += node; placed += m.name
            }
        }
        parents = next
        d++
    }
    if (s.posts.any { it.agent == Swarm.YOU || it.names(Swarm.YOU) }) {
        out += SwarmNode(Swarm.YOU, cx, maxOf(30f, cy - r2 - 36), 14f, null, (-PI / 2).toFloat())
    }
    return out
}

/** Edges as of post `upTo` (all when null): from the snapshot, or rebuilt
 *  from the posts while replaying. */
internal fun swarmEdges(s: SwarmSnap, upTo: Int?): List<SwarmEdge> {
    if (upTo == null && s.edges.isNotEmpty()) return s.edges
    val m = LinkedHashMap<Pair<String, String>, SwarmEdge>()
    for (p in s.posts) {
        if (upTo != null && p.seq > upTo) break
        for (t in p.to) {
            if (t == p.agent) continue
            val k = p.agent to t
            val e = m[k]
            m[k] = SwarmEdge(p.agent, t, (e?.count ?: 0) + 1, p.seq)
        }
    }
    return m.values.toList()
}

private class Curve(val a: Offset, val c: Offset, val b: Offset) {
    fun at(t: Float): Offset {
        val u = 1 - t
        return Offset(u * u * a.x + 2 * u * t * c.x + t * t * b.x, u * u * a.y + 2 * u * t * c.y + t * t * b.y)
    }
}

/** The curve from a's rim to just short of b's, bowed to one side. */
private fun curve(a: SwarmNode, b: SwarmNode, px: Float): Curve {
    val dx = b.x - a.x
    val dy = b.y - a.y
    val l = hypot(dx, dy).coerceAtLeast(0.01f)
    val ux = dx / l
    val uy = dy / l
    val s = Offset((a.x + ux * (a.r + 3)) * px, (a.y + uy * (a.r + 3)) * px)
    val e = Offset((b.x - ux * (b.r + 4)) * px, (b.y - uy * (b.r + 4)) * px)
    val c = Offset(((a.x + b.x) / 2 - uy * l * 0.14f) * px, ((a.y + b.y) / 2 + ux * l * 0.14f) * px)
    return Curve(s, c, e)
}

@Composable
fun AgentSwarmGraph(model: AgentSwarmModel, snap: SwarmSnap, modifier: Modifier = Modifier) {
    // Visual effects off (or Remove animations): no pulse, no dots in flight.
    val reduce = me.yetone.alma.design.plainEffects
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    // A frame only while something moves (iOS: `animating`): it ran every
    // frame for as long as the panel was open, a still swarm included.
    val animating = model.replayFrom > 0 || (!reduce && (model.arrived.values.any { now - it < 1_000 } || snap.members.any { it.state == "working" }))
    LaunchedEffect(animating) {
        now = System.currentTimeMillis()
        if (animating) ambientFrames(Ambient.Move) { now = System.currentTimeMillis() }
    }
    val replayLen = (snap.posts.size + 4) * SWARM_REPLAY_STEP
    val replaying = model.replayFrom > 0 && now - model.replayFrom < replayLen
    LaunchedEffect(replaying) { if (!replaying && model.replayFrom > 0 && now - model.replayFrom >= replayLen) model.replayFrom = 0 }
    val idx = if (replaying) ((now - model.replayFrom) / SWARM_REPLAY_STEP).toInt() else -1
    val upTo = if (replaying) snap.posts.getOrNull(idx.coerceAtMost(snap.posts.size - 1))?.seq ?: 0 else null

    val fg = Theme.Palette.foreground
    val bg = Theme.Palette.background
    val muted = Theme.Palette.mutedForeground
    val mutedBg = Theme.Palette.muted
    val primary = Theme.Palette.primary
    val primaryFg = Theme.Palette.primaryForeground
    val nodeBg = if (LocalDark.current) Color(0xFF333333) else Color.White
    val stateColors = mapOf(
        "working" to swarmStateColor("working"), "blocked" to swarmStateColor("blocked"),
        "starting" to swarmStateColor("starting"), "stopped" to swarmStateColor("stopped"),
        "waiting" to swarmStateColor("waiting"), "killed" to swarmStateColor("killed"),
    )
    val measurer = rememberTextMeasurer()
    val labelStyle = TextStyle(fontSize = 11.sp, fontWeight = FontWeight.Medium, color = fg, textAlign = TextAlign.Center)

    BoxWithConstraints(modifier) {
        val w = maxWidth.value
        val h = maxHeight.value
        val nodes = remember(snap, w, h) { swarmLayout(snap, w, h - 28) }
        if (nodes.size <= 1) {
            T(SwarmL.noGraph, IosFont.subheadline, muted, modifier = Modifier.align(Alignment.Center).padding(32.dp), align = TextAlign.Center)
            return@BoxWithConstraints
        }
        val byName = nodes.associateBy { it.name }
        val edges = swarmEdges(snap, upTo)
        val top = upTo ?: (snap.posts.maxOfOrNull { it.seq } ?: 0)
        // The dots in flight: new posts, or the replay's last few.
        val flights = ArrayList<Triple<String, String, Float>>()
        if (!reduce) {
            if (replaying) {
                for (k in (idx - 3).coerceAtLeast(0)..idx.coerceAtMost(snap.posts.size - 1)) {
                    val p = snap.posts[k]
                    val t = (now - model.replayFrom - k * SWARM_REPLAY_STEP) / 900f
                    if (t in 0f..1f) p.to.forEach { flights += Triple(p.agent, it, t) }
                }
            } else {
                for (p in snap.posts) {
                    val at = model.arrived[p.seq] ?: continue
                    val t = (now - at) / 900f
                    if (t in 0f..1f) p.to.forEach { flights += Triple(p.agent, it, t) }
                }
            }
        }
        val pulse = (0.5f - 0.5f * cos(2 * PI * (now % 1600) / 1600.0)).toFloat()

        Canvas(Modifier.fillMaxSize()) {
            val px = density
            // Edges
            for (e in edges) {
                val a = byName[e.from] ?: continue
                val b = byName[e.to] ?: continue
                if (a == b) continue
                val rec = (1f - (top - e.last) / 24f).coerceIn(0f, 1f)
                val you = e.from == Swarm.YOU || e.to == Swarm.YOU
                val color = if (you) primary.copy(alpha = 0.18f + 0.4f * rec) else fg.copy(alpha = 0.10f + 0.32f * rec)
                val sw = 1f + min(2.5f, (ln(e.count.coerceAtLeast(1).toFloat()) / ln(2f)) * 0.8f)
                val c = curve(a, b, px)
                val path = Path().apply { moveTo(c.a.x, c.a.y); quadraticTo(c.c.x, c.c.y, c.b.x, c.b.y) }
                drawPath(path, color, style = Stroke(sw * px, cap = StrokeCap.Round))
                arrow(c, (4.5f + sw) * px, color)
            }
            // Flights
            for ((from, to, t) in flights) {
                val a = byName[from] ?: continue
                val b = byName[to] ?: continue
                if (a == b) continue
                val p = curve(a, b, px).at(1 - (1 - t).pow(3))
                val fade = if (t > 0.85f) (1 - t) / 0.15f else 1f
                val col = if (from == Swarm.YOU || to == Swarm.YOU) primary else fg
                drawCircle(col.copy(alpha = 0.18f * fade), 7f * px, p)
                drawCircle(col.copy(alpha = fade), 3.25f * px, p)
            }
            // Nodes
            for (n in nodes) {
                val m = n.member
                val center = Offset(n.x * px, n.y * px)
                val r = n.r * px
                val state = m?.state ?: "waiting"
                if (state == "working" && !reduce) {
                    drawCircle(fg.copy(alpha = 0.14f * (1 - pulse)), r + (3 + 6 * pulse) * px, center)
                }
                val coord = m?.isCoordinator == true
                val (fill, ink) = when {
                    n.name == Swarm.YOU -> primary to primaryFg
                    coord -> fg to bg
                    m?.done == true -> mutedBg to muted
                    else -> nodeBg to fg
                }
                drawCircle(fill, r, center)
                val ring = if (n.name == Swarm.YOU) primary else stateColors[state] ?: muted
                drawCircle(ring, r, center, style = Stroke(1.5f * px))
                val initial = measurer.measure(
                    Swarm.initial(n.name),
                    TextStyle(fontSize = (n.r * 0.82f).sp, fontWeight = FontWeight.SemiBold, color = ink),
                )
                drawText(initial, topLeft = Offset(center.x - initial.size.width / 2f, center.y - initial.size.height / 2f))
                // The name under it, on a plate so edges don't run through it.
                val label = measurer.measure(if (n.name == Swarm.YOU) SwarmL.you else n.name, labelStyle)
                val lx = center.x - label.size.width / 2f
                val ly = center.y + r + 4 * px
                drawRoundRect(bg.copy(alpha = 0.85f), Offset(lx - 4 * px, ly - 1 * px), Size(label.size.width + 8 * px, label.size.height + 2 * px), CornerRadius(4 * px))
                drawText(label, topLeft = Offset(lx, ly))
                if (m?.done == true) {
                    val cc = Offset(center.x + r * 0.72f, center.y - r * 0.72f)
                    drawCircle(fg, 6.5f * px, cc)
                    val check = Path().apply {
                        moveTo(cc.x - 3f * px, cc.y)
                        lineTo(cc.x - 0.8f * px, cc.y + 2.2f * px)
                        lineTo(cc.x + 3f * px, cc.y - 2.2f * px)
                    }
                    drawPath(check, bg, style = Stroke(1.5f * px, cap = StrokeCap.Round))
                }
            }
        }
        // The replay's caption, and its button.
        if (replaying) {
            snap.posts.getOrNull(idx.coerceAtMost(snap.posts.size - 1))?.let { p ->
                T("#${p.seq} ${p.agent}: ${p.text}", IosFont.footnote, muted, maxLines = 2,
                    modifier = Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = 20.dp, vertical = 12.dp))
            }
        }
        if (snap.posts.isNotEmpty()) {
            Box(
                Modifier.align(Alignment.TopEnd).padding(end = 16.dp, top = 4.dp)
                    .clip(CircleShape).background(mutedBg)
                    .pressable { model.replayFrom = if (replaying) 0 else System.currentTimeMillis() }
                    .padding(horizontal = 12.dp, vertical = 6.dp),
            ) {
                T(if (replaying) SwarmL.stopReplay else SwarmL.replay, sysFont(13, FontWeight.Medium), fg)
            }
        }
    }
}

private fun DrawScope.arrow(c: Curve, s: Float, color: Color) {
    val dx = c.b.x - c.c.x
    val dy = c.b.y - c.c.y
    val l = hypot(dx, dy).coerceAtLeast(0.01f)
    val ux = dx / l
    val uy = dy / l
    val tip = Offset(c.b.x + ux * s * 0.35f, c.b.y + uy * s * 0.35f)
    val back = Offset(tip.x - ux * s, tip.y - uy * s)
    val path = Path().apply {
        moveTo(tip.x, tip.y)
        lineTo(back.x - uy * s * 0.55f, back.y + ux * s * 0.55f)
        lineTo(back.x + uy * s * 0.55f, back.y - ux * s * 0.55f)
        close()
    }
    drawPath(path, color)
}
