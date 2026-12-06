// Unsent composer text per computer and thread. The composer is rebuilt every
// time a chat is pushed, so without this a half-written message vanished as
// soon as the reader went back to the thread list. Kept in Defaults so it
// also survives the app being closed; attachments are not kept. Keyed by the
// computer (PairingScoped): a composer torn down by a switch saves under the
// computer it was writing to, not the one now on screen.
// Port of Chat/ComposerDrafts.swift.

package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.PairingScoped

object ComposerDrafts {
    private fun all(pairingId: String?): Map<String, String> =
        PairingScoped.get(PairingScoped.DRAFTS, pairingId)?.let { JsonValue.parse(it) }?.obj
            ?.mapNotNull { (k, v) -> v.string?.let { k to it } }?.toMap() ?: emptyMap()

    /** The draft in wire form (`@label` references materialized). */
    fun load(pairingId: String?, threadId: String): String? = all(pairingId)[threadId]

    /** Whether [threadId] holds a non-empty unsent draft (information scent). */
    fun hasDraft(pairingId: String?, threadId: String): Boolean = !load(pairingId, threadId).isNullOrBlank()

    fun draftThreadIds(pairingId: String?): Set<String> =
        all(pairingId).filterValues { it.isNotBlank() }.keys

    fun save(pairingId: String?, threadId: String, text: String) {
        val all = all(pairingId).toMutableMap()
        if (text.trim().isEmpty()) {
            if (all.remove(threadId) == null) return
        } else {
            if (all[threadId] == text) return
            all[threadId] = text
        }
        PairingScoped.set(
            PairingScoped.DRAFTS, pairingId,
            if (all.isEmpty()) null else JsonValue.Obj(all.mapValues { JsonValue.Str(it.value) }).text,
        )
    }
}
