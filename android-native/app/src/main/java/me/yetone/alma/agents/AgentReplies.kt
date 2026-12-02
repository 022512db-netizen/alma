// The replies a finished turn suggests, as a row of chips over the
// composer (Amp's): Claude Code's own next prompt, then what the agent
// offered to do in its last message ("我可以把…", "Want me to push it?"),
// each sent with one tap. iOS's AgentReplies.swift.

package me.yetone.alma.agents

object AgentReplies {
    /** At most this many offers from one message: a row, not a list. */
    const val LIMIT = 3

    /** The chips for a turn: the suggestion first, then the offers in `text`, without repeats. */
    fun chips(suggestion: String?, lastReply: String?): List<String> {
        val out = mutableListOf<String>()
        for (s in listOfNotNull(suggestion).map(::stripCode) + offers(lastReply ?: "")) {
            if (out.none { it.equals(s, ignoreCase = true) }) out += s
        }
        return out
    }

    /** What the agent offered to do next, as the person would ask for it. */
    fun offers(text: String): List<String> {
        val out = mutableListOf<String>()
        for (sentence in sentences(stripCode(text))) {
            val offer = offer(sentence) ?: continue
            if (offer !in out) out += offer
            if (out.size == LIMIT) break
        }
        return out
    }

    /**
     * Code says nothing about offers, and its "?" ends no sentence. A chip is
     * plain text, sent as typed: an offer's **bold**, ~~strike~~ and [links](…)
     * are their words alone.
     */
    private fun stripCode(text: String): String =
        text.replace(Regex("```[\\s\\S]*?```"), "\n").replace(Regex("`([^`\n]*)`")) { it.groupValues[1] }
            .replace(Regex("\\[([^\\]\n]*)\\]\\([^)\n]*\\)")) { it.groupValues[1] }
            .replace(Regex("\\*\\*(.+?)\\*\\*|__(.+?)__|~~(.+?)~~")) { m -> m.groupValues.drop(1).first { it.isNotEmpty() } }
            .replace(Regex("(^|[^\\w*])\\*([^\\s*][^*\n]*?)\\*")) { it.groupValues[1] + it.groupValues[2] }

    private fun sentences(text: String): List<String> {
        val out = mutableListOf<String>()
        val cur = StringBuilder()
        for (ch in text) {
            when {
                ch == '\n' || ch == '。' || ch == '！' || ch == '？' || ch == '?' || ch == '!' -> {
                    if (ch == '？' || ch == '?') cur.append('?')
                    out += cur.toString(); cur.clear()
                }
                // "0.4.1444" stays one word; ". " ends an English sentence.
                ch == '.' && (cur.isEmpty() || !cur.last().isDigit()) -> { out += cur.toString(); cur.clear() }
                else -> cur.append(ch)
            }
        }
        out += cur.toString()
        return out.map { it.trim().replace(Regex("^[-*•>\\s]+|^\\d+[.)、]\\s*"), "") }.filter { it.isNotEmpty() }
    }

    /** Chinese openers, longest first: what follows is the offer. */
    private val zhTriggers = listOf("需要的话我可以", "如果需要我可以", "我也可以", "我还可以", "我可以再", "要不要我", "需要我", "我可以", "要我", "要不要")
    /** English openers, matched case-insensitively at a word's start. */
    private val enTriggers = listOf(
        "would you like me to ", "do you want me to ", "let me know if you'd like me to ", "let me know if you want me to ",
        "if you'd like, i can ", "if you want, i can ", "if you like, i can ", "want me to ", "should i ", "shall i ",
        "i can also ", "i could also ", "i can ", "i could ",
    )

    private fun offer(sentence: String): String? {
        // The text after the opener reads alone: "如果你觉得不齐，我可以把…" offers "把…".
        val zh = zhTriggers.firstNotNullOfOrNull { t -> sentence.indexOf(t).takeIf { it >= 0 }?.let { it + t.length } }
        if (zh != null) {
            var rest = sentence.substring(zh)
            for (lead in listOf("再帮你", "帮你", "顺手", "顺便", "再", "直接", "接着", "继续")) {
                if (rest.startsWith(lead) && rest.length > lead.length + 3) { rest = rest.substring(lead.length); break }
            }
            // "我可以确认…" reports, it doesn't offer.
            if (listOf("确认", "肯定", "保证", "看到", "告诉你", "理解", "说").any { rest.startsWith(it) }) return null
            rest = rest.replace(Regex("(吗|呢|吧|嘛)?\\??$"), "")
                .replace(Regex("[，,]\\s*(你看|你觉得|要不要|如何|怎么样|可以吗|好吗).*$"), "")
            return tidy(rest, zh = true)
        }
        val lower = sentence.lowercase()
        for (t in enTriggers) {
            val start = lower.indexOf(t)
            if (start < 0) continue
            if (start > 0 && lower[start - 1] !in " ,(") continue
            var rest = sentence.substring(start + t.length)
            if (listOf("confirm", "see ", "tell ", "say ", "understand").any { rest.lowercase().startsWith(it) }) return null
            rest = rest.replace(Regex("\\s*\\??$"), "")
                .replace(Regex("(?i)\\s+(if you (like|want|'d like)|too|as well|next|for you|instead)\\s*$"), "")
                .replace(Regex("(?i)\\s*[,—–-]\\s*(just )?let me know.*$"), "")
            return tidy(rest, zh = false)
        }
        return null
    }

    private fun tidy(s: String, zh: Boolean): String? {
        var t = s.trim { it.isWhitespace() || it in "，,：:；;" }
        // An offer to talk about it, not do it, isn't a reply to send.
        if (t.length < (if (zh) 2 else 4) || t.length > 120) return null
        if (!zh) t = t.replaceFirstChar { it.uppercaseChar() }
        return t
    }
}
