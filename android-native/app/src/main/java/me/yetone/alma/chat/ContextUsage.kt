package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue

/** How full the model's context window is: GET /api/threads/:id/context-usage
 *  and the `context_usage_update` broadcast, as the composer's ring shows it
 *  (iOS ContextUsage.swift). */
data class ContextUsage(val percent: Double, val totalTokens: Int, val contextWindow: Int) {
    /** Rounded half up, as the desktop's gauge rounds it. */
    val shown: Int get() = kotlin.math.floor(percent + 0.5).toInt()

    companion object {
        fun of(json: JsonValue): ContextUsage? {
            val p = json["usagePercent"]?.double ?: return null
            return ContextUsage(p, json["totalTokens"]?.int ?: 0, json["contextWindow"]?.int ?: 0)
        }

        fun tokens(n: Int): String = when {
            n >= 1_000_000 -> String.format(java.util.Locale.US, "%.1fM", n / 1e6)
            n >= 1000 -> String.format(java.util.Locale.US, "%.1fK", n / 1e3)
            else -> "$n"
        }

        /** The same in the room beside send: "48K", "1.2M". */
        fun brief(n: Int): String = when {
            n >= 999_500 -> String.format(java.util.Locale.US, "%.1fM", n / 1e6).replace(".0M", "M")
            n >= 1000 -> "${kotlin.math.floor(n / 1e3 + 0.5).toInt()}K"
            else -> "$n"
        }
    }
}
