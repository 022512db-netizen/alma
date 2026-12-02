package me.yetone.alma.markdown

import android.text.format.Formatter
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import me.yetone.alma.chat.copyToClipboard
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.IosSheet
import me.yetone.alma.design.NavBar
import me.yetone.alma.design.NavTextButton
import me.yetone.alma.design.NavTitle
import me.yetone.alma.design.Sys
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.pressable
import me.yetone.alma.support.Haptics

/**
 * A message of tens of thousands of characters. A chat row composes all of
 * its blocks at once, so entering a chat with a 13k- or 36k-character reply
 * froze the phone (Discord: Taichi94). Past [CAP] bytes a message shows its
 * head and a note with Open full text, which reads all of it in a sheet laid
 * out lazily ([MarkdownDocument]) — as iOS (LongText.swift) and the desktop.
 */
object LongText {
    /** UTF-8 bytes shown in a chat row: some 8,000 CJK characters, 24,000 Latin ones. */
    const val CAP = 24_000

    /** The head of [text] shown in its row, or null when all of it fits. It
     *  ends at a paragraph, else a line, past half the cap where it can. */
    fun head(text: String, cap: Int = CAP): String? {
        if (text.length * 3 <= cap) return null
        var bytes = 0
        var end = text.length
        var i = 0
        while (i < text.length) {
            val c = text[i]
            val w = when {
                c.code < 0x80 -> 1
                c.code < 0x800 -> 2
                Character.isHighSurrogate(c) -> 4
                Character.isLowSurrogate(c) -> 0
                else -> 3
            }
            if (bytes + w > cap) { end = i; break }
            bytes += w
            i++
        }
        if (end == text.length) return null
        if (end > 0 && Character.isHighSurrogate(text[end - 1])) end--
        val half = end / 2
        var cut = end
        val nl = text.lastIndexOf('\n', end - 1)
        if (nl >= half) {
            cut = nl
            if (nl - 1 > half && text[nl - 1] == '\n') cut = nl - 1
        }
        return text.substring(0, cut).trim('\n')
    }
}

/** The line under a message cut to its head. */
@Composable
fun LongTextNote(full: String, shown: String) {
    val context = LocalContext.current
    var open by remember { mutableStateOf(false) }
    val size = { s: String -> Formatter.formatShortFileSize(context, s.toByteArray(Charsets.UTF_8).size.toLong()) }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        T("This message is long; showing the first ${size(shown)} of ${size(full)}.", IosFont.footnote, Sys.secondaryLabel)
        T(
            "Open full text",
            IosFont.footnote.copy(fontWeight = FontWeight.Medium, textDecoration = TextDecoration.Underline),
            Theme.accent,
            Modifier.pressable { Haptics.selection(); open = true },
        )
    }
    if (open) LongTextSheet(full) { open = false }
}

/** All of a long message, composed a block at a time as it scrolls in. */
@Composable
fun LongTextSheet(text: String, onDismiss: () -> Unit) {
    val context = LocalContext.current
    IosSheet(onDismiss, background = Theme.Surface.background, page = true) {
        NavBar(
            title = { NavTitle("Full text") },
            leading = {
                NavTextButton("Copy") {
                    copyToClipboard(context, text)
                    Haptics.impact(Haptics.Impact.Light)
                }
            },
            trailing = { NavTextButton("Done") { onDismiss() } },
        )
        MarkdownDocument(text, Modifier.fillMaxWidth().weight(1f), contentPadding = PaddingValues(horizontal = 18.dp, vertical = 12.dp))
    }
}
