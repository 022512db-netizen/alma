// Scheduled send: a message the chat sends by itself at a chosen time
// (electron/scheduledSend.ts), as the Mac composer's "Schedule a send…" and
// iOS's ScheduledSend.swift. The server holds and fires it, so it goes out
// with the phone asleep; the chat reads it from `metadata.scheduledSend`,
// which `thread_updated` brings to every device (Discord: xiaoyumuxi).

package me.yetone.alma.chat

import android.app.DatePickerDialog
import android.app.TimePickerDialog
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.IosSheet
import me.yetone.alma.design.NavBar
import me.yetone.alma.design.NavTextButton
import me.yetone.alma.design.NavTitle
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Sys
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.floatingChrome
import me.yetone.alma.design.iosBottomSafeArea
import me.yetone.alma.design.pressable
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.L10n
import java.time.Instant
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

data class ScheduledSend(val text: String, val at: Instant) {
    companion object {
        const val MAX_DAYS = 30L

        /** "15:00", or "Dec 15, 15:00" when not today. */
        fun whenText(at: Instant): String {
            val t = LocalDateTime.ofInstant(at, ZoneId.systemDefault())
            val time = t.format(DateTimeFormatter.ofLocalizedTime(FormatStyle.SHORT))
            if (t.toLocalDate() == LocalDate.now()) return time
            return t.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM)) + " " + time
        }

        /** The thread's `raw` with `metadata.scheduledSend` set, or cleared (null). */
        fun patched(raw: JsonValue, send: ScheduledSend?): JsonValue {
            val top = raw.obj ?: emptyMap()
            val meta = top["metadata"]?.obj ?: emptyMap()
            val value = send?.let {
                JsonValue.of("text" to it.text, "at" to it.at.toEpochMilli().toDouble(), "createdAt" to System.currentTimeMillis().toDouble())
            } ?: JsonValue.Null
            return JsonValue.Obj(top + ("metadata" to JsonValue.Obj(meta + ("scheduledSend" to value))))
        }
    }
}

val ChatThread.scheduledSend: ScheduledSend?
    get() {
        val s = raw["metadata"]?.get("scheduledSend") ?: return null
        val text = s["text"]?.string?.takeIf { it.isNotBlank() } ?: return null
        val at = s["at"]?.double ?: return null
        return ScheduledSend(text, Instant.ofEpochMilli(at.toLong()))
    }

private val presets = listOf("30 min" to 30L, "1 hour" to 60L, "3 hours" to 180L, "5 hours" to 300L)

/** Text and time for the chat's send: what is set already, else "Continue"
 *  an hour from now — the case it is for is a usage limit that resets at 3pm.
 *  [initialText]: words to start from instead (a herdr chat's composer). */
