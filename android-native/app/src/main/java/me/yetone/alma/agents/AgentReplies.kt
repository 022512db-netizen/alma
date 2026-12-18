// The replies a finished turn suggests, as a row of chips over the
// composer: Claude Code's own next prompt, then the replies the Mac's tool
// model wrote for the turn (POST /api/herdr/replies), each sent with one
// tap. Without a tool model (or from an older Mac) they are read out of the
// agent's last message: what it offered to do ("我可以把…", "Want me to
// push it?"), as the person would ask for it. iOS's AgentReplies.swift,
// the desktop's herdr/replies.go.

package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue

object AgentReplies {
    /** At most this many offers from one message: a row, not a list. */
    const val LIMIT = 3

    /** The chips for a turn: the suggestion first, then [replies], without repeats, at most [LIMIT] in all. */
    fun chips(suggestion: String?, replies: List<String>): List<String> {
        val out = mutableListOf<String>()
        for (raw in listOfNotNull(suggestion).map(::stripCode) + replies) {
            val s = raw.trim()
            if (s.isNotEmpty() && out.size < LIMIT && out.none { it.equals(s, ignoreCase = true) }) out += s
        }
        return out
    }

    /** The chips with the replies read from the agent's last message. */
    fun chips(suggestion: String?, lastReply: String?): List<String> = chips(suggestion, offers(lastReply ?: ""))

    /** The agent's last message, the user's ask before it and its id, when the chat ends on it. */
    data class Turn(val id: String, val reply: String, val ask: String)

    fun lastTurn(items: List<HerdrChatItem>): Turn? {
        val i = items.indexOfLast { it.kind == HerdrChatItem.Kind.Assistant && !it.text.isNullOrBlank() }
        if (i < 0) return null
        if (items.indexOfLast { it.kind == HerdrChatItem.Kind.User } > i) return null
        val ask = items.subList(0, i).lastOrNull { it.kind == HerdrChatItem.Kind.User && !it.queued }?.text ?: ""
        return Turn(items[i].id, items[i].text ?: "", ask)
    }

    /**
     * What the Mac answered to POST /api/herdr/replies: the replies when its
     * tool model wrote them (even none), [] when suggestions are off, null
     * when the client reads its own (no tool model, it failed).
     */
    fun answer(j: JsonValue?): List<String>? {
        if (j == null || j["error"] != null) return null
        if (j["made"]?.bool == true) {
            return j["replies"]?.array.orEmpty().mapNotNull { it.string?.trim()?.takeIf(String::isNotEmpty) }
        }
        return if (j["reason"]?.string == "off") emptyList() else null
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

    private val fenceRe = Regex("```[\\s\\S]*?```")
    private val inlineCodeRe = Regex("`([^`\n]*)`")
    private val linkRe = Regex("\\[([^\\]\n]*)\\]\\([^)\n]*\\)")
    private val strongStrikeRe = Regex("\\*\\*(.+?)\\*\\*|__(.+?)__|~~(.+?)~~")
    private val italicRe = Regex("(^|[^\\w*])\\*([^\\s*][^*\n]*?)\\*")
    private val bulletLeadRe = Regex("^[-*•>\\s]+|^\\d+[.)、]\\s*")
    private val zhLeads = listOf("再帮你", "帮你", "顺手", "顺便", "再", "直接", "接着", "继续")
    private val zhNonOffers = listOf("确认", "肯定", "保证", "看到", "看出", "想到", "推测", "判断", "说明", "告诉你", "理解", "说")
    private val zhTailParticleRe = Regex("(吗|呢|吧|嘛)?\\??$")
    private val zhTailClauseRe = Regex("[，,]\\s*(你看|你觉得|要不要|如何|怎么样|可以吗|好吗).*$")
    private val enNonOffers = listOf("confirm", "see ", "tell ", "say ", "understand", "not ", "only ", "think", "imagine", "guess", "also see")
    private val enTailQRe = Regex("\\s*\\??$")
    private val enTailSoftenerRe = Regex("(?i)\\s+(if you (like|want|'d like)|too|as well|next|for you|instead)\\s*$")
    private val enTailLetMeKnowRe = Regex("(?i)\\s*[,—–-]\\s*(just )?let me know.*$")

    /**
     * Code says nothing about offers, and its "?" ends no sentence. A chip is
     * plain text, sent as typed: an offer's **bold**, ~~strike~~ and [links](…)
     * are their words alone.
     */
    private fun stripCode(text: String): String {
        var s = text
        if ("```" in s) s = s.replace(fenceRe, "\n")
        if ('`' in s) s = s.replace(inlineCodeRe) { it.groupValues[1] }
        if ('[' in s) s = s.replace(linkRe) { it.groupValues[1] }
        if ("**" in s || "__" in s || "~~" in s) {
            s = s.replace(strongStrikeRe) { m -> m.groupValues.drop(1).first { it.isNotEmpty() } }
        }
        if ('*' in s) s = s.replace(italicRe) { it.groupValues[1] + it.groupValues[2] }
        return s
    }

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
        return out.map { it.trim().replace(bulletLeadRe, "") }.filter { it.isNotEmpty() }
    }

