// What a message really contains once the machine blocks are peeled off. The composer and the server wrap
// the typed text in a few machine blocks — a quoted file range, hidden
// app-shot context, a picked UI element, injected `<system-reminder>`
// notices — and mention objects as `@[label](alma://…)`. Rendered raw
// they read as garbage; this mirrors the desktop's pipeline
// (ChatMessageCard: parseQuoteFromText, stripAppshotBlocks,
// stripElementPickBlocks, splitSystemReminders, segmentUserText).
// Port of Chat/MessageText.swift.

package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue

object MessageText {
    data class Quote(
        val filePath: String,
        val startLine: Int,
        val endLine: Int,
        val content: String,
    )

    /** A hidden block shown as a collapsible note. */
    data class Note(val id: Int, val kind: Kind, val content: String) {
        enum class Kind { Reminder, PickedElement }

        val label: String get() = if (kind == Kind.Reminder) "System note" else "Picked element"
        val symbol: String get() = if (kind == Kind.Reminder) "info.circle" else "scope"

        /** The collapsed one-liner: what was asked of a picked element, otherwise the first line. */
        val summary: String
            get() {
                val lines = content.split("\n").filter { it.isNotEmpty() || true }.map { trimWs(it) }
                if (kind == Kind.PickedElement) {
                    val ask = lines.firstOrNull { it.lowercase().startsWith("requested change:") }
                    if (ask != null) {
                        val v = trimWs(ask.drop("requested change:".length))
                        val unquoted = if (v.startsWith("\"") && v.endsWith("\"") && v.length >= 2) v.drop(1).dropLast(1) else v
                        if (unquoted.isNotEmpty()) return unquoted
                    }
                }
                return lines.firstOrNull { it.isNotEmpty() } ?: label
            }
    }

    /** An annotate-to-edit request: numbered, coloured marks on an image (or a diagram) with what to change at each. */
    data class ImageEdit(val regions: List<Region>, val note: String?, val isDiagram: Boolean) {
        data class Region(val index: Int, val colorHex: String, val label: String) {
            val id: Int get() = index
        }
    }

    /** An element picked in the preview, with what to do to it. */
    data class PickedElement(
        val id: Int,
        val label: String,
        val source: String?,
        val box: String?,
        val change: String?,
        val thumbnail: String?,
    )

    /** A run of the visible text: plain, or an inline object mention. */
    sealed class Segment {
        data class Text(val text: String) : Segment()
        data class Ref(val label: String, val uri: String) : Segment()
    }

    data class Parsed(
        var quote: Quote? = null,
        var notes: MutableList<Note> = mutableListOf(),
        var segments: List<Segment> = emptyList(),
        /** Set when the message is an annotate-to-edit request; the typed text then only restates the card and stays hidden. */
        var imageEdit: ImageEdit? = null,
        var pickedElements: List<PickedElement> = emptyList(),
    ) {
        /** The visible text with mentions flattened to `@label`. */
        val plain: String
            get() = segments.joinToString("") {
                when (it) {
                    is Segment.Text -> it.text
                    is Segment.Ref -> "@" + it.label
                }
            }
        val isEmpty: Boolean get() = quote == null && notes.isEmpty() && plain.trim().isEmpty()
    }

    private val cache = me.yetone.alma.support.Lru<String, Parsed>(400)

    /** [parse], kept across a row leaving the composition and coming back. */
    fun cached(raw: String): Parsed = cache.getOrPut(raw) { parse(raw) }

    fun parse(raw: String): Parsed {
        val out = Parsed()
        var text = raw
        takeQuote(text)?.let { (q, rest) -> out.quote = q; text = rest }
        text = extract("picked-element", text, Note.Kind.PickedElement, out.notes)
        text = strip("appshot", text)
        text = extract("system-reminder", text, Note.Kind.Reminder, out.notes)
        // Reminders that carry a machine marker become cards, not notes.
        out.notes.removeAll { note ->
            if (note.kind != Note.Kind.Reminder) return@removeAll false
            val edit = imageEdit(note.content)
            if (edit != null) { out.imageEdit = edit; return@removeAll true }
            val els = pickedElements(note.content)
            if (els != null) { out.pickedElements = out.pickedElements + els; return@removeAll true }
            false
        }
        text = collapseBlankLines(text).trim()
        out.segments = segments(text)
        return out
    }

    // MARK: Markers

    /** The JSON on a reminder's first line after `<prefix>:`, if that is what it starts with. */
    private fun marker(prefix: String, content: String): JsonValue? {
        val t = content.trimStart()
        if (!t.startsWith("$prefix:")) return null
        val line = t.drop(prefix.length + 1).substringBefore("\n")
        return JsonValue.parse(line)
    }

    fun imageEdit(content: String): ImageEdit? {
        var json: JsonValue? = marker("alma-image-edit", content)
        var diagram = false
        if (json == null) {
            json = marker("alma-mermaid-edit", content)
            diagram = json != null
        }
        val rs = json?.get("r")?.array ?: return null
        val regions = rs.mapNotNull { r ->
            val i = r["i"]?.int ?: return@mapNotNull null
            ImageEdit.Region(i, r["c"]?.string ?: "#ef4444", r["l"]?.string ?: "")
        }
        val note = json["n"]?.string?.trim()
        return ImageEdit(regions, if (note.isNullOrEmpty()) null else note, diagram)
    }

