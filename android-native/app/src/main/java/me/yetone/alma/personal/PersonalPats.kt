// "你拍了拍 Alma": a double tap on her face leaves a small centered line in
// the conversation, where it happened, as a messenger does (Discord: Alex,
// "拍一拍alma后立刻在对话中用小字居中显示拍了alma，模仿微信"). The pats are
// kept per conversation on the phone and on the Mac (metadata.pats,
// POST /api/threads/:id/pat), so a pat on one device shows on the others
// ("拍了拍alma的小字提醒也要实现多端同步"; PersonalPats.swift).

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
        save(thread, (list + now).takeLast(CAP))
    }

    /** The pats the Mac keeps for the thread (epoch ms), from another device
     *  or this one, joined with this phone's: a pat within a moment of one
     *  already here is that one. */
    fun merge(thread: String, ms: List<Double>) {
        if (ms.isEmpty()) return
        val mine = dates(thread)
        val next = joined(mine, ms.map { Instant.ofEpochMilli(it.toLong()) })
        if (next != mine) save(thread, next.takeLast(CAP))
    }

    fun joined(mine: List<Instant>, theirs: List<Instant>): List<Instant> {
        val out = mine.sorted().toMutableList()
        for (d in theirs) if (out.none { kotlin.math.abs(it.toEpochMilli() - d.toEpochMilli()) < 3_000 }) out.add(d)
        return out.sorted()
    }

    private fun save(thread: String, list: List<Instant>) {
        byThread[thread] = list
        version++
        prefs.edit().putString(thread, list.joinToString(",") { it.toEpochMilli().toString() }).apply()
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
