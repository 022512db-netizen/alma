// A bot room or a bot's DM reads like a messenger (Feishu, iMessage): plain
// bubbles either side, a name only over the first of a run, and a time where
// the conversation paused. No reasoning fold, no tool card, no step list, no
// activity bar: a room bot's work stays on the Mac.
//
// The rules — which messages draw a row, how runs group, where a time
// separator lands — are plain functions up here so they can be tested
// without a screen (BotIMChatTest).

package me.yetone.alma.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.personal.BotAuthorMeta
import me.yetone.alma.personal.BotAvatarCircle
import me.yetone.alma.support.RemoteImage

/** One message of the messenger stream. */
data class BotIMRow(
    val message: ChatMessage,
    /** The words the bubble shows: text parts only, tool chatter stripped. */
    val text: String,
    /** The pictures and files the bubble carries. */
    val files: List<Part>,
    /** The reader's own message: right-aligned, accent fill, no avatar. */
    val self: Boolean,
    /** The bot that wrote it, for the avatar and the name row. */
    val author: BotAuthorMeta?,
    /** The first of its run: it carries the avatar and the name. */
    val head: Boolean,
    /** The last of its run: its bubble keeps the tightened corner. */
    val tail: Boolean,
    /** Room above this row, in dp: 4 inside a run, 16 between runs. */
    val gap: Int,
    /** "15:49" over the row where the conversation paused, else null. */
    val stamp: String?,
)

object BotIMChat {
    /** Same sender, no pause: one run. */
    const val RUN_GAP_SECONDS = 120L
    /** A pause longer than this earns a time separator. */
    const val STAMP_GAP_SECONDS = 300L

    /** A gap inside a run of one sender's messages. */
    const val GAP_IN_RUN = 4
    /** A gap between runs — a new speaker, or a pause. */
    const val GAP_BETWEEN = 16

    private val stampFormat = DateTimeFormatter.ofPattern("HH:mm")

    /**
     * A bot's reply that carries Markdown (bold, a table, a list, a code
     * span, an HTML tag such as a stray `</p>`) draws through the chat's
     * Markdown renderer, as in Alma's normal chat; plain words keep the
     * light bubble text with its @mention chips. Same cue as desktop's
     * botIMMarkdownRe and iOS's BotIMLayout.readsAsMarkdown
     * (X: @MindfulReturn).
     */
    fun readsAsMarkdown(text: String): Boolean = markdownCue.containsMatchIn(text)

    private val markdownCue = Regex(
        """^\s*\|.*\|\s*$|`|\]\(|\*\*|__|~~|</?[A-Za-z][A-Za-z0-9-]*(?:\s[^<>]*)?/?>|^\s{0,3}(?:#{1,6}\s|[-*+]\s|\d+[.)]\s|>)""",
        RegexOption.MULTILINE,
    )

    /**
     * One row per message (null where the message draws nothing: a reply
     * that is only tool calls, a step start, a machine notice), so the list
     * keeps its message-for-item indexing.
     */
    fun rows(messages: List<ChatMessage>, zone: ZoneId = ZoneId.systemDefault()): List<BotIMRow?> {
        val out = ArrayList<BotIMRow?>(messages.size)
        // The last message that drew a row: a tool-only reply between two of
        // a bot's messages leaves them one run.
        var prev: ChatMessage? = null
        var prevKey = ""
        for (m in messages) {
            val text = visibleText(m)
            val files = files(m)
            if (m.role == MessageRole.System || (text.isEmpty() && files.isEmpty())) {
                out.add(null)
                continue
            }
            val key = senderKey(m)
            val before = prev
            val gapSeconds = if (before == null) Long.MAX_VALUE else Duration.between(before.createdAt, m.createdAt).seconds
            val stamp = if (before == null || gapSeconds > STAMP_GAP_SECONDS || dayChanged(before.createdAt, m.createdAt, zone)) {
                stampLabel(m.createdAt, zone)
            } else {
                null
            }
            val same = before != null && stamp == null && key == prevKey && gapSeconds <= RUN_GAP_SECONDS
            out.add(
                BotIMRow(
                    message = m,
                    text = text,
                    files = files,
                    self = m.role == MessageRole.User,
                    author = if (m.role == MessageRole.Assistant) BotAuthorMeta.from(m.metadata.raw["botAuthor"]) else null,
                    head = !same,
                    tail = true,
                    gap = if (same) GAP_IN_RUN else GAP_BETWEEN,
                    stamp = stamp,
                )
            )
            prev = m
            prevKey = key
        }
        // The tightened corner lands once, on a run's last bubble.
        var nextHead = true
        for (i in out.indices.reversed()) {
            val row = out[i] ?: continue
            out[i] = row.copy(tail = nextHead)
            nextHead = row.head
        }
        return out
    }

    /** The words a bubble shows: text parts (and a completion's answer), with
     *  the model's tool-placeholder lines taken out. */
    fun visibleText(m: ChatMessage): String =
        m.parts
            .mapNotNull { p ->
                when {
                    p.kind == PartKind.Text -> p.text
                    p.isCompletion -> p.completionResult
                    else -> null
                }
            }
            .joinToString("\n\n")
            .let { MessageText.stripToolPlaceholderLines(it) }
            .trim()

    /** The pictures and files a bubble carries, in the order sent. */
    fun files(m: ChatMessage): List<Part> = m.parts.filter { it.kind == PartKind.File }

