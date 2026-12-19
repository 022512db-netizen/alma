// When Alma hands coding work to a herdr chat, the reply ends with it: a
// card with the chat, its workspace and how it is doing, live. Tapped, the
// chat opens. Found in the turn's own tool output (`alma herdr new|send`
// prints `Herdr chat <started|continued>: <pane> [<agent>] in "<workspace>"`;
// `alma herdr card` the same with no verb, for a chat it only shows, busy or not).
// Port of Personal/PersonalHerdrCard.swift.

package me.yetone.alma.personal

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import me.yetone.alma.agents.AgentGlyph
import me.yetone.alma.agents.AgentKind
import me.yetone.alma.agents.AgentRoute
import me.yetone.alma.agents.AgentStatus
import me.yetone.alma.agents.color
import me.yetone.alma.agents.isPastePlaceholder
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.Part
import me.yetone.alma.chat.PartKind
import me.yetone.alma.design.*
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue

/** [shown]: only shown (`alma herdr card`), nothing was sent to it. */
data class HerdrChatMade(val paneID: String, val agent: String, val workspace: String, val reused: Boolean, val shown: Boolean = false) {
    companion object {
        private val line = Regex("""Herdr chat(?: (started|continued))?: (\S+) \[([a-z]+)\] in "([^"\n]*)"""")

        /** Every chat the turn handed work to, in order, each once. */
        fun find(parts: List<Part>): List<HerdrChatMade> {
            val out = mutableListOf<HerdrChatMade>()
            for (p in parts) {
                if (p.kind != PartKind.Tool) continue
                for (made in parse(text(p.output))) if (out.none { it.paneID == made.paneID }) out.add(made)
            }
            return out
        }

        private val ansi = Regex("\u001B\\[[0-9;?]*[ -/]*[@-~]")

        /** The line is printed first and last (so a `| tail` keeps it); anything may lead it (`✅ `), colour codes are dropped. Each chat once. */
        fun parse(s: String): List<HerdrChatMade> = line.findAll(s.replace(ansi, "")).map {
            val (how, pane, agent, ws) = it.destructured
            HerdrChatMade(pane, agent, ws, reused = how != "started", shown = how.isEmpty())
        }.distinctBy { it.paneID }.toList()

        /**
         * The folder the chat works in, by name, when the workspace's own name
         * doesn't already say it. The name is what tells a project apart; the
         * path above it (`~/workspace/projects/`) is the same on every card.
         */
        private val homeDirRe = Regex("/(Users|home)/[^/]+")

        fun folder(cwd: String?, workspace: String): String? {
            var c = cwd?.takeIf { it.isNotEmpty() } ?: return null
            while (c.length > 1 && c.endsWith("/")) c = c.dropLast(1)
            val home = c == "~" || homeDirRe.matches(c)
            val name = if (c == "/") "/" else if (home) "~" else c.substringAfterLast('/')
            return if (name.equals(workspace, ignoreCase = true)) null else name
        }

        /** A tool part's output as plain text (also read for dispatched runs). */
        fun text(v: JsonValue): String = when (v) {
            is JsonValue.Str -> v.value
            is JsonValue.Arr -> v.value.joinToString("\n") { text(it) }
            is JsonValue.Obj -> v.value.values.joinToString("\n") { text(it) }
            else -> ""
        }
    }
}

@Composable
fun PersonalHerdrCard(made: HerdrChatMade) {
    val app = LocalApp.current ?: return
    val agents = app.agents
    val pane = agents?.snapshot?.pane(made.paneID)
    // herdr is answering and the chat isn't in it: its tab was closed, even
    // when it was herdr's last (AgentsModel.chatGone).
    val gone = agents?.chatGone(made.paneID) == true
    val status = pane?.agentStatus ?: AgentStatus.Unknown
    val kindLabel = if (gone) "Herdr · Closed" else if (made.shown) "Herdr · Chat" else if (made.reused) "Herdr · Continued" else "Herdr · New chat"
    // What the chat is on: the name its tab was given (`alma herdr new
    // --title`, as on the Mac), else the pane's, else its latest turn once
    // named, else its title, else which agent it is ("… is on it" only while
    // it works: a pane with no title of its own otherwise said so long after
    // it had finished). A paste placeholder is never a name.
    val who = AgentKind.of(made.agent)?.title ?: made.agent
    val tabName = pane?.let { agents?.snapshot?.tab(it.tabID) }?.takeIf { it.isNamed }?.label?.trim()
    val headline = tabName?.takeUnless { isPastePlaceholder(it) }
        ?: pane?.label?.takeIf { it.isNotEmpty() && !isPastePlaceholder(it) }
        ?: pane?.turnTitle?.takeIf { it.isNotEmpty() }
        ?: pane?.title?.takeIf { it.isNotEmpty() }
        ?: if ((pane == null && !gone) || status == AgentStatus.Working) "$who is on it" else who
    val statusText = if (gone) "Closed" else status.label

    fun open() {
        Haptics.impact(Haptics.Impact.Light)
        app.open(AgentRoute.pane(made.paneID), push = true)
    }

    Box(Modifier.fillMaxWidth().padding(end = 40.dp)) {
        Column(
            Modifier.fillMaxWidth()
                .alpha(if (gone) 0.6f else 1f)
                .personalGlass(RoundedCornerShape(20.dp), GlassWeight.Regular, shadow = false)
                .pressable(enabled = !gone) { open() }
                .clearAndSetSemantics {
                    contentDescription = "$kindLabel. $headline. Workspace, ${made.workspace}. Status, $statusText."
                    if (!gone) onClick("Opens the chat in herdr") { open(); true }
                }
                .padding(13.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                // The ink disc flips to near-white in dark mode, so the mark
                // takes the paired on-primary ink, not a fixed white.
                Box(Modifier.size(20.dp).background(Theme.Personal.primary, CircleShape), contentAlignment = Alignment.Center) {
                    AgentGlyph(pane?.agent ?: made.agent, Theme.Personal.onPrimary, 11.dp)
                }
                T(kindLabel, sysFont(13), Theme.Personal.muted, Modifier.weight(1f), maxLines = 1)
                if (!gone) Sym("chevron.right", 12.dp, Theme.Personal.muted)
            }
            T(
                headline, sysFont(16, FontWeight.SemiBold).copy(fontSize = 16.5.sp), Theme.Personal.ink,
                Modifier.padding(top = 7.dp, bottom = 11.dp), maxLines = 2,
            )
            TileRow {
                Tile("Workspace", made.workspace, detail = HerdrChatMade.folder(pane?.cwd, made.workspace))
                Tile("Status", statusText, dot = if (gone) null else status)
            }
        }
    }
}

/**
 * Two equal columns while each tile reads whole in half the row; stacked
 * when a long name would otherwise break or be cut.
 */
@Composable
private fun TileRow(content: @Composable () -> Unit) {
    Layout(content) { measurables, constraints ->
        val gap = 8.dp.roundToPx()
        val width = constraints.maxWidth
        val n = measurables.size.coerceAtLeast(1)
        val col = (width - gap * (n - 1)) / n
        if (measurables.all { it.maxIntrinsicWidth(Constraints.Infinity) <= col }) {
            val h = measurables.maxOf { it.maxIntrinsicHeight(col) }
            val placeables = measurables.map { it.measure(Constraints.fixed(col, h)) }
            layout(width, h) { placeables.forEachIndexed { i, p -> p.place(i * (col + gap), 0) } }
        } else {
            val placeables = measurables.map { it.measure(Constraints.fixed(width, it.maxIntrinsicHeight(width))) }
            layout(width, placeables.sumOf { it.height } + gap * (placeables.size - 1)) {
                var y = 0
                placeables.forEach { it.place(0, y); y += it.height + gap }
            }
        }
    }
}

@Composable
private fun Tile(key: String, value: String, detail: String? = null, dot: AgentStatus? = null) {
    Column(
        Modifier
            .personalChip(RoundedCornerShape(12.dp))
            .padding(horizontal = 11.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        T(key, sysFont(12), Theme.Personal.muted, maxLines = 1)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
            if (dot != null && dot != AgentStatus.Idle && dot != AgentStatus.Unknown) {
                Box(Modifier.size(7.dp).background(dot.color, CircleShape))
            }
            T(value, sysFont(15, FontWeight.SemiBold), Theme.Personal.ink, maxLines = 2)
        }
        detail?.let {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                Sym("folder", 10.dp, Theme.Personal.muted, Modifier.padding(top = 1.dp))
                T(it, sysFont(12), Theme.Personal.muted, maxLines = 2)
            }
        }
    }
}
