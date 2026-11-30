// Port of src/lib/deltaAccumulator.ts (via Chat/DeltaAccumulator.swift):
// applies message_delta batches in seq order, buffers gaps, and keeps the
// streamed message ahead of the lagging DB snapshots message_updated carries.

package me.yetone.alma.chat

import me.yetone.alma.support.JsonValue

class MessageDelta private constructor(val type: String, val seq: Int, val json: JsonValue) {
    companion object {
        fun from(json: JsonValue): MessageDelta? {
            val type = json["type"]?.string ?: return null
            return MessageDelta(type, json["seq"]?.int ?: 0, json)
        }
    }
}

class DeltaAccumulator(message: ChatMessage) {
    var message: ChatMessage = message
        private set
    private var lastSeq = 0
    private val pending = HashMap<Int, MessageDelta>()
    private val orphanStreaming = HashMap<String, MutableList<MessageDelta>>()

    private val parts: MutableList<Part> = message.parts.toMutableList()

    private fun commit() { message = message.copy(parts = parts.toList()) }

    /**
     * A delta that never arrived (the socket dropped mid-turn) leaves every
     * later one waiting in [pending] for good: the reasoning stops at its
     * first token and the tool rows spin until the turn's final snapshot.
     * Past this many waiting deltas the gap is not a reordering; the owner
     * refetches and `reconcile(authoritative = true)` steps over it.
     */
    val isStalled: Boolean get() = pending.size >= 20

    /** Apply a batch; returns true when the message changed. */
    fun apply(deltas: List<MessageDelta>): Boolean {
        var changed = false
        for (d in deltas.sortedBy { it.seq }) {
            if (d.type == "tool_output_streaming") {
                changed = applyOne(d) || changed
                continue
            }
            if (lastSeq > 0 && d.seq <= lastSeq) continue
            if (lastSeq > 0 && d.seq > lastSeq + 1) { pending[d.seq] = d; continue }
            changed = applyOne(d) || changed
            lastSeq = d.seq
            while (true) {
                val next = pending.remove(lastSeq + 1) ?: break
                changed = applyOne(next) || changed
                lastSeq = next.seq
            }
        }
        if (changed) commit()
        return changed
    }

    private fun resolveIndex(d: MessageDelta): Int? {
        val idx = d.json["partIndex"]?.int ?: -1
        if (idx >= 0 && idx < parts.size) return idx
        val callId = d.json["toolCallId"]?.string ?: return null
        return parts.indexOfFirst { it.toolCallId == callId }.takeIf { it >= 0 }
    }

    private fun applyOne(d: MessageDelta): Boolean {
        when (d.type) {
            "text_append" -> {
                val idx = d.json["partIndex"]?.int ?: -1
                if (idx < 0 || idx >= parts.size) return false
                val p = parts[idx]
                if (p.kind != PartKind.Text && p.kind != PartKind.Reasoning) return false
                parts[idx] = p.copy(text = p.text + (d.json["text"]?.string ?: ""), state = "streaming")
                return true
            }
            "text_done" -> {
                val idx = resolveIndex(d) ?: return false
                parts[idx] = parts[idx].copy(state = "done")
                return true
            }
            "part_add" -> {
                val pj = d.json["part"] ?: return false
                val p = Part.from(pj, parts.size)
                parts.add(p)
                val callId = p.toolCallId
                if (callId != null) orphanStreaming.remove(callId)?.forEach { applyOne(it) }
                return true
            }
            "part_update" -> {
                val idx = resolveIndex(d) ?: return false
                val updates = d.json["updates"] ?: return false
                val old = parts[idx]
                var p = Part.from(old.raw.merging(updates), idx)
                if (updates["input"] == null) p = p.copy(input = old.input)
                if (updates["output"] == null) p = p.copy(output = old.output)
                if (updates["state"] == null) p = p.copy(state = old.state)
                if (updates["errorText"] == null) p = p.copy(errorText = old.errorText)
                parts[idx] = p.copy(streamingOutput = old.streamingOutput)
                return true
            }
            "tool_input_append" -> {
                val idx = resolveIndex(d) ?: return false
                val key = d.json["inputKey"]?.string ?: return false
                val text = d.json["text"]?.string ?: ""
                val obj = (parts[idx].input.obj ?: emptyMap()).toMutableMap()
                obj[key] = JsonValue.Str((obj[key]?.string ?: "") + text)
                parts[idx] = parts[idx].copy(input = JsonValue.Obj(obj))
                return true
            }
            "tool_output_set" -> {
                val idx = resolveIndex(d) ?: return false
                var p = parts[idx]
                d.json["output"]?.let { p = p.copy(output = ToolOutputMarkers.strip(it)) }
                d.json["state"]?.string?.let { p = p.copy(state = it) }
                d.json["errorText"]?.string?.let { p = p.copy(errorText = it) }
                val input = d.json["input"]
                if (input?.obj != null) p = p.copy(input = p.input.merging(input))
                parts[idx] = p
                return true
            }
            "tool_output_streaming" -> {
                val stream = d.json["stream"] ?: return false
                val idx = resolveIndex(d)
                if (idx == null) {
                    d.json["toolCallId"]?.string?.let { orphanStreaming.getOrPut(it) { mutableListOf() }.add(d) }
                    return false
                }
                var so = parts[idx].streamingOutput ?: StreamingOutput()
                stream["stdout"]?.string?.let { so = so.copy(stdout = tail(so.stdout + it)) }
                stream["stderr"]?.string?.let { so = so.copy(stderr = tail(so.stderr + it)) }
                parts[idx] = parts[idx].copy(streamingOutput = so)
                return true
            }
            "metadata_update" -> {
                val m = d.json["metadata"] ?: return false
                message = message.copy(metadata = message.metadata.merge(m))
                return true
            }
        }
        return false
    }