    fun pickedElements(content: String): List<PickedElement>? {
        val json = marker("alma-picked-elements", content) ?: return null
        val els = json["els"]?.array ?: return null
        return els.mapIndexed { i, e ->
            PickedElement(
                id = i,
                label = e["l"]?.string ?: e["t"]?.string ?: "element",
                source = e["src"]?.string,
                box = e["b"]?.string,
                change = e["n"]?.string?.trim(),
                thumbnail = e["sh"]?.string,
            )
        }
    }

    // MARK: Pieces

    private val fullQuote = Regex("""^<quote><file_path>([\s\S]*?)</file_path><start_line>(\d+)</start_line><end_line>(\d+)</end_line><content>([\s\S]*?)</content></quote>""")
    private val legacyQuote = Regex("""^<quote><file_path>([\s\S]*?)</file_path><content>([\s\S]*?)</content></quote>""")

    private fun takeQuote(text: String): Pair<Quote, String>? {
        fullQuote.find(text)?.takeIf { it.range.first == 0 }?.let { m ->
            val q = Quote(m.groupValues[1], m.groupValues[2].toIntOrNull() ?: 1, m.groupValues[3].toIntOrNull() ?: 1, m.groupValues[4])
            return q to text.substring(m.range.last + 1)
        }
        legacyQuote.find(text)?.takeIf { it.range.first == 0 }?.let { m ->
            val q = Quote(m.groupValues[1], 1, 1, m.groupValues[2])
            return q to text.substring(m.range.last + 1)
        }
        return null
    }

    /** Cut every `<tag …>…</tag>` block out, keeping its body as a note. */
    private fun extract(tag: String, text: String, kind: Note.Kind, notes: MutableList<Note>): String {
        if (!text.contains("<$tag")) return text
        val re = Regex("""\s*<""" + tag + """\b[^>]*>([\s\S]*?)</""" + tag + """>\s*""")
        val result = StringBuilder()
        var cursor = 0
        for (m in re.findAll(text)) {
            result.append(text, cursor, m.range.first)
            result.append("\n")
            val body = stripANSI(m.groupValues[1]).trim()
            if (body.isNotEmpty()) notes.add(Note(notes.size, kind, body))
            cursor = m.range.last + 1
        }
        result.append(text.substring(cursor))
        return result.toString()
    }

    private fun strip(tag: String, text: String): String {
        if (!text.contains("<$tag")) return text
        val re = Regex("""\s*<""" + tag + """\b[^>]*>[\s\S]*?</""" + tag + """>\s*""")
        return re.replace(text, "\n")
    }

    private val blankLines = Regex("\n{3,}")
    private fun collapseBlankLines(s: String): String = blankLines.replace(s, "\n\n")

    private val mention = Regex("""@\[([^\]\n]{1,200})\]\((alma://[^\s()]+)\)""")

    /** `@[label](alma://kind/id)` mentions become chips; everything else is text. */
    fun segments(text: String): List<Segment> {
        if (!text.contains("](alma://")) return if (text.isEmpty()) emptyList() else listOf(Segment.Text(text))
        val out = mutableListOf<Segment>()
        var cursor = 0
        for (m in mention.findAll(text)) {
            if (m.range.first > cursor) out.add(Segment.Text(text.substring(cursor, m.range.first)))
            out.add(Segment.Ref(m.groupValues[1], m.groupValues[2]))
            cursor = m.range.last + 1
        }
        if (cursor < text.length) out.add(Segment.Text(text.substring(cursor)))
        return out
    }

    private val ansi = Regex("""[\u001B\u009B][\[()#;?]*(?:[0-9]{1,4}(?:;[0-9]{0,4})*)?[0-9A-PR-TZcf-ntqry=><~]""")

    /** Terminal colour codes leak into pasted tool output; drop them. */
    fun stripANSI(s: String): String {
        if (!s.contains('\u001B') && !s.contains('\u009B')) return s
        return ansi.replace(s, "")
    }

    private val toolPlaceholder = Regex("""(?m)^[ \t]*\*?[ \t]*\[Tool:[ \t]*[\w.\- ]+\][ \t]*\*?[ \t]*$""")

    /**
     * Some models narrate a tool call as a literal `*[Tool: bash]*` line
     * instead of calling it. Real calls render as cards; the narration is noise.
     */
    fun stripToolPlaceholderLines(text: String): String {
        if (!text.contains("[Tool:")) return text
        return collapseBlankLines(toolPlaceholder.replace(text, ""))
    }

    /** Swift `.trimmingCharacters(in: .whitespaces)`: spaces and tabs, not newlines. */
    private fun trimWs(s: String): String = s.trim { it == ' ' || it == '\t' || (it.isWhitespace() && it != '\n' && it != '\r') }
}