    /** Who wrote it, for the grouping rules: the two sides of the room, and
     *  one key per bot. */
    fun senderKey(m: ChatMessage): String {
        if (m.role == MessageRole.User) return "self"
        if (m.role == MessageRole.System) return "system"
        val author = BotAuthorMeta.from(m.metadata.raw["botAuthor"])
        return if (author != null) "bot:" + author.botId else "assistant"
    }

    /** "15:49", the separator's one line. */
    fun stampLabel(at: Instant, zone: ZoneId): String = stampFormat.format(at.atZone(zone))

    private fun dayChanged(a: Instant, b: Instant, zone: ZoneId): Boolean =
        a.atZone(zone).toLocalDate() != b.atZone(zone).toLocalDate()
}

// MARK: - The stream

/** One message of a bot room (`group`: others carry an avatar and a name) or
 *  of a bot's DM (no avatar, no name, the tail corner on the other side). */
@Composable
fun BotIMRowView(row: BotIMRow, group: Boolean) {
    Column(Modifier.fillMaxWidth().padding(top = row.gap.dp)) {
        row.stamp?.let { stamp ->
            Box(Modifier.fillMaxWidth().padding(bottom = 12.dp), contentAlignment = Alignment.Center) {
                T(stamp, IosFont.caption2, Theme.Text.tertiary, maxLines = 1)
            }
        }
        BoxWithConstraints(Modifier.fillMaxWidth().padding(horizontal = Theme.Spacing.gutter)) {
            val bubbleMax = maxWidth * 0.72f
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = if (row.self) Arrangement.End else Arrangement.Start,
                verticalAlignment = Alignment.Top,
            ) {
                if (group && !row.self) {
                    val author = row.author
                    if (row.head && author != null) {
                        BotAvatarCircle(
                            avatar = author.avatar,
                            colorHex = author.color,
                            size = 24.dp,
                            seed = author.slug.ifEmpty { author.name },
                        )
                    } else {
                        // The run's later bubbles line up under the head's.
                        Spacer(Modifier.size(24.dp))
                    }
                    Spacer(Modifier.width(8.dp))
                }
                Column(
                    Modifier.widthIn(max = bubbleMax),
                    horizontalAlignment = if (row.self) Alignment.End else Alignment.Start,
                ) {
                    val author = row.author
                    if (group && !row.self && row.head && author != null) {
                        T(
                            author.name,
                            IosFont.caption,
                            Theme.Text.secondary,
                            Modifier.padding(start = 2.dp, bottom = 4.dp),
                            maxLines = 1,
                        )
                    }
                    IMBubble(row, group)
                }
            }
        }
    }
}

@Composable
private fun IMBubble(row: BotIMRow, group: Boolean) {
    val fill = if (row.self) Theme.accent else Theme.Surface.card
    val ink = if (row.self) Theme.Palette.primaryForeground else Theme.Text.primary
    // A room's others tighten the corner towards their avatar (bottom left);
    // a DM, with no avatar, tightens the other side. Once per run.
    val shape = RoundedCornerShape(
        topStart = 14.dp,
        topEnd = 14.dp,
        bottomStart = if (group && !row.self && row.tail) 4.dp else 14.dp,
        bottomEnd = if (!group && !row.self && row.tail) 4.dp else 14.dp,
    )
    Column(
        Modifier.clip(shape).background(fill).padding(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        row.files.forEach { p ->
            androidx.compose.runtime.key(p.id) {
                if ((p.mediaType ?: "").startsWith("image/")) {
                    Box(Modifier.clip(RoundedCornerShape(12.dp))) { RemoteImage(p.url ?: "") }
                } else {
                    ChatFilePart(p)
                }
            }
        }
        if (!row.self && BotIMChat.readsAsMarkdown(row.text)) {
            // The chat's renderer sets its body at 17sp; the bubble's words
            // are 14sp, so scale the type (not the layout) to match.
            val d = androidx.compose.ui.platform.LocalDensity.current
            androidx.compose.runtime.CompositionLocalProvider(
                androidx.compose.ui.platform.LocalDensity provides androidx.compose.ui.unit.Density(d.density, d.fontScale * 14f / 17f),
                androidx.compose.material3.LocalContentColor provides ink,
            ) {
                me.yetone.alma.markdown.MarkdownText(row.text)
            }
        } else if (row.text.isNotEmpty()) {
            val skills = row.message.metadata.slashSelectedSkills
            val text = imText(row.text, skills, ink, row.self)
            androidx.compose.material3.Text(
                text,
                color = ink,
                style = IosFont.footnote.copy(fontSize = 14.sp, lineHeight = 21.sp),
            )
        }
    }
}

/** The bubble's words: an @mention keeps its `@name` inline, highlighted. */
@Composable
private fun imText(text: String, skills: Set<String>, ink: Color, self: Boolean): AnnotatedString {
    val parsed = remember(text, skills) { MessageText.cached(text, skills) }
    val accent = if (self) ink else Theme.accent
    val wash = if (self) Color.Transparent else Theme.accent.copy(alpha = 0.12f)
    return remember(parsed, accent, wash) {
        buildAnnotatedString {
            for (seg in parsed.segments) {
                when (seg) {
                    is MessageText.Segment.Text -> append(seg.text)
                    is MessageText.Segment.Ref ->
                        withStyle(SpanStyle(color = accent, fontWeight = FontWeight.Medium, background = wash)) { append("@${seg.label}") }
                    is MessageText.Segment.Skill ->
                        withStyle(SpanStyle(color = accent, fontWeight = FontWeight.Medium, background = wash)) { append(seg.name) }
                }
            }
        }
    }
}