    /**
     * A streaming row whose message_added never came (the socket was down
     * when it went out: Discord, Asty, after a long compaction), first seen
     * in a fetch. The deltas buffered for it wait as behind a gap, and the
     * fetched row steps over them, as [reconcile] does for any gap.
     */
    fun adopt(early: List<MessageDelta>, row: ChatMessage) {
        for (d in early) if (d.type != "tool_output_streaming") pending[d.seq] = d
        reconcile(row, authoritative = true)
    }

    /** message_updated / message_sync: merge when ahead, replace when the snapshot is ahead. */
    fun reconcile(snapshot: ChatMessage, authoritative: Boolean) {
        val accText = parts.sumOf { it.text.length }
        val snapText = snapshot.parts.sumOf { it.text.length }
        val ahead = lastSeq > 0 && accText >= snapText && parts.size >= snapshot.parts.size
        if (ahead && !authoritative) {
            message = message.copy(metadata = message.metadata.merge(snapshot.metadata.raw))
            for (sp in snapshot.parts) {
                if (!sp.isTool || sp.toolCallId == null) continue
                val idx = parts.indexOfFirst { it.toolCallId == sp.toolCallId }
                if (idx < 0) continue
                var p = parts[idx]
                if (p.state != sp.state && !regresses(p.state, sp.state)) p = p.copy(state = sp.state, output = sp.output, errorText = sp.errorText)
                parts[idx] = p.copy(input = p.input.merging(sp.input))
            }
            if (snapshot.parts.size > parts.size) {
                for (sp in snapshot.parts.drop(parts.size)) parts.add(sp.copy(index = parts.size))
            }
            commit()
        } else {
            // A fetched snapshot is the new base: deltas stuck behind a gap
            // are already in it, so continue from the newest one seen.
            // Not all of them: the database is written a beat behind the
            // stream, so a tool that finished just before the fetch is still
            // running in it, and dropping its result left the row on
            // "Reading…" for the rest of the turn (Discord: tangcuyu).
            var finished = emptyList<MessageDelta>()
            if (authoritative) pending.keys.maxOrNull()?.let { newest ->
                lastSeq = maxOf(lastSeq, newest)
                finished = pending.values.filter { it.type == "tool_output_set" && isTerminal(it.json["state"]?.string) }.sortedBy { it.seq }
                pending.clear()
            }
            val next = snapshot.parts.map { np ->
                val old = parts.firstOrNull { it.toolCallId != null && it.toolCallId == np.toolCallId }
                when {
                    old == null -> np
                    // A finished tool is never running again in an older copy.
                    regresses(old.state, np.state) -> np.copy(state = old.state, output = old.output, errorText = old.errorText, streamingOutput = old.streamingOutput)
                    else -> np.copy(streamingOutput = old.streamingOutput)
                }
            }
            parts.clear()
            parts.addAll(next)
            for (d in finished) {
                val idx = resolveIndex(d) ?: continue
                if (parts[idx].isTool && !isTerminal(parts[idx].state)) applyOne(d)
            }
            message = snapshot.copy(parts = parts.toList())
        }
    }

    companion object {
        const val MAX_STREAMING_TAIL = 100_000
        private val TERMINAL = setOf("output-available", "output-error", "output-denied")
        fun isTerminal(state: String?) = state in TERMINAL
        /** A snapshot older than the stream would put a finished tool back to running. */
        fun regresses(from: String?, to: String?) = isTerminal(from) && !isTerminal(to)
        private fun tail(s: String) = if (s.length > MAX_STREAMING_TAIL) s.takeLast(MAX_STREAMING_TAIL) else s
    }
}
