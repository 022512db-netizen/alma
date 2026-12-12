package me.yetone.alma.markdown

/**
 * A backslash in a Windows path is a separator, not an escape: CommonMark
 * reads C:\Users\me\.config as C:\Users\me.config, the backslash before a
 * punctuation mark taken for an escape, so a path shown in a chat lost a
 * character and copied broken (yetone/alma-releases#959). Before parsing,
 * such a backslash is doubled, so it shows as written. One is in a path
 * when the run of text with no space or quote before it holds a drive
 * (C:\), a share (\\host), or a relative start (.\ ..\ ~\ %NAME%\). Code
 * spans and fences are left alone. The desktop parser does the same
 * (mygo markdown parser, winpath.go).
 */
object WinPaths {
    fun protect(text: String): String {
        if (text.indexOf('\\') < 0) return text
        var inFence = false
        var changed = false
        val out = text.split("\n").joinToString("\n") { line ->
            val t = line.trimStart(' ')
            if (t.startsWith("```") || t.startsWith("~~~")) { inFence = !inFence; return@joinToString line }
            if (inFence || line.indexOf('\\') < 0) line
            else outsideCode(line) { seg -> segment(seg).also { if (it != seg) changed = true } }
        }
        return if (changed) out else text
    }

    private fun segment(s: String): String {
        var sb: StringBuilder? = null
        var i = 0
        while (i < s.length) {
            if (s[i] != '\\' || i + 1 >= s.length) { sb?.append(s[i]); i++; continue }
            val c = s[i + 1]
            val add = when {
                c == '\\' -> if (uncStart(s, i)) "\\\\" else null
                isPunct(c) && inPath(s, i) -> "\\"
                else -> null
            }
            if (add != null && sb == null) sb = StringBuilder(s.length + 8).append(s, 0, i)
            sb?.append(add ?: "")
            // An escaped backslash is a pair: its second half is no escape.
            val n = if (c == '\\') 2 else 1
            sb?.append(s, i, i + n)
            i += n
        }
        return sb?.toString() ?: s
    }

    private fun isPunct(c: Char) = c in "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"
    private fun isLetter(c: Char) = c in 'a'..'z' || c in 'A'..'Z'
    private fun isAlnum(c: Char) = isLetter(c) || c in '0'..'9'
    private fun stop(c: Char) = c in " \t\r\"'(<[`|>"

    private fun runStart(s: String, at: Int): Int {
        var i = at
        while (i > 0 && !stop(s[i - 1])) i--
        return i
    }

    private fun inPath(s: String, bs: Int): Boolean {
        val seg = s.substring(runStart(s, bs), bs + 1)
        for (p in 0 until seg.length - 2) {
            if (isLetter(seg[p]) && seg[p + 1] == ':' && seg[p + 2] == '\\' && (p == 0 || !isAlnum(seg[p - 1]))) return true
        }
        if (seg.length > 2 && seg.startsWith("\\\\")) return true
        if (seg.startsWith(".\\") || seg.startsWith("..\\") || seg.startsWith("~\\")) return true
        if (seg.startsWith("%")) {
            val j = seg.indexOf('%', 1)
            return j > 1 && j + 1 < seg.length && seg[j + 1] == '\\'
        }
        return false
    }

    private fun uncStart(s: String, bs: Int) =
        runStart(s, bs) == bs && bs + 2 < s.length && s[bs + 1] == '\\' && isAlnum(s[bs + 2])
}
