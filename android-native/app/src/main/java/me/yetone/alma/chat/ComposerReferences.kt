// The `@[label](alma://…)` reference syntax. Port of ComposerReferences in Chat/ComposerPickers.swift.
package me.yetone.alma.chat

object ComposerReferences {
    private val spaces = Regex("""\s{2,}""")

    /** Labels may not contain the characters of the wire syntax. */
    fun sanitizeLabel(raw: String): String {
        val cleaned = raw.replace("[", "").replace("]", "").replace("(", "").replace(")", "")
            .replace("\n", " ").replace(spaces, " ").trim()
        return cleaned.ifEmpty { "reference" }.take(120)
    }

    /** A label that is not already used for a different object in the draft. */
    fun allocateLabel(base: String, uri: String, existing: List<ComposerReferenceToken>): String {
        val wanted = sanitizeLabel(base)
        if (existing.none { it.label == wanted && it.uri != uri }) return wanted
        var n = 2
        while (existing.any { it.label == "$wanted ($n)" && it.uri != uri }) n += 1
        return "$wanted ($n)"
    }

    /** The tokens whose `@label` is still in the text. */
    fun prune(tokens: List<ComposerReferenceToken>, text: String): List<ComposerReferenceToken> =
        tokens.filter { text.contains("@" + it.label) }

    /**
     * `@label` → `@[label](alma://…)` for every token, longest label first
     * so `@foo bar` is not read as `@foo` followed by ` bar`. One pass over
     * the characters, so the output is never re-scanned.
     */
    fun materialize(text: String, tokens: List<ComposerReferenceToken>): String {
        if (tokens.isEmpty() || !text.contains("@")) return text
        val sorted = tokens.sortedByDescending { it.label.length }
        val out = StringBuilder(text.length + tokens.size * 40)
        var i = 0
        while (i < text.length) {
            val c = text[i]
            if (c == '@' && (i == 0 || boundaryBefore(text[i - 1]))) {
                var matched = false
                for (token in sorted) {
                    val label = token.label
                    val end = i + 1 + label.length
                    if (end > text.length || !text.regionMatches(i + 1, label, 0, label.length)) continue
                    if (!(end == text.length || boundaryAfter(text[end]))) continue
                    out.append("@[${token.label}](${token.uri})")
                    i = end
                    matched = true
                    break
                }
                if (matched) continue
            }
            out.append(c)
            i += 1
        }
        return out.toString()
    }

    /** The reverse, for editing a sent message: `@[label](uri)` → `@label` + tokens. */
    fun unmaterialize(text: String): Pair<String, List<ComposerReferenceToken>> {
        val tokens = mutableListOf<ComposerReferenceToken>()
        val plain = MessageText.segments(text).joinToString("") { seg ->
            when (seg) {
                is MessageText.Segment.Text -> seg.text
                is MessageText.Segment.Ref -> {
                    val kind = seg.uri.drop("alma://".length).split("/").firstOrNull { it.isNotEmpty() } ?: "file"
                    if (tokens.none { it.label == seg.label && it.uri == seg.uri }) {
                        tokens.add(ComposerReferenceToken(seg.label, seg.uri, kind))
                    }
                    "@" + seg.label
                }
                is MessageText.Segment.Skill -> "<" + seg.name + ">"
            }
        }
        return plain to tokens
    }

    private fun isPunctuation(c: Char): Boolean = when (Character.getType(c).toByte()) {
        Character.CONNECTOR_PUNCTUATION, Character.DASH_PUNCTUATION, Character.START_PUNCTUATION,
        Character.END_PUNCTUATION, Character.INITIAL_QUOTE_PUNCTUATION, Character.FINAL_QUOTE_PUNCTUATION,
        Character.OTHER_PUNCTUATION -> true
        else -> false
    }

    private fun isSymbol(c: Char): Boolean = when (Character.getType(c).toByte()) {
        Character.MATH_SYMBOL, Character.CURRENCY_SYMBOL, Character.MODIFIER_SYMBOL, Character.OTHER_SYMBOL -> true
        else -> false
    }

    /** Whether the `@` at `i` starts the reference `label`, as `materialize` reads it. */
    fun labelAt(text: String, i: Int, label: String): Boolean {
        if (i > 0 && !boundaryBefore(text[i - 1])) return false
        val end = i + 1 + label.length
        return end <= text.length && text.regionMatches(i + 1, label, 0, label.length) && (end == text.length || boundaryAfter(text[end]))
    }

    private fun boundaryBefore(c: Char): Boolean =
        c.isWhitespace() || (isPunctuation(c) && c != '@' && c != '[') || c == '(' || c == '"'

    private fun boundaryAfter(c: Char): Boolean = c.isWhitespace() || isPunctuation(c) || isSymbol(c)
}
