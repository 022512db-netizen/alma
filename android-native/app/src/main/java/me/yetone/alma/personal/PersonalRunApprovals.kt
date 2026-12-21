// A tool call one of Alma's background runs waits on, over the personal
// chat's composer: the run works in a chat of its own, and its Allow /
// Deny used to show only in there, with nothing on the personal chat
// saying it was waiting (Discord: fan). The session's name above the card
// opens that chat. Port of Personal/PersonalRunApprovals.swift.

package me.yetone.alma.personal

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import me.yetone.alma.app.LocalApp
import me.yetone.alma.chat.ApprovalCard
import me.yetone.alma.design.*
import me.yetone.alma.networking.PendingApproval
import me.yetone.alma.support.Haptics

private val easeOut = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)

@Composable
fun PersonalRunApprovals(mainId: String, modifier: Modifier = Modifier) {
    val app = LocalApp.current ?: return
    val waiting = app.personalRunApprovals(mainId)
    var last by remember { mutableStateOf<PendingApproval?>(null) }
    waiting.firstOrNull()?.let { last = it }
    AnimatedVisibility(
        waiting.isNotEmpty(),
        enter = fadeIn(tween(200, easing = easeOut)),
        exit = fadeOut(tween(150, easing = easeOut)),
    ) {
        val a = last ?: return@AnimatedVisibility
        val tid = a.threadId
        val title = tid?.let { t -> app.personalRuns.byThread[t]?.let { app.personalRuns.runs[it]?.title } }?.takeIf { it.isNotEmpty() }
            ?: tid?.let { t -> app.threads.firstOrNull { it.id == t }?.displayTitle }?.takeIf { it.isNotEmpty() }
            ?: "Session"
        Column(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(
                Modifier.pressable(enabled = tid != null) {
                    Haptics.selection()
                    tid?.let { app.open(it, push = true) }
                }.padding(horizontal = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                T(title, IosFont.footnote, Theme.Personal.muted, Modifier.weight(1f, fill = false), maxLines = 1)
                if (waiting.size > 1) T("+${waiting.size - 1}", IosFont.footnote, Theme.Personal.muted, maxLines = 1)
                Sym("chevron.right", 8.dp, Theme.Personal.muted.copy(alpha = 0.7f))
            }
            key(a.requestId) { ApprovalCard(a) }
        }
    }
}
