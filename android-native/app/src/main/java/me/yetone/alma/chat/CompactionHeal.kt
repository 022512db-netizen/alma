// The "Compacting the conversation…" strip is started and stopped by two
// one-shot socket events. A socket that is down when `context_compacted`
// fires (phone backgrounded, screen off) loses it for good, so the strip
// needs other evidence that the compaction is over: the server's connect-time
// `generating_snapshot` lists the threads still compacting, and a finished
// compaction leaves a divider message the thread did not have when it began.

package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue

internal object CompactionHeal {
    /** The dividers already in the thread, taken when a compaction starts. */
    fun indicatorIds(messages: List<ChatMessage>): Set<String> =
        messages.asSequence().filter { it.metadata.isCompactionIndicator }.map { it.id }.toSet()

    /**
     * The divider a compaction that began with [baseline] in view has since
     * produced, or null. No baseline (the thread was not loaded yet) proves
     * nothing: an old divider would look new.
     */
    fun finishedBy(baseline: Set<String>?, messages: List<ChatMessage>): ChatMessage? {
        if (baseline == null) return null
        return messages.lastOrNull { it.metadata.isCompactionIndicator && it.id !in baseline }
    }

    /**
     * The threads compacting after event [type] with [data]: what a chat
     * opened in the middle of a compaction starts from. Its own start event
     * is long gone, and the snapshot only comes with a new connection.
     */
    fun compactingAfter(ids: Set<String>, type: String, data: JsonValue): Set<String> = when (type) {
        "generating_snapshot" -> data["compacting"]?.array?.mapNotNull { it.string }?.toSet() ?: ids
        "context_compaction_started" -> data["threadId"]?.string?.let { ids + it } ?: ids
        "context_compacted" -> data["threadId"]?.string?.let { ids - it } ?: ids
        else -> ids
    }

    fun savedTokens(indicator: ChatMessage): Int {
        val o = indicator.metadata.originalTokens ?: return 0
        val c = indicator.metadata.compactedTokens ?: return 0
        return maxOf(o - c, 0)
    }

    /**
     * Whether a `generating_snapshot` says [threadId] is compacting. Null when
     * the server predates the `compacting` field: then it says nothing.
     */
    fun snapshotSaysCompacting(data: JsonValue, threadId: String): Boolean? {
        val ids = data["compacting"]?.array ?: return null
        return ids.any { it.string == threadId }
    }
}
