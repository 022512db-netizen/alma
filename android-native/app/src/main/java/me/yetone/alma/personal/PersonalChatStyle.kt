// The personal conversation reads like a messenger, not a work log:
// Alma's words sit in left bubbles and the reader's in right ones, a
// centered time marks where the day picks up again, and the work behind
// a reply (thinking, tool calls) folds into one quiet line that opens on
// tap. While she is still working, that line is a live pill with a clock.
// Port of Personal/PersonalChatStyle.swift.

package me.yetone.alma.personal

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import me.yetone.alma.chat.ChatMessage
import me.yetone.alma.chat.MessageRole
import me.yetone.alma.chat.Part
import me.yetone.alma.chat.PartKind
import me.yetone.alma.chat.ToolRowLabel
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.pressable
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.time.format.TextStyle
import java.time.temporal.ChronoUnit
import java.util.Locale

/** Set by the personal home: the conversation draws in the messenger look. */
val LocalPersonalChat = staticCompositionLocalOf { false }

/** "Today 07:30" between turns that are far apart. */
object PersonalStamp {
    /** A stamp opens the conversation and any turn after a quiet half hour. */
    fun stamped(messages: List<ChatMessage>): Set<String> {
        val out = HashSet<String>()
        var last: Instant? = null
        for (m in messages) {
            if (m.role == MessageRole.System || m.metadata.isCompactionSummary) continue
            val prev = last
            if (prev == null || m.createdAt.epochSecond - prev.epochSecond > 30 * 60) out.add(m.id)
            last = m.createdAt
        }
        return out
    }

    fun label(date: Instant, now: Instant = Instant.now()): String {
        val zone = ZoneId.systemDefault()
        val at = date.atZone(zone)
        val day = at.toLocalDate()
        val today = LocalDate.now(zone)
        val time = at.format(DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT))
        if (day == today) return "Today $time"
        if (day == today.minusDays(1)) return "Yesterday $time"
        if (ChronoUnit.DAYS.between(date, now) < 7) {
            return at.dayOfWeek.getDisplayName(TextStyle.FULL, Locale.getDefault()) + " " + time
        }
        return at.format(DateTimeFormatter.ofPattern("MMM d", Locale.getDefault())) + " " + time
    }
}

@Composable
fun PersonalStampView(date: Instant) {
    T(
        PersonalStamp.label(date),
        IosFont.caption.copy(fontWeight = FontWeight.Medium),
        Theme.Personal.mutedOnPage,
        Modifier.fillMaxWidth().padding(top = 4.dp).semantics { heading() },
        align = TextAlign.Center,
    )
}

/**
 * Alma's bubble: the regular glass, flat on the page. `fill` stretches it
 * to the column, so a card under it (a routine she just made) lines up
 * with it edge to edge.
 */
@Composable
fun PersonalBubble(fill: Boolean = false, content: @Composable () -> Unit) {
    Box(Modifier.fillMaxWidth().padding(end = 40.dp), contentAlignment = Alignment.CenterStart) {
        Box(
            (if (fill) Modifier.fillMaxWidth() else Modifier.wrapContentWidth(Alignment.Start))
                .personalGlass(RoundedCornerShape(20.dp), GlassWeight.Regular, shadow = false)
                .padding(horizontal = 15.dp, vertical = 10.dp),
        ) {
            CompositionLocalProvider(LocalContentColor provides Theme.Personal.ink) { content() }
        }
    }
}

/**
 * The work behind a reply, folded into one line: what she did, how many
 * steps. While a step is still running it is a pill with a spinner and the
 * time since the turn began; tapped, the full thinking and tool rows open.
 */
@Composable
fun PersonalWorkRow(parts: List<Part>, running: Boolean, since: Instant, detail: @Composable () -> Unit) {
    var expanded by rememberSaveable { mutableStateOf(DevFlags.expandAll) }
    val tools = parts.filter { it.kind == PartKind.Tool }
    val current = (tools.lastOrNull { it.state?.startsWith("input") == true } ?: tools.lastOrNull())
        ?.let { phrase(ToolRowLabel.from(it)) } ?: "Thinking"
    val summary = tools.firstOrNull()?.let { first ->
        val head = phrase(ToolRowLabel.from(first))
        val more = tools.size - 1
        if (more > 0) "$head and $more more" else head
    } ?: "Thought it over"

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Box(Modifier.padding(end = 40.dp)) {
            Row(
                Modifier.height(32.dp)
                    .personalGlass(CircleShape, GlassWeight.Light, shadow = false)
                    .pressable {
                        Haptics.selection()
                        expanded = !expanded
                    }
                    .padding(horizontal = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                val style = IosFont.subheadline
                if (running) {
                    Spinner(12.dp, Theme.Personal.muted)
                    // A TimelineView(.periodic(by: 1)): the clock ticks once a second.
                    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
                    LaunchedEffect(since) {
                        while (true) {
                            now = System.currentTimeMillis()
                            delay(1000 - now % 1000)
                        }
                    }
                    T(
                        "$current · ${clock((now - since.toEpochMilli()) / 1000)}",
                        style.copy(fontFeatureSettings = "tnum"), Theme.Personal.muted, maxLines = 1,
                    )
                } else {
                    T(summary, style, Theme.Personal.muted, maxLines = 1)
                    Sym("chevron.right", 11.dp, Theme.Personal.muted, Modifier.rotate(if (expanded) 90f else 0f))
                }
            }
        }
        AnimatedVisibility(expanded, enter = fadeIn(), exit = fadeOut()) {
            detail()
        }
    }
}

/**
 * "Check calendar", not "Ran Check calendar": a described command reads as
 * its description; a raw command or path only as its verb.
 */
private fun phrase(l: ToolRowLabel): String {
    if (l.`object`.isEmpty() || l.mono) return l.verb
    return if (l.verb == "Ran") l.`object` else "${l.verb} ${l.`object`}"
}

private fun clock(s: Long): String {
    val t = maxOf(0L, s)
    return if (t >= 3600) String.format(Locale.ROOT, "%d:%02d:%02d", t / 3600, t / 60 % 60, t % 60)
    else String.format(Locale.ROOT, "%d:%02d", t / 60, t % 60)
}
