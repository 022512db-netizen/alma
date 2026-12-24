package me.yetone.alma.chat

import androidx.compose.runtime.SnapshotMutationPolicy

/**
 * What the chat list derives from the whole message list: row keys, turn
 * folds, recovery repeats, inline compactions, steer states, and whether a
 * widget is in it.
 *
 * A stream's flush (every 33 ms) replaces only the last message; every
 * other element of the new list is the same object. Each of these was a
 * pass over every message on each flush, and the folds grouped every tool
 * call of every reply again, so a long agent thread spent its frame budget
 * at 120 Hz on rows that had not changed (postmortem/373). A flush that
 * changes only the last reply recomputes only that reply's turn; anything
 * else is computed whole. Mirrors iOS ChatCollectionView.refreshDerivedMetadata.
 */
class ChatDerived {
    class Values(
        val rowKeys: List<String>,
        val folds: Map<String, List<TurnFold.Segment>>,
        val recoveryRepeats: Set<String>,
        val compactions: CompactionInline.Placement,
        val steerStates: Map<String, SteeringDeliveryState>,
        val holdsWidget: Boolean,
    )

    private var prev: List<ChatMessage>? = null
    private var prevGenerating = false
    private var prevPersonal = false
    private var values: Values? = null
    /** Whether a message before the last has a widget. */
    private var widgetBeforeLast = false

    fun update(messages: List<ChatMessage>, generating: Boolean, personalChat: Boolean): Values {
        val old = prev
        val v = values
        val result = if (old != null && v != null && generating == prevGenerating && personalChat == prevPersonal &&
            tailOnly(old, messages)
        ) {
            streamed(v, old.last(), messages, generating, personalChat)
        } else {
            full(messages, generating, personalChat)
        }
        prev = messages
        prevGenerating = generating
        prevPersonal = personalChat
        values = result
        return result
    }

    private fun full(messages: List<ChatMessage>, generating: Boolean, personalChat: Boolean): Values {
        widgetBeforeLast = messages.subList(0, maxOf(0, messages.size - 1)).any { it.hasWidget }
        return Values(
            rowKeys = RowKeys.of(messages),
            folds = if (personalChat) emptyMap() else TurnFold.turns(messages, generating),
            recoveryRepeats = RecoveryMessage.repeats(messages),
            compactions = CompactionInline.place(messages),
            steerStates = SteeringDeliveryState.states(messages, generating),
            holdsWidget = widgetBeforeLast || messages.lastOrNull()?.hasWidget == true,
        )
    }

    /** Only the last reply changed: its turn is folded again, the rest kept. */
    private fun streamed(v: Values, oldLast: ChatMessage, messages: List<ChatMessage>, generating: Boolean, personalChat: Boolean): Values {
        val last = messages.last()
        val folds = if (personalChat) v.folds else {
            val u = messages.indexOfLast { it.role == MessageRole.User }
            if (u < 0) v.folds else {
                val userId = messages[u].id
                val segs = TurnFold.turns(messages.subList(u, messages.size), generating)[userId]
                if (segs == v.folds[userId]) v.folds
                else HashMap(v.folds).also { if (segs != null) it[userId] = segs else it.remove(userId) }
            }
        }
        return Values(
            rowKeys = v.rowKeys,
            folds = folds,
            recoveryRepeats = v.recoveryRepeats,
            compactions = v.compactions,
            steerStates = v.steerStates,
            holdsWidget = widgetBeforeLast || last.hasWidget,
        )
    }

    companion object {
        /**
         * Same length, every message but the last the same object, and the
         * last still the same assistant row (same id, send key, no
         * compaction mark): what a stream's flush produces.
         */
        fun tailOnly(old: List<ChatMessage>, new: List<ChatMessage>): Boolean {
            if (old.isEmpty() || old.size != new.size) return false
            if (old === new) return true
            val n = new.size - 1
            for (i in 0 until n) if (old[i] !== new[i]) return false
            val a = old[n]
            val b = new[n]
            return a.role == MessageRole.Assistant && b.role == MessageRole.Assistant &&
                a.id == b.id && a.sendKey == b.sendKey &&
                !a.metadata.isCompactionIndicator && !b.metadata.isCompactionIndicator
        }

        private val ChatMessage.hasWidget: Boolean get() = parts.any { it.widgetHTML != null }
    }
}

/**
 * A chat's messages as far as the page around them goes: which rows there
 * are and what each is made of. A reply that only gets more words is the same
 * page, so the page is not built again for each step of them; the row being
 * written reads its words itself ([ThreadModel.asWritten], postmortem 436).
 */
class ChatShape(val messages: List<ChatMessage>, val generating: Boolean) {
    companion object : SnapshotMutationPolicy<ChatShape> {
        /** Under this many characters what a text says still counts: a reply of only "(no output)" is no row. */
        private const val SETTLED = 64

        override fun equivalent(a: ChatShape, b: ChatShape): Boolean {
            if (a.generating != b.generating) return false
            if (a.messages === b.messages) return true
            return b.generating && ChatDerived.tailOnly(a.messages, b.messages) && moreWords(a.messages.last(), b.messages.last())
        }

        private fun moreWords(a: ChatMessage, b: ChatMessage): Boolean {
            if (a.parts.size != b.parts.size || a.createdAt != b.createdAt || a.metadata != b.metadata) return false
            for (i in a.parts.indices) {
                val p = a.parts[i]
                val q = b.parts[i]
                if (p === q) continue
                if (p.kind != PartKind.Text && p.kind != PartKind.Reasoning) return false
                if (p.text.length <= SETTLED || q.text.length <= SETTLED || p.copy(text = q.text) != q) return false
            }
            return true
        }
    }
}
