// Under a request the computer's personal agent posted into the main
// conversation that waits for the user's OK: Approve / Decline. (The run
// it is about opens from the PersonalSessionChip above it.) The message
// says in one line what is held; the whole call opens from Details. Once
// decided, the computer rewrites the notice's metadata and the buttons
// become a one-line status.
// Port of Personal/PersonalNoticeBar.swift.

package me.yetone.alma.personal

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.*
import me.yetone.alma.support.ErrorText
import me.yetone.alma.support.Haptics

/** Posted in one piece by the personal agent, not streamed by a turn. */
val me.yetone.alma.chat.ChatMessage.isPostedWhole: Boolean
    get() = role == me.yetone.alma.chat.MessageRole.Assistant && metadata.raw["personal"] != null

object PersonalNoticeText {
    private val runLink = Regex("""\s*@\[[^\]\n]{1,200}\]\(alma://thread/[^\s()]+\)""")

    fun stripRunLink(text: String): String = runLink.replace(text, "")
}

@Composable
fun PersonalNoticeBar(notice: PersonalNotice, showsActionInitially: Boolean = false) {
    val app = LocalApp.current ?: return
    var busy by remember { mutableStateOf(false) }
    var showsAction by remember { mutableStateOf(showsActionInitially) }
    var failed by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val enabled = !busy && app.status.isOnline

    fun decide(approve: Boolean) {
        val id = notice.approvalId ?: return
        val api = app.api ?: return
        Haptics.impact(Haptics.Impact.Light)
        busy = true
        failed = null
        scope.launch {
            try { api.decidePersonal(id, approve) } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (e: Throwable) {
                failed = ErrorText.of(e, "Couldn't send your answer.")
                Haptics.notify(Haptics.Notify.Error)
            }
            busy = false
        }
    }

    @Composable
    fun Pill(title: String, primary: Boolean, action: () -> Unit) {
        Box(
            Modifier.height(34.dp).clip(CircleShape)
                .background(if (primary) Theme.Personal.primary else Theme.Surface.code)
                .pressable(enabled = enabled, onClick = action)
                .padding(horizontal = 14.dp),
            contentAlignment = Alignment.Center,
        ) {
            T(title, IosFont.subheadline.semibold, if (primary) Theme.Personal.onPrimary else Theme.Text.primary, maxLines = 1)
        }
    }

    val settled = if (notice.type == "approval" && notice.status != null && notice.status != "pending") {
        when (notice.status) {
            "approved" -> "Approved. The run is continuing."
            "denied" -> "Declined."
            else -> "This request expired."
        }
    } else null

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        notice.action?.let { action ->
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                val turn by animateFloatAsState(if (showsAction) 90f else 0f, Motion.snappy(), label = "details")
                Row(
                    Modifier
                        .semantics { stateDescription = if (showsAction) "Expanded" else "Collapsed" }
                        .pressable {
                            Haptics.impact(Haptics.Impact.Light)
                            showsAction = !showsAction
                        },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Sym("chevron.right", 10.dp, Theme.Text.secondary, Modifier.rotate(turn))
                    T("Details", IosFont.footnote, Theme.Text.secondary)
                }
                AnimatedVisibility(showsAction, enter = fadeIn(), exit = fadeOut()) {
                    SelectionContainer {
                        T(
                            action,
                            IosFont.caption.monospaced,
                            Theme.Personal.ink,
                            Modifier
                                .padding(end = 40.dp)
                                .fillMaxWidth()
                                .personalChip(RoundedCornerShape(12.dp))
                                .padding(horizontal = 11.dp, vertical = 8.dp),
                        )
                    }
                }
            }
        }
        if (notice.isPendingApproval) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Pill("Approve", true) { decide(true) }
                Pill("Decline", false) { decide(false) }
            }
        }
        settled?.let { T(it, IosFont.footnote, Theme.Text.secondary) }
        failed?.let { T(it, IosFont.footnote, Theme.Text.destructive) }
    }
}
