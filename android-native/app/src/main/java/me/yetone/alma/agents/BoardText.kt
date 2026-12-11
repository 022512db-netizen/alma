// A card's text is Markdown (X: @JonahFu: "opening a card doesn't render
// markdown"): written by hand, an issue synced in, an agent's last reply.
// The card's sheet draws it with the chat's MarkdownText, its source behind
// a pencil; a card in a column keeps to a few quiet lines with the syntax
// taken out, as iOS's rows and the Mac's tiles do.

package me.yetone.alma.agents

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import me.yetone.alma.design.Sym
import me.yetone.alma.design.Theme
import me.yetone.alma.markdown.MarkdownText

object BoardText {
    /** The rules, in order, the same as iOS's BoardText.plain and the Mac's bdPlain. */
    private val rules: List<Pair<Regex, String>> = listOf(
        Regex("""<!--[\s\S]*?-->""") to "",                       // an issue template's comments
        Regex("""(?m)^[ \t]*(```|~~~).*$""") to "",                // fence lines; the code stays
        Regex("""!\[([^\]]*)\]\([^)]*\)""") to "",                 // images
        Regex("""\[([^\]]+)\]\([^)]*\)""") to "$1",                // links: their text
        Regex("""(?i)</?(details|summary|img|br|p|div|span|sub|sup|kbd|b|i|em|strong|a|picture|source|video|hr)\b[^>]*>""") to " ",
        Regex("""(?m)^[ \t]*([-*_][ \t]*){3,}$""") to "",          // rules
        Regex("""(?m)^[ \t]*#{1,6}[ \t]+""") to "",                // headings
        Regex("""(?m)^[ \t]*(>[ \t]?)+""") to "",                  // quotes
        Regex("""(?m)^[ \t]*([-*+]|\d+[.)])[ \t]+(\[[ xX]\][ \t]+)?""") to "", // list markers, task boxes
        Regex("""\*\*([^*\n]+)\*\*""") to "$1",
        Regex("""__([^_\n]+)__""") to "$1",
        Regex("""~~([^~\n]+)~~""") to "$1",
        Regex("""\*([^*\s][^*\n]*)\*""") to "$1",
        Regex("""`+""") to "",
    )
    private val space = Regex("""\s+""")
    private val cache = java.util.concurrent.ConcurrentHashMap<String, String>()

    /** A card's Markdown as one plain line: no `**`, `#` or fences, a link its text. Cards redraw often, so it is kept. */
    fun plain(markdown: String): String {
        cache[markdown]?.let { return it }
        // A card shows a few lines; the head is enough.
        var s = markdown.take(4000)
        for ((re, rep) in rules) s = re.replace(s, rep)
        val value = s.trim().replace(space, " ")
        if (cache.size > 500) cache.clear()
        cache[markdown] = value
        return value
    }
}

/** The card's text in its sheet: drawn as the chat draws a reply, a pencil at its corner for its source. */
@Composable
internal fun BoardCardText(text: String, modifier: Modifier = Modifier, onEdit: () -> Unit) {
    Box(modifier) {
        Box(Modifier.fillMaxWidth().padding(end = 30.dp)) { MarkdownText(text.trim()) }
        Box(Modifier.align(Alignment.TopEnd).size(30.dp).clickable(onClickLabel = "Edit") { onEdit() }, contentAlignment = Alignment.TopEnd) {
            Sym("pencil", 17.dp, Theme.Text.secondary, contentDescription = "Edit")
        }
    }
}
