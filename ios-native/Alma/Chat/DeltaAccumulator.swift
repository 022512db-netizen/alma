// Port of src/lib/deltaAccumulator.ts: applies message_delta batches in seq
// order, buffers gaps, and keeps the streamed message ahead of the lagging
// DB snapshots that message_updated carries.

import Foundation

struct MessageDelta: Sendable {
    let type: String
    let seq: Int
    let json: JSONValue

    init?(_ json: JSONValue) {
        guard let type = json["type"]?.string else { return nil }
        self.type = type
        seq = json["seq"]?.int ?? 0
        self.json = json
    }
}

struct DeltaAccumulator: Sendable {
    static let maxStreamingTail = 100_000

    private(set) var message: ChatMessage
    private var lastSeq = 0
    private var pending: [Int: MessageDelta] = [:]
    private var orphanStreaming: [String: [MessageDelta]] = [:]

    init(message: ChatMessage) { self.message = message }

    /// A delta that never arrived (the socket dropped mid-turn) leaves every
    /// later one waiting in `pending` for good: the reasoning stops at its
    /// first token and the tool rows spin until the turn's final snapshot.
    /// Past this many waiting deltas the gap is not a reordering; the owner
    /// refetches and `reconcile(authoritative:)` steps over it.
    var isStalled: Bool { pending.count >= 20 }

    /// Apply a batch; returns true when the message changed.
    mutating func apply(_ deltas: [MessageDelta]) -> Bool {
        var changed = false
        for d in deltas.sorted(by: { $0.seq < $1.seq }) {
            if d.type == "tool_output_streaming" {
                changed = applyOne(d) || changed
                continue
            }
            if lastSeq > 0 && d.seq <= lastSeq { continue }
            if lastSeq > 0 && d.seq > lastSeq + 1 {
                pending[d.seq] = d
                continue
            }
            changed = applyOne(d) || changed
            lastSeq = d.seq
            while let next = pending.removeValue(forKey: lastSeq + 1) {
                changed = applyOne(next) || changed
                lastSeq = next.seq
            }
        }
        return changed
    }

    private func resolveIndex(_ d: MessageDelta) -> Int? {
        let idx = d.json["partIndex"]?.int ?? -1
        if idx >= 0 && idx < message.parts.count { return idx }
        if let callId = d.json["toolCallId"]?.string {
            return message.parts.firstIndex { $0.toolCallId == callId }
        }
        return nil
    }

    private mutating func applyOne(_ d: MessageDelta) -> Bool {
        switch d.type {
        case "text_append":
            // Desktop rule (src/lib/deltaAccumulator.ts): a text delta only ever
            // grows an existing text/reasoning part. Parts are created by
            // part_add alone, never by an append that missed its target.
            let idx = d.json["partIndex"]?.int ?? -1
            guard idx >= 0, idx < message.parts.count,
                  message.parts[idx].kind == .text || message.parts[idx].kind == .reasoning else { return false }
            message.parts[idx].text += d.json["text"]?.string ?? ""
            message.parts[idx].state = "streaming"
            return true
        case "text_done":
            guard let idx = resolveIndex(d) else { return false }
            message.parts[idx].state = "done"
            return true
        case "part_add":
            guard let pj = d.json["part"] else { return false }
            let p = Part(pj, index: message.parts.count)
            message.parts.append(p)
            if let callId = p.toolCallId, let queued = orphanStreaming.removeValue(forKey: callId) {
                for q in queued { _ = applyOne(q) }
            }
            return true
        case "part_update":
            guard let idx = resolveIndex(d), let updates = d.json["updates"] else { return false }
            // Desktop rule: updates land on the live part (Object.assign).
            // `raw` is the part as it was added, so a rebuild from it would
            // drop everything the appends and output sets accumulated since;
            // carry those fields over unless this update replaces them.
            let old = message.parts[idx]
            let merged = old.raw.merging(updates)
            var p = Part(merged, index: idx)
            if updates["input"] == nil { p.input = old.input }
            if updates["output"] == nil { p.output = old.output }
            if updates["state"] == nil { p.state = old.state }
            if updates["errorText"] == nil { p.errorText = old.errorText }
            p.streamingOutput = old.streamingOutput
            message.parts[idx] = p
            return true
        case "tool_input_append":
            guard let idx = resolveIndex(d), let key = d.json["inputKey"]?.string else { return false }
            let text = d.json["text"]?.string ?? ""
            var obj = message.parts[idx].input.object ?? [:]
            obj[key] = .string((obj[key]?.string ?? "") + text)
            message.parts[idx].input = .object(obj)
            return true
        case "tool_output_set":
            guard let idx = resolveIndex(d) else { return false }
            if let out = d.json["output"] { message.parts[idx].output = ToolOutputMarkers.strip(out) }
            if let st = d.json["state"]?.string { message.parts[idx].state = st }
            if let e = d.json["errorText"]?.string { message.parts[idx].errorText = e }
            // The terminal transition carries only the final NON-STRING args
            // (server.ts: strings already arrived in full through the append
            // path). Merge them in, as the desktop does; replacing the input
            // with them threw the command/description away until the turn's
            // final snapshot refilled it ("Ran" with nothing after it while
            // the thread was generating).
            if let input = d.json["input"], input.object != nil {
                message.parts[idx].input = message.parts[idx].input.merging(input)
            }
            return true
        case "tool_output_streaming":
            guard let stream = d.json["stream"] else { return false }
            guard let idx = resolveIndex(d) else {
                if let callId = d.json["toolCallId"]?.string { orphanStreaming[callId, default: []].append(d) }
                return false
            }
            var so = message.parts[idx].streamingOutput ?? StreamingOutput()
            if let out = stream["stdout"]?.string { so.stdout = Self.tail(so.stdout + out) }
            if let err = stream["stderr"]?.string { so.stderr = Self.tail(so.stderr + err) }
            message.parts[idx].streamingOutput = so
            return true
        case "metadata_update":
            guard let m = d.json["metadata"] else { return false }
            message.metadata.merge(m)
            return true
        default:
            return false
        }
    }

