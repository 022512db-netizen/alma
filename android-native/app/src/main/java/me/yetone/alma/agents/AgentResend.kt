// Retry and Edit on a sent message, as Alma's own chat has them: the
// conversation goes back to before the message (Rewind, conversation only:
// the code stays as it is), and the message, as it was or as changed, goes
// to the agent again once it is back. Port of the desktop's
// herdr/resend.go.

package me.yetone.alma.agents

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Sys
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.bold
import me.yetone.alma.design.pressable
import me.yetone.alma.design.semibold
import me.yetone.alma.support.ErrorText

/** A sent message being rewritten in the composer. */
data class HerdrEdit(val messageID: String, val text: String)

/** A sent message's Edit and Retry, for its menu; null where the chat
 *  can't rewind. */
class HerdrResendActions(val edit: (HerdrEdit) -> Unit, val retry: (HerdrEdit) -> Unit)

val LocalHerdrResend = compositionLocalOf<HerdrResendActions?> { null }

/** Branching a chat into a new tab at a message; null where unsupported. */
class HerdrBranchActions(val branching: Boolean, val branch: (messageID: String, mode: String) -> Unit)

val LocalHerdrBranch = compositionLocalOf<HerdrBranchActions?> { null }

/** Maps each assistant item id to the user message that opened its turn. */
val LocalHerdrTurnUsers = compositionLocalOf<Map<String, HerdrEdit>> { emptyMap() }

object HerdrResend {
    /** How long a resend waits for a stopped agent to settle, and for the
     *  reopened one to take a message. */
    const val WAIT_MS = 15_000L
    const val STEP_MS = 500L

    /** The panes with a resend under way: one at a time each, so a second
     *  tap does nothing. Main thread only. */
    private val running = mutableSetOf<String>()

    fun begin(paneID: String): Boolean = running.add(paneID)
    fun end(paneID: String) { running.remove(paneID) }

    /** The rewind was refused while the agent still works. */
    fun busy(e: Throwable): Boolean = e is HerdrRewindError && e.code == "agent_busy"

    /** Shown when the message an edit was to replace is [gone]. */
    const val EDIT_GONE = "The message you were changing isn't in the chat any more. Send again to send this as a new message."

    /** The host no longer has the message to go back to (an earlier try went
     *  back but its answer was lost, or the agent is in another session):
     *  asking again can only fail again. */
    fun gone(e: Throwable): Boolean = e is HerdrRewindError && e.code == "message_not_found"

    /** agent.prompt's answer from an agent still starting. */
    fun notReady(e: Throwable): Boolean = e is AgentError && e.code == "agent_not_ready"

    /** A message whose bubble offers Edit and Retry: sent (not one on its
     *  way, nor one waiting behind the agent's turn). */
    fun offered(id: String, queued: Boolean): Boolean = !id.startsWith("sending-") && !queued

    /** A rewind failure, as the rewind sheet says it. */
    fun errorText(e: Throwable): String = (e as? HerdrRewindError)?.message ?: ErrorText.of(e, "Couldn't rewind.")

    /** [block], asked again every [stepMs] while it fails in a way [retry]
     *  accepts, until [waitMs] have gone. */
    suspend fun <T> retrying(
        retry: (Throwable) -> Boolean,
        waitMs: Long = WAIT_MS,
        stepMs: Long = STEP_MS,
        now: () -> Long = System::currentTimeMillis,
        sleep: suspend (Long) -> Unit = { delay(it) },
        block: suspend () -> T,
    ): T {
        val deadline = now() + waitMs
        while (true) {
            try {
                return block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Throwable) {
                if (!retry(e) || now() >= deadline) throw e
            }
            sleep(stepMs)
        }
    }
}

/** Rewinds the conversation to before [messageID]. With [stop], the agent
 *  is working: Esc stops it first (as Stop does), and the rewind is asked
 *  again while the computer still sees it working. */
suspend fun AgentsModel.rewindForResend(pane: HerdrPane, messageID: String, stop: Boolean): HerdrRewindResult {
    if (stop) {
        try { sendKeys(pane, listOf("esc")) } catch (e: CancellationException) { throw e } catch (_: Throwable) {}
    }
    return HerdrResend.retrying(HerdrResend::busy) { backend.rewind(pane.id, messageID, HerdrRewind.CONVERSATION) }
}

/** Prompt to an agent just reopened: asked again while it isn't ready to
 *  take one yet. */
suspend fun AgentsModel.promptWhenReady(paneID: String, text: String): AgentsModel.PromptReceipt =
    HerdrResend.retrying(HerdrResend::notReady) { prompt(paneID, text) }

/** "Editing" banner above the field: what is being rewritten, and a way
 *  out. As Alma's own composer has it (chat/ComposerView.kt). */
@Composable
internal fun AgentEditingStrip(text: String, cancel: () -> Unit) {
    Row(
        Modifier.padding(start = Theme.Spacing.gutter, end = Theme.Spacing.gutter, top = 6.dp)
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(Theme.Surface.code)
            .padding(start = 12.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Sym("pencil", IosFont.caption.semibold, Theme.accent)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
            T("Editing", IosFont.caption.semibold, Theme.accent)
            T(HerdrRewind.summary(text), IosFont.caption, Sys.secondaryLabel, maxLines = 1)
        }
        Box(
            Modifier.size(28.dp).pressable { cancel() }.semantics { contentDescription = "Cancel editing" },
            contentAlignment = Alignment.Center,
        ) { Sym("xmark", IosFont.caption.bold, Sys.secondaryLabel) }
    }
}
