// "你拍了拍 Alma": a double tap on her face leaves a small centered line in
// the conversation, where it happened, as a messenger does (Discord: Alex,
// "拍一拍alma后立刻在对话中用小字居中显示拍了alma，模仿微信"). The pats are
// this phone's own, kept per conversation (PersonalPats.swift).

package me.yetone.alma.personal

import android.content.Context
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import me.yetone.alma.chat.ChatMessage
import me.yetone.alma.design.IosFont
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.support.Platform
import java.time.Instant

object PersonalPats {
    /** Older ones scroll out of reach long before this many pile up. */
    private const val CAP = 40
    private val prefs by lazy { Platform.context.getSharedPreferences("personal.pats", Context.MODE_PRIVATE) }
    // A plain cache (loading it while composing writes no state), and a
    // count that a new pat bumps, so the conversation reading it redraws.
    private val byThread = HashMap<String, List<Instant>>()
    private var version by mutableIntStateOf(0)

    fun dates(thread: String): List<Instant> {
        version
        return byThread.getOrPut(thread) {
            prefs.getString(thread, null).orEmpty().split(',').mapNotNull { it.toLongOrNull()?.let(Instant::ofEpochMilli) }
        }
    }

    /** A pat on her face, now. Taps a moment apart are one pat. */
    fun add(thread: String, now: Instant = Instant.now()) {
        val list = dates(thread)
        val last = list.lastOrNull()
        if (last != null && now.toEpochMilli() - last.toEpochMilli() < 3_000) return
        val next = (list + now).takeLast(CAP)
        byThread[thread] = next
        version++
        prefs.edit().putString(thread, next.joinToString(",") { it.toEpochMilli().toString() }).apply()
    }

    class Placed(val above: Map<String, List<Instant>>, val tail: List<Instant>)

    /** Where the pats go: each above the first message after it that draws
     *  something, or after the last one. A pat from before the first message
     *  at hand belongs to a page not loaded, and is left out. */
    fun placed(messages: List<ChatMessage>, pats: List<Instant>): Placed {
        if (pats.isEmpty()) return Placed(emptyMap(), emptyList())
        val drawn = messages.filterNot { it.metadata.isCompactionSummary || it.isSilentReply || it.isHiddenRepeat || it.isBlankInPersonalChat }
        val first = drawn.firstOrNull() ?: return Placed(emptyMap(), pats)
        val above = HashMap<String, MutableList<Instant>>()
        val tail = ArrayList<Instant>()
        var i = 0
        for (p in pats.sorted()) {
            if (p < first.createdAt) continue
            while (i < drawn.size && drawn[i].createdAt <= p) i++
            if (i < drawn.size) above.getOrPut(drawn[i].id) { ArrayList() }.add(p) else tail.add(p)
        }
        return Placed(above, tail)
    }
}

/** The line itself: small and centered, like the time stamps. */
@Composable
fun PersonalPatLine() {
    T("You patted Alma", IosFont.caption, Theme.Personal.mutedOnPage, Modifier.fillMaxWidth(), align = TextAlign.Center)
}
