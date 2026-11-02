// Unsent composer text per thread. The composer is rebuilt every time a
// chat is pushed, so without this a half-written message vanished as soon as
// the reader went back to the thread list. Kept in Defaults so it also
// survives the app being closed; attachments are not kept.
// Port of Chat/ComposerDrafts.swift.

package me.yetone.alma.chat

import me.yetone.alma.support.Defaults
import me.yetone.alma.support.JsonValue

object ComposerDrafts {
    private const val KEY = "composer.drafts"

    private fun all(): Map<String, String> =
        Defaults.json(KEY)?.obj?.mapNotNull { (k, v) -> v.string?.let { k to it } }?.toMap() ?: emptyMap()

    /** The draft in wire form (`@label` references materialized). */
    fun load(threadId: String): String? = all()[threadId]

    fun save(threadId: String, text: String) {
        val all = all().toMutableMap()
        if (text.trim().isEmpty()) {
            if (all.remove(threadId) == null) return
        } else {
            if (all[threadId] == text) return
            all[threadId] = text
        }
        Defaults.setJson(KEY, JsonValue.Obj(all.mapValues { JsonValue.Str(it.value) }))
    }
}
