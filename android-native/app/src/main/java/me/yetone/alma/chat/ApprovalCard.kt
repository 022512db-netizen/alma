// A tool call waiting on the user's OK (a Bash command, say), answered from
// the phone: Deny, Always Allow, Allow. Shown under the step that asked,
// while the server still holds the request; afterwards the step's own row
// says what happened. Port of Chat/ApprovalCard.swift.

package me.yetone.alma.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.*
import me.yetone.alma.networking.PendingApproval
import me.yetone.alma.support.Haptics

@Composable
fun ApprovalCards(parts: List<Part>) {
    val app = LocalApp.current ?: return
    val ids = parts.mapNotNull { it.toolCallId }
    val a = app.pendingApproval(ids) ?: return
    ApprovalCard(a)
}

@Composable
fun ApprovalCard(request: PendingApproval) {
    val app = LocalApp.current ?: return
    val scope = rememberCoroutineScope()
    var sending by remember(request.requestId) { mutableStateOf(false) }
    fun answer(action: String) {
        if (sending) return
        sending = true
        Haptics.impact(Haptics.Impact.Light)
        scope.launch {
            app.answerApproval(request, action)
            sending = false
        }
    }
    val shape = RoundedCornerShape(16.dp)
    Column(
        Modifier.fillMaxWidth().clip(shape).background(Theme.Surface.code)
            .border(1.dp, Sys.orange.copy(alpha = 0.35f), shape)
            .padding(14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            Sym("hand.raised.fill", IosFont.subheadline, if (request.danger) Sys.red else Sys.orange)
            // The server words it in English; a known title reads in the app's language.
            T(request.title.ifEmpty { "Allow Bash Command?" }, IosFont.subheadline.semibold)
        }
        request.command?.takeIf { it.isNotEmpty() }?.let { c ->
            T(
                c, IosFont.footnote.copy(fontFamily = FontFamily.Monospace), Theme.Text.primary,
                Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp))
                    .background(Theme.Text.primary.copy(alpha = 0.05f)).padding(10.dp),
                maxLines = 6,
            )
        }
        request.description?.takeIf { it.isNotEmpty() }?.let { T(it, IosFont.footnote, Sys.secondaryLabel) }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            ApprovalButton("Deny", filled = false, enabled = !sending) { answer("deny") }
            ApprovalButton("Always Allow", filled = false, enabled = !sending) { answer("allow_always") }
            ApprovalButton("Allow", filled = true, enabled = !sending) { answer("allow_once") }
        }
        T(
            "Run every tool without asking from now on", IosFont.footnote, Sys.secondaryLabel,
            Modifier.fillMaxWidth().pressable(enabled = !sending) {
                sending = true
                Haptics.impact(Haptics.Impact.Light)
                scope.launch {
                    app.approveAllTools(request)
                    sending = false
                }
            },
            align = TextAlign.End,
        )
    }
}

@Composable
private fun RowScope.ApprovalButton(title: String, filled: Boolean, enabled: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.weight(1f).height(38.dp).clip(CircleShape)
            .background(if (filled) Theme.Text.primary else Theme.Text.primary.copy(alpha = 0.08f))
            .pressable(enabled = enabled, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        T(title, IosFont.subheadline.semibold, if (filled) Theme.Surface.background else Theme.Text.primary, maxLines = 1)
    }
}
