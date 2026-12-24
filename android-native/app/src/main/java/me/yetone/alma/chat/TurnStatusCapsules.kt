// While a turn runs, the state of it floats just above the composer as glass
// capsules, on the same line as the scroll-to-end button: how long it has
// been working, and the subagents still out. Port of
// Chat/TurnStatusCapsules.swift.

package me.yetone.alma.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import me.yetone.alma.agents.ElapsedText
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.LocalReduceMotion
import me.yetone.alma.design.Motion
import me.yetone.alma.design.Sym
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.ThinkingOrb
import me.yetone.alma.design.floatingChrome
import me.yetone.alma.design.pressable
import me.yetone.alma.design.semibold
import me.yetone.alma.support.Haptics
import java.time.Instant
import kotlinx.coroutines.delay

/** When the running turn began: the last message you sent. */
internal fun turnStartedAt(messages: List<ChatMessage>): Instant? =
    messages.lastOrNull { it.role == MessageRole.User }?.createdAt

/** The subagents the running turn has out: its Task/Agent calls still waiting on their answer or running asynchronously. */
internal fun runningSubagentCount(messages: List<ChatMessage>, generating: Boolean): Int {
    if (!generating) return 0
    val last = messages.lastOrNull() ?: return 0
    if (last.role != MessageRole.Assistant) return 0
    return last.parts.count { SubagentCall.isSubagent(it) && SubagentCall(it).isActiveInTurn }
}

@Composable
fun TurnStatusCapsules(
    model: ThreadModel,
    openSubagents: () -> Unit,
    modifier: Modifier = Modifier,
    /// A bot is speaking in this thread and its own capsule over the
    /// composer already names it and counts its time ("<name> is thinking",
    /// 0:10): the timer capsule would say the same thing a second time, so
    /// it stays out of the way.
    showsWorking: Boolean = true,
) {
    val generating = model.isGenerating
    // Which steps there are, not the words: a reply being written leaves this alone.
    val messages = model.shape.messages
    val subagents = runningSubagentCount(messages, generating)
    // The count the capsule last showed, kept while it leaves.
    val shownCount = remember { IntArray(1) }
    if (subagents > 0) shownCount[0] = subagents
    // Reduced motion: the capsules fade, they don't grow.
    val still = LocalReduceMotion.current
    val enter = if (still) fadeIn(Motion.snappy()) else scaleIn(Motion.snappy(), 0.94f) + fadeIn(Motion.snappy())
    val exit = if (still) fadeOut(Motion.snappy()) else scaleOut(Motion.snappy(), 0.94f) + fadeOut(Motion.snappy())
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        AnimatedVisibility(generating && showsWorking, enter = enter, exit = exit) {
            Row(
                Modifier.height(36.dp).floatingChrome(CircleShape).padding(start = 11.dp, end = 13.dp)
                    .semantics(mergeDescendants = true) {},
                horizontalArrangement = Arrangement.spacedBy(7.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ThinkingOrb(14.dp)
                T("Working", IosFont.footnote.semibold, Theme.Text.primary)
                turnStartedAt(messages)?.let { ElapsedText(it, IosFont.footnote, Theme.Text.secondary) }
                LiveSpeed(model.speed)
            }
        }
        AnimatedVisibility(subagents > 0, enter = enter, exit = exit) {
            val n = shownCount[0]
            Row(
                Modifier.height(36.dp).floatingChrome(CircleShape)
                    .pressable {
                        Haptics.selection()
                        openSubagents()
                    }
                    .padding(horizontal = 13.dp)
                    .clearAndSetSemantics { contentDescription = "$n subagents running" },
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Sym("person.2", IosFont.footnote.semibold, Theme.Text.primary)
                T("$n", IosFont.footnote.semibold.copy(fontFeatureSettings = "tnum"), Theme.Text.primary)
            }
        }
    }
}

/** The running reply's tokens a second, beside the elapsed time; nothing
 *  while no text is streaming. */
@Composable
private fun LiveSpeed(speed: StreamSpeed) {
    var rate by remember(speed) { mutableStateOf<Int?>(null) }
    LaunchedEffect(speed) {
        while (true) {
            rate = speed.rate()?.let { Math.round(it).toInt() }
            delay(1_000 - (System.currentTimeMillis() % 1_000))
        }
    }
    rate?.let { T("$it tok/s", IosFont.footnote.copy(fontFeatureSettings = "tnum"), Theme.Text.secondary, maxLines = 1) }
}

/** "Branching…" over the composer while a Branch is on its way: a long
 *  conversation takes seconds to copy (1,669 messages: 13 s), and the menu
 *  that started it has closed (Discord: Taichi94). Port of
 *  BranchingCapsule in MessageRow.swift. */
@Composable
fun BranchingCapsule(model: ThreadModel, modifier: Modifier = Modifier) {
    val still = LocalReduceMotion.current
    val enter = if (still) fadeIn(Motion.snappy()) else scaleIn(Motion.snappy(), 0.95f) + fadeIn(Motion.snappy())
    val exit = if (still) fadeOut(Motion.snappy()) else scaleOut(Motion.snappy(), 0.95f) + fadeOut(Motion.snappy())
    AnimatedVisibility(model.branching, modifier, enter = enter, exit = exit) {
        Row(
            Modifier.height(36.dp).floatingChrome(CircleShape).padding(start = 11.dp, end = 13.dp)
                .semantics(mergeDescendants = true) {},
            horizontalArrangement = Arrangement.spacedBy(7.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            androidx.compose.material3.CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 2.dp, color = Theme.Text.secondary)
            T("Branching…", IosFont.footnote.semibold, Theme.Text.primary)
        }
    }
}
