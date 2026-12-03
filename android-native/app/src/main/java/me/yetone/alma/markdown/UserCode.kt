package me.yetone.alma.markdown

/**
 * Code in a message you typed. Your bubble is the words as typed, not
 * Markdown, but code reads as code there too, as on the desktop: a ```
 * fence shows its lines in the code font on a faint wash, without the fence
 * lines, and `inline code` its words without the backticks (Discord:
 * humorce). The same as iOS (UserCode.swift).
 */
object UserCode {
    data class Run(val text: String, val code: Boolean)

    /** A message's words and its ``` fences, in order: a fence is a block of its own in the bubble, as in a
     *  reply, not lines of inline code (Discord: humorce). The line break on either side of a fence goes with it. */
    sealed class Part {
        data class Text(val text: String) : Part()
        data class Fence(val code: String) : Part()
    }

    /** [text] with Windows line ends as "\n": split on '\n' alone, a CRLF fence's closing line kept its "\r"
     *  and never closed, so the fence ran to the end of the message (Discord: Taichi94). */
    fun lf(text: String): String = if ('\r' !in text) text else text.replace("\r\n", "\n").replace('\r', '\n')

    fun parts(input: String): List<Part> {
        val text = lf(input)
        if (!text.contains("```") && !text.contains("~~~")) return listOf(Part.Text(text))
        val out = ArrayList<Part>()
        val words = ArrayList<String>()
        val code = ArrayList<String>()
        var fence: String? = null
        fun flushWords() {
            if (words.isNotEmpty()) out.add(Part.Text(words.joinToString("\n")))
            words.clear()
        }
        for (line in text.split('\n')) {
            val trimmed = line.trimStart(' ')
            val marker = fence
            if (marker != null) {
                if (trimmed.startsWith(marker) && trimmed.all { it == ' ' || it == '`' || it == '~' }) {
                    out.add(Part.Fence(code.joinToString("\n")))
                    code.clear()
                    fence = null
                } else {
                    code.add(line)
                }
                continue
            }
            if (trimmed.startsWith("```") || trimmed.startsWith("~~~")) {
                flushWords()
                fence = trimmed.take(3)
                continue
            }
            words.add(line)
        }
        if (fence != null) out.add(Part.Fence(code.joinToString("\n")))
        flushWords()
        return out.filter { it !is Part.Text || it.text.isNotEmpty() }
    }

    /** [text] as plain and code runs, the fences and backticks taken out. */
    fun runs(input: String): List<Run> {
        val text = lf(input)
        if (!text.contains('`') && !text.contains("~~~")) return listOf(Run(text, false))
        val out = ArrayList<Run>()
        fun add(s: String, code: Boolean) {
            if (s.isEmpty()) return
            val last = out.lastOrNull()
            if (last != null && last.code == code) out[out.size - 1] = Run(last.text + s, code) else out.add(Run(s, code))
        }
        var fence: String? = null
        var first = true
        var lastCode = false
        for (line in text.split('\n')) {
            val trimmed = line.trimStart(' ')
            val marker = fence
            if (marker != null) {
                if (trimmed.startsWith(marker) && trimmed.all { it == ' ' || it == '`' || it == '~' }) {
                    fence = null
                    continue
                }
                if (!first) add("\n", lastCode)
                add(line, true)
                first = false
                lastCode = true
                continue
            }
            if (trimmed.startsWith("```") || trimmed.startsWith("~~~")) {
                fence = trimmed.take(3)
                continue
            }
            if (!first) add("\n", false)
            first = false
            lastCode = false
            inline(line, ::add)
        }
        return out
    }

    /** One line's `code` spans, a backtick each side, as the desktop's. */
    private fun inline(line: String, add: (String, Boolean) -> Unit) {
        var at = 0
        while (true) {
            val open = line.indexOf('`', at)
            if (open < 0) break
            val close = line.indexOf('`', open + 1)
            if (close <= open + 1) break
            add(line.substring(at, open), false)
            add(line.substring(open + 1, close), true)
            at = close + 1
        }
        add(line.substring(at), false)
    }
}
