// The personal conversation reads like a messenger, not a work log:
// Alma's words sit in left bubbles and the reader's in right ones,
// and a centered time marks where the day picks up again. Like a person
// texting, she shows no work and no half-written words: a typing bubble
// while she's at it, then each message whole.
// Port of Personal/PersonalChatStyle.swift.

package me.yetone.alma.personal

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import me.yetone.alma.design.LocalReduceMotion
import kotlin.math.sin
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

/** She's typing: three dots in her bubble while a turn is under way. */
@Composable
fun PersonalTyping(modifier: Modifier = Modifier) {
    val reduceMotion = LocalReduceMotion.current
    var t by remember { mutableDoubleStateOf(0.0) }
    if (!reduceMotion) {
        LaunchedEffect(Unit) {
            while (true) withFrameNanos { t = it / 1e9 }
        }
    }
    Box(modifier.fillMaxWidth().clearAndSetSemantics { contentDescription = "Alma is typing" }) {
        Row(
            Modifier.height(38.dp)
                .personalGlass(RoundedCornerShape(20.dp), GlassWeight.Regular, shadow = false)
                .padding(horizontal = 15.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            for (i in 0 until 3) {
                // A wave across the dots, one cycle a little over a second.
                val phase = if (reduceMotion) 0.5f else ((sin(t * 5.2 - i * 0.9) + 1) / 2).toFloat()
                Box(
                    Modifier.size(7.dp)
                        .graphicsLayer {
                            alpha = 0.35f + 0.55f * phase
                            translationY = if (reduceMotion) 0f else -2.5f * phase * density
                        }
                        .background(Theme.Personal.muted, CircleShape),
                )
            }
        }
    }
}