@Composable
fun ScheduledSendSheet(
    current: ScheduledSend?,
    onDismiss: () -> Unit,
    schedule: suspend (String, Instant) -> Boolean,
    cancel: () -> Unit,
    initialText: String? = null,
) {
    IosSheet(onDismiss, background = Theme.Surface.grouped, medium = true) {
        var text by remember { mutableStateOf(initialText ?: current?.text ?: L10n.tr("Continue")) }
        var at by remember { mutableStateOf(current?.at ?: Instant.now().plusSeconds(3600)) }
        var busy by remember { mutableStateOf(false) }
        val scope = rememberCoroutineScope()
        val context = LocalContext.current
        val trimmed = text.trim()
        NavBar(
            title = { NavTitle("Schedule a Send") },
            leading = { NavTextButton("Cancel") { onDismiss() } },
            trailing = {
                NavTextButton("Schedule", prominent = true, enabled = trimmed.isNotEmpty() && !busy) {
                    Haptics.selection()
                    busy = true
                    scope.launch {
                        val ok = schedule(trimmed, at)
                        busy = false
                        if (ok) onDismiss()
                    }
                }
            },
        )
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 20.dp).padding(top = 8.dp).iosBottomSafeArea().imePadding(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            val style = IosFont.body.copy(color = Theme.Text.primary)
            BasicTextField(
                text, { text = it },
                Modifier.fillMaxWidth().heightIn(min = 48.dp).clip(RoundedCornerShape(12.dp)).background(Theme.Surface.cell)
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                textStyle = style,
                cursorBrush = SolidColor(Theme.accent),
                maxLines = 5,
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                decorationBox = { inner ->
                    Box {
                        if (text.isEmpty()) T("Message", style, Sys.tertiaryLabel)
                        inner()
                    }
                },
            )
            // The time: a row that opens the platform's date and time pickers.
            Row(
                Modifier.fillMaxWidth().height(48.dp).clip(RoundedCornerShape(12.dp)).background(Theme.Surface.cell)
                    .pressable(scale = 1f) { pickTime(context, at) { at = it } }
                    .padding(horizontal = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                T("Time", IosFont.body, Theme.Text.primary, Modifier.weight(1f), maxLines = 1)
                T(ScheduledSend.whenText(at), IosFont.body.copy(fontFeatureSettings = "tnum"), Theme.accent, maxLines = 1)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                for ((title, minutes) in presets) {
                    Box(
                        Modifier.height(30.dp).clip(RoundedCornerShape(8.dp)).border(1.dp, Theme.Surface.separator, RoundedCornerShape(8.dp))
                            .pressable(scale = 0.97f) { Haptics.selection(); at = Instant.now().plusSeconds(minutes * 60) }
                            .padding(horizontal = 10.dp),
                        contentAlignment = Alignment.Center,
                    ) { T(title, IosFont.footnote.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.Medium), Theme.Text.primary, maxLines = 1) }
                }
            }
            if (current != null) {
                Box(
                    Modifier.fillMaxWidth().height(48.dp).clip(RoundedCornerShape(12.dp)).background(Theme.Surface.cell)
                        .pressable(scale = 1f) { Haptics.selection(); cancel(); onDismiss() }
                        .padding(horizontal = 14.dp),
                    contentAlignment = Alignment.CenterStart,
                ) { T("Cancel Scheduled Send", IosFont.body, Sys.red, maxLines = 1) }
            }
            Spacer(Modifier.height(12.dp))
        }
    }
}

/** A date, then a time, as the platform pickers ask; within the next 30 days. */
private fun pickTime(context: android.content.Context, initial: Instant, done: (Instant) -> Unit) {
    val zone = ZoneId.systemDefault()
    val start = LocalDateTime.ofInstant(initial, zone)
    DatePickerDialog(context, { _, y, m, d ->
        TimePickerDialog(context, { _, h, min ->
            var t = LocalDateTime.of(y, m + 1, d, h, min).atZone(zone).toInstant()
            val now = Instant.now()
            if (t.isBefore(now)) t = now.plusSeconds(60)
            val max = now.plusSeconds(ScheduledSend.MAX_DAYS * 86400)
            if (t.isAfter(max)) t = max
            done(t)
        }, start.hour, start.minute, android.text.format.DateFormat.is24HourFormat(context)).show()
    }, start.year, start.monthValue - 1, start.dayOfMonth).apply {
        val now = System.currentTimeMillis()
        datePicker.minDate = now - 1000
        datePicker.maxDate = now + ScheduledSend.MAX_DAYS * 86_400_000
    }.show()
}

/** Over the composer while a send waits: what goes out and when, Send Now
 *  and a cancel; a tap edits it. */
@Composable
fun ScheduledSendStrip(
    send: ScheduledSend,
    edit: () -> Unit,
    sendNow: () -> Unit,
    cancel: () -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier.fillMaxWidth().height(38.dp).floatingChrome(CircleShape).padding(start = 12.dp, end = 6.dp).testTag("scheduledSendStrip"),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Sym("clock", 13.dp, Theme.Text.secondary)
        androidx.compose.material3.Text(
            L10n.tr("Sends “${send.text.replace('\n', ' ')}” at ${ScheduledSend.whenText(send.at)}"),
            Modifier.weight(1f).pressable(scale = 1f) { Haptics.selection(); edit() },
            color = Theme.Text.primary,
            style = IosFont.footnote.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.Medium),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Box(Modifier.height(30.dp).pressable(scale = 0.97f) { Haptics.selection(); sendNow() }.padding(horizontal = 4.dp), contentAlignment = Alignment.Center) {
            T("Send Now", IosFont.footnote.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.SemiBold), Theme.accent, maxLines = 1)
        }
        Box(Modifier.size(28.dp).pressable(scale = 0.9f) { Haptics.selection(); cancel() }, contentAlignment = Alignment.Center) {
            Sym("xmark", 11.dp, Theme.Text.tertiary)
        }
    }
}
