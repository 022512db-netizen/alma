// When Alma hands coding work to a herdr chat, the reply ends with it: a
// card with the chat, its workspace and how it is doing, live. Tapped, the
// chat opens. Found in the turn's own tool output (`alma herdr new|send`
// prints `Herdr chat <started|continued>: <pane> [<agent>] in "<workspace>"`).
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import me.yetone.alma.agents.AgentGlyph
import me.yetone.alma.agents.AgentKind
import me.yetone.alma.agents.AgentRoute
import me.yetone.alma.agents.AgentStatus
import me.yetone.alma.agents.color
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.Part
import me.yetone.alma.chat.PartKind
import me.yetone.alma.design.*
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue

data class HerdrChatMade(val paneID: String, val agent: String, val workspace: String, val reused: Boolean) {
    companion object {
        private val line = Regex("""Herdr chat (started|continued): (\S+) \[([a-z]+)\] in "([^"\n]*)"""")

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
            HerdrChatMade(pane, agent, ws, reused = how == "continued")
        }.distinctBy { it.paneID }.toList()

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
    // herdr is answering and the chat isn't in it: its tab was closed.
    val gone = agents != null && agents.connected && agents.herdrOnline && pane == null && agents.snapshot.panes.isNotEmpty()
    val status = pane?.agentStatus ?: AgentStatus.Unknown
    val kindLabel = if (gone) "Herdr · Closed" else if (made.reused) "Herdr · Continued" else "Herdr · New chat"
    // What the chat is on: its latest turn once named, else its title,
    // else which agent it is.
    val headline = pane?.turnTitle?.takeIf { it.isNotEmpty() }
        ?: pane?.title?.takeIf { it.isNotEmpty() }
        ?: "${AgentKind.of(made.agent)?.title ?: made.agent} is on it"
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
                Modifier.padding(top = 7.dp, bottom = 11.dp), maxLines = 3,
            )
            Row(Modifier.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Tile("Workspace", made.workspace, detail = pane?.shortCwd)
                Tile("Status", statusText, dot = if (gone) null else status)
            }
        }
    }
}

@Composable
private fun RowScope.Tile(key: String, value: String, detail: String? = null, dot: AgentStatus? = null) {
    Column(
        Modifier.weight(1f).fillMaxHeight()
            .personalChip(RoundedCornerShape(12.dp))
            .padding(horizontal = 11.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        T(key, sysFont(12), Theme.Personal.muted, maxLines = 1)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
            if (dot != null && dot != AgentStatus.Idle && dot != AgentStatus.Unknown) {
                Box(Modifier.size(7.dp).background(dot.color, CircleShape))
            }
            T(value, sysFont(15, FontWeight.SemiBold), Theme.Personal.ink, maxLines = 1)
        }
        detail?.let { T(it, sysFont(12), Theme.Personal.muted, maxLines = 1, overflow = TextOverflow.MiddleEllipsis) }
    }
}
