// Ctrl held from a key strip: the phone keyboard has no Control key, so the
// strip's ⌃ arms it and the next character typed (or the next strip key)
// goes over as a Ctrl chord instead of as text.
// Port of Agents/ControlKey.swift. A Swift Character is a grapheme cluster;
// here each is a String from `graphemes`.

package me.yetone.alma.agents

object ControlKey {
    private fun isAsciiLetter(ch: String) = ch.length == 1 && ch[0].let { it in 'a'..'z' || it in 'A'..'Z' }

    /** The control byte a terminal sends for Ctrl + `ch` (xterm's table:
     *  Ctrl-B is 0x02, Ctrl-[ is ESC, Ctrl-? is DEL), or null for a
     *  character with no control form. */
    fun byte(ch: String): Int? {
        if (isAsciiLetter(ch)) return ch.lowercase()[0].code - 96
        return when (ch) {
            " ", "@", "2", "`" -> 0x00
            "[", "{", "3" -> 0x1b
            "\\", "|", "4" -> 0x1c
            "]", "}", "5" -> 0x1d
            "^", "~", "6" -> 0x1e
            "_", "/", "-", "7" -> 0x1f
            "?", "8" -> 0x7f
            else -> null
        }
    }

    /** Keys herdr's `pane.send_keys` names on its own (herdr-core keys.rs),
     *  besides letters. */
    private val herdrKeys = "0123456789`\\[],=-.';/".map { it.toString() }.toSet()

    /** Ctrl + `ch` in herdr's key spelling ("ctrl+b", "esc"), or null for a
     *  character with no control form (that one is typed as text). Upper
     *  case is the same chord as lower case. The ones with a common meaning
     *  are spelled as the key that means it (Ctrl-[ is Esc, Ctrl-? is
     *  Backspace), so a program in kitty keyboard mode gets that key and
     *  not a literal Ctrl-[. */
    fun herdrKey(ch: String): String? {
        if (isAsciiLetter(ch)) return "ctrl+" + ch.lowercase()
        return when (byte(ch)) {
            0x00 -> "ctrl+space"
            0x1b -> "esc"
            0x1c -> "ctrl+backslash"
            0x1d -> "ctrl+]"
            0x1e -> "ctrl+6"
            0x1f -> "ctrl+/"
            0x7f -> "backspace"
            else -> if (ch in herdrKeys) "ctrl+$ch" else null
        }
    }

    /** A strip key name with Ctrl added ("left" → "ctrl+left"); one that
     *  already holds Ctrl ("ctrl+c") stays as it is. */
    fun adding(key: String): String {
        val mods = key.lowercase().split("+").dropLast(1)
        return if ("ctrl" in mods || "control" in mods) key else "ctrl+$key"
    }

    /** A strip key pressed while ⌃ is armed. A single character is the
     *  chord typing it would make (` is Ctrl-` = NUL, "ctrl+space"), so a
     *  strip key and the keyboard agree; any other key gains ctrl+. */
    fun withCtrl(key: String): String {
        if (graphemes(key).size == 1) herdrKey(key)?.let { return it }
        return adding(key)
    }

    /** The one character typed between `old` and `new`, if that edit was
     *  exactly one character inserted (a paste, a deletion or an
     *  autocorrect rewrite is not a keystroke to take). */
    fun typedCharacter(old: String, new: String): String? {
        val a = graphemes(old)
        val b = graphemes(new)
        if (b.size != a.size + 1) return null
        val prefix = a.zip(b).takeWhile { it.first == it.second }.size
        if (b.subList(prefix + 1, b.size) != a.subList(prefix, a.size)) return null
        return b[prefix]
    }
}
