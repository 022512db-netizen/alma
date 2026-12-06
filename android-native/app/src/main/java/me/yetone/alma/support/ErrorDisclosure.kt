// Progressive disclosure for raw provider / HTTP / transport errors
// (mirrors desktop uxSplitError in ux_principles.go and iOS ErrorDisclosure.swift).
//
// Condenses raw JSON payloads, HTTP status walls, and multi-line stack traces
// into a calm 1-line headline while keeping the full raw payload tucked behind
// an optional Details toggle (null when the error is already concise).

package me.yetone.alma.support

object ErrorDisclosure {
    const val HEADLINE_CAP = 120

    data class Split(val headline: String, val detail: String?)

    fun split(raw: String): Split {
        val s = raw.trim()
        if (s.isEmpty()) return Split("", null)

        // 1. Structured JSON provider payload embedded in error text.
        val brace = s.indexOf('{')
        if (brace >= 0) {
            val parsed = extractJsonError(s.substring(brace))
            if (!parsed.isNullOrEmpty()) {
                val prefix = s.substring(0, brace).trimEnd { it == ' ' || it == ':' || it == '-' }.trim()
                val friendly = knownHeadline("$prefix $parsed") ?: parsed
                if (friendly != s) return Split(truncate(friendly), s)
            }
        }

        // 2. Well-known HTTP / transport failures.
        val known = knownHeadline(s)
        if (known != null && known != s) return Split(known, s)

        // 3. Multi-line trace or overly long message.
        val nl = s.indexOfFirst { it == '\n' || it == '\r' }
        if (nl >= 0) {
            val first = s.substring(0, nl).trim()
            val chosen = first.ifEmpty { firstNonEmptyLine(s) }
            return Split(truncate(chosen), s)
        }
        if (s.length > HEADLINE_CAP) return Split(truncate(s), s)
        return Split(s, null)
    }

    private fun extractJsonError(chunk: String): String? {
        val top = JsonValue.parse(chunk)?.obj ?: return null
        val errObj = top["error"]?.obj
        if (errObj != null) {
            errObj["message"]?.string?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
            errObj["type"]?.string?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        }
        top["message"]?.string?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        top["error"]?.string?.trim()?.takeIf { it.isNotEmpty() }?.let { return it }
        return null
    }

    private fun knownHeadline(s: String): String? {
        val lo = s.lowercase()
        return when {
            "rate_limit" in lo || "rate limit" in lo || "429" in lo ->
                "Rate limit reached — try again in a moment."
            "overloaded" in lo || "529" in lo ->
                "The model provider is temporarily overloaded."
            "invalid_api_key" in lo || "invalid x-api-key" in lo || "unauthorized" in lo ||
                "status 401" in lo || "http 401" in lo ->
                "Authentication failed — check your API key."
            "context_length_exceeded" in lo || "maximum context length" in lo || "prompt is too long" in lo ->
                "Conversation exceeded the model's context limit."
            "context deadline exceeded" in lo || "timed out" in lo || "timeout" in lo ->
                "The request timed out before the server answered."
            "connection refused" in lo || "econnrefused" in lo ->
                "Could not reach the server (connection refused)."
            "502 bad gateway" in lo || "503 service unavailable" in lo || "504 gateway" in lo ->
                "The upstream provider is temporarily unavailable."
            else -> null
        }
    }

    private fun firstNonEmptyLine(s: String): String =
        s.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() } ?: s

    private fun truncate(s: String): String {
        val nl = s.indexOfFirst { it == '\n' || it == '\r' }
        val clean = (if (nl >= 0) s.substring(0, nl) else s).trim()
        if (clean.length <= HEADLINE_CAP) return clean
        return clean.take(HEADLINE_CAP - 1).trimEnd() + "…"
    }
}
