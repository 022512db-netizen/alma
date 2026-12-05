// Port of Chat/DuplicateReply.swift.

package me.yetone.alma.chat

/**
 * "Alma said the same thing twice." Mirrors shared/lib/duplicateReply.ts
 * (`isNearDuplicateReply`): the phone uses it to drop a bubble of a reply
 * that only restates an earlier bubble of the same reply.
 */
object DuplicateReply {
    /** Below this many characters (normalized) a text is too short to call a repeat. */
    const val MIN_CHARS = 12
    /** Share of the later text's character bigrams already in the earlier one. */
    const val OVERLAP = 0.7

    /** Lowercased letters and digits only: whitespace, punctuation, markdown and emoji don't count. */
    fun normalize(text: String): List<Int> {
        val out = ArrayList<Int>()
        val lower = text.lowercase()
        var i = 0
        while (i < lower.length) {
            val cp = lower.codePointAt(i)
            if (Character.isLetter(cp) || Character.isDigit(cp)) out.add(cp)
            i += Character.charCount(cp)
        }
        return out
    }

    private fun bigrams(chars: List<Int>): Map<Long, Int> {
        val out = HashMap<Long, Int>()
        if (chars.size < 2) return out
        for (i in 0 until chars.size - 1) {
            val key = (chars[i].toLong() shl 32) or (chars[i + 1].toLong() and 0xffffffffL)
            out[key] = (out[key] ?: 0) + 1
        }
        return out
    }

    /** Whether [later] mostly repeats [earlier] (and adds little of its own). */
    fun isNearDuplicate(earlier: String, later: String): Boolean {
        val a = normalize(earlier)
        val b = normalize(later)
        if (a.size < MIN_CHARS || b.size < MIN_CHARS) return false
        if (a == b) return true
        val ga = bigrams(a)
        val gb = bigrams(b)
        var total = 0
        var shared = 0
        for ((g, n) in gb) {
            total += n
            shared += minOf(n, ga[g] ?: 0)
        }
        if (total <= 0 || shared.toDouble() / total < OVERLAP) return false
        return total - shared <= maxOf(20, (total * 0.3).toInt())
    }

    /** A text's paragraphs (split on blank lines), trimmed, empty ones dropped. */
    fun paragraphs(text: String): List<String> =
        text.replace("\r\n", "\n").split("\n\n").map { it.trim() }.filter { it.isNotEmpty() }
}