    /** Chinese openers, longest first: what follows is the offer. */
    private val zhTriggers = listOf("需要的话我可以", "如果需要我可以", "我也可以", "我还可以", "我可以再", "要不要我", "需要我", "我可以", "要我", "要不要")
    /** These offer only in a question: "要不要" alone is as often "要不要紧". */
    private val zhAskOnly = setOf("要不要我", "需要我", "要我", "要不要")
    /** An opener starts a clause after these too ("你愿意的话我可以…"). */
    private val zhAfter = listOf("的话", "愿意", "如果", "要是", "另外", "然后", "接下来", "下一步", "此外", "或者", "所以", "现在", "之后", "你")
    /** English openers, matched case-insensitively at a word's start. */
    private val enTriggers = listOf(
        "would you like me to ", "do you want me to ", "let me know if you'd like me to ", "let me know if you want me to ",
        "if you'd like, i can ", "if you want, i can ", "if you like, i can ", "want me to ", "should i ", "shall i ",
        "i can also ", "i could also ", "i can ", "i could ",
    )
    /** These offer only as a clause's start: "This means I can drop it" offers nothing. */
    private val enClauseOnly = setOf("i can also ", "i could also ", "i can ", "i could ")

    private fun zhClauseStart(before: String): Boolean =
        before.isEmpty() || before.last() in "，,：:；;、（( " || zhAfter.any { before.endsWith(it) }

    /** null: no Chinese opener in the sentence; "": one that offers nothing (not read as English then). */
    private fun zhOffer(sentence: String): String? {
        val asks = sentence.endsWith("?")
        for (i in sentence.indices) {
            for (t in zhTriggers) {
                if (!sentence.startsWith(t, i) || !zhClauseStart(sentence.substring(0, i))) continue
                var rest = sentence.substring(i + t.length)
                // "不需要我们手动处理" is no offer, nor is "需要我们…".
                if (rest.startsWith("们") || (t in zhAskOnly && !asks)) continue
                for (lead in zhLeads) {
                    if (rest.startsWith(lead) && rest.length > lead.length + 3) { rest = rest.substring(lead.length); break }
                }
                // "我可以确认…" reports, it doesn't offer.
                if (zhNonOffers.any { rest.startsWith(it) }) return ""
                rest = rest.replace(zhTailParticleRe, "").replace(zhTailClauseRe, "")
                return tidy(rest, zh = true) ?: ""
            }
        }
        return null
    }

    private fun offer(sentence: String): String? {
        zhOffer(sentence)?.let { return it.ifEmpty { null } }
        val lower = sentence.map { if (it == '’') '\'' else it.lowercaseChar() }.joinToString("")
        for (t in enTriggers) {
            var from = 0
            while (true) {
                val start = lower.indexOf(t, from)
                if (start < 0) break
                from = start + 1
                if (start > 0) {
                    if (t in enClauseOnly) {
                        val before = lower.substring(0, start).trimEnd()
                        if (before.isNotEmpty() && before.last() !in ",;:(—–") continue
                    } else if (lower[start - 1] !in " ,(") continue
                }
                var rest = sentence.substring(start + t.length)
                val restLower = rest.lowercase()
                if (enNonOffers.any { restLower.startsWith(it) }) return null
                rest = rest.replace(enTailQRe, "")
                    .replace(enTailSoftenerRe, "")
                    .replace(enTailLetMeKnowRe, "")
                return tidy(rest, zh = false)
            }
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
