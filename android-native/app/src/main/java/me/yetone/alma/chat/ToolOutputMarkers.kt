// Port of Chat/ToolOutputMarkers.swift.

package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue

/**
 * Markers Alma splices into tool output for the MODEL, never for the
 * reader: `...[alma compacted N chars — INCOMPLETE MODEL-VISIBLE OUTPUT; …
 * Full output saved to /…/tool-overflow/….log …]...` and
 * `[TRUNCATED for storage: …]`. The stored text keeps them (the model reads
 * the archive path from them); the phone drops them where it parses a part
 * and leaves a quiet "…" where text was cut. Mirrors
 * src/lib/toolOutputMarkers.ts.
 */
object ToolOutputMarkers {
    private val compactedDotted = Regex("""\n?\.{3}\[alma compacted\b[^\n]*?\]\.{3}\n?""")
    private val compactedBare = Regex("""\.{0,3}\[alma compacted\b[^\]\n]*\]\.{0,3}""")
    private val storageTruncated = Regex("""\n*\[TRUNCATED for storage:[^\n]*\]""")

    fun hasMarkers(text: String): Boolean =
        text.contains("[alma compacted") || text.contains("[TRUNCATED for storage:")

    /** [text] with the model-only markers replaced by "…". */
    fun strip(text: String): String {
        if (!hasMarkers(text)) return text
        return text
            .replace(compactedDotted, "\n…\n")
            .replace(compactedBare, "…")
            .replace(storageTruncated, "\n…")
    }

    /** Every string in a tool output, stripped. */
    fun strip(value: JsonValue): JsonValue = when (value) {
        is JsonValue.Str -> if (hasMarkers(value.value)) JsonValue.Str(strip(value.value)) else value
        is JsonValue.Arr -> JsonValue.Arr(value.value.map { strip(it) })
        is JsonValue.Obj -> JsonValue.Obj(value.value.mapValues { strip(it.value) })
        else -> value
    }
}