    private static func tail(_ s: String) -> String {
        s.count > maxStreamingTail ? String(s.suffix(maxStreamingTail)) : s
    }

    /// A streaming row whose message_added never came (the socket was down
    /// when it went out: Discord, Asty, after a long compaction), first seen
    /// in a fetch. The deltas buffered for it wait as behind a gap, and the
    /// fetched row steps over them, as `reconcile` does for any gap.
    mutating func adopt(_ early: [MessageDelta], row: ChatMessage) {
        for d in early where d.type != "tool_output_streaming" { pending[d.seq] = d }
        reconcile(snapshot: row, authoritative: true)
    }

    /// message_updated / message_sync: the DB snapshot lags the deltas.
    /// Merge when we are ahead, replace when the snapshot is ahead.
    mutating func reconcile(snapshot: ChatMessage, authoritative: Bool) {
        let accText = message.parts.reduce(0) { $0 + $1.text.count }
        let snapText = snapshot.parts.reduce(0) { $0 + $1.text.count }
        let ahead = lastSeq > 0 && accText >= snapText && message.parts.count >= snapshot.parts.count
        if ahead && !authoritative {
            message.metadata.merge(snapshot.metadata.raw)
            for sp in snapshot.parts where sp.isTool {
                if let idx = message.parts.firstIndex(where: { $0.toolCallId == sp.toolCallId && sp.toolCallId != nil }) {
                    if message.parts[idx].state != sp.state && !Self.regresses(message.parts[idx].state, sp.state) {
                        message.parts[idx].state = sp.state
                        message.parts[idx].output = sp.output
                        message.parts[idx].errorText = sp.errorText
                    }
                    message.parts[idx].input = message.parts[idx].input.merging(sp.input)
                }
            }
            if snapshot.parts.count > message.parts.count {
                for sp in snapshot.parts[message.parts.count...] {
                    var p = sp
                    p.index = message.parts.count
                    message.parts.append(p)
                }
            }
        } else {
            // A fetched snapshot is the new base: deltas stuck behind a gap
            // are already in it, so continue from the newest one seen.
            // Not all of them: the database is written a beat behind the
            // stream, so a tool that finished just before the fetch is still
            // running in it, and dropping its result left the row on
            // "Reading…" for the rest of the turn (Discord: tangcuyu).
            var finished: [MessageDelta] = []
            if authoritative, let newest = pending.keys.max() {
                lastSeq = max(lastSeq, newest)
                finished = pending.values
                    .filter { $0.type == "tool_output_set" && Self.isTerminal($0.json["state"]?.string) }
                    .sorted { $0.seq < $1.seq }
                pending.removeAll()
            }
            var next = snapshot
            // Keep client-only streaming tails, and a finished tool finished:
            // an older copy never puts it back to running.
            for i in next.parts.indices {
                if let old = message.parts.first(where: { $0.toolCallId == next.parts[i].toolCallId && $0.toolCallId != nil }) {
                    next.parts[i].streamingOutput = old.streamingOutput
                    if Self.regresses(old.state, next.parts[i].state) {
                        next.parts[i].state = old.state
                        next.parts[i].output = old.output
                        next.parts[i].errorText = old.errorText
                    }
                }
            }
            message = next
            for d in finished {
                guard let idx = resolveIndex(d), message.parts[idx].isTool, !Self.isTerminal(message.parts[idx].state) else { continue }
                _ = applyOne(d)
            }
        }
    }

    static func isTerminal(_ state: String?) -> Bool {
        state == "output-available" || state == "output-error" || state == "output-denied"
    }

    /// A snapshot older than the stream would put a finished tool back to running.
    static func regresses(_ from: String?, _ to: String?) -> Bool { isTerminal(from) && !isTerminal(to) }
}
