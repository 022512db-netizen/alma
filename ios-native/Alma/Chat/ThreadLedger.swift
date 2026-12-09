// Port of shared/lib/threadStateLedger.ts. The invariant: a snapshot may only
// remove a message it can prove is outdated (tombstoned, or fetched after
// the message's last live write). Everything else is merge-only.

import Foundation

struct ThreadLedger: Sendable {
    private var liveWrites: [String: Date] = [:]
    private var tombstones: [String: Date] = [:]
    private var pathDropped: [String: Date] = [:]
    private var order: [String] = []
    private static let bound = 1000

    mutating func markLiveWrite(_ id: String, at now: Date = Date()) {
        liveWrites[id] = now
        pathDropped[id] = nil
        trim(&liveWrites)
    }

    mutating func addTombstone(_ id: String, at now: Date = Date()) {
        tombstones[id] = now
        trim(&tombstones)
    }

    mutating func markPathDropped(_ id: String, at now: Date = Date()) {
        pathDropped[id] = now
        trim(&pathDropped)
    }

    func isTombstoned(_ id: String) -> Bool { tombstones[id] != nil }
    func lastLiveWrite(_ id: String) -> Date? { liveWrites[id] }

    private func trim(_ dict: inout [String: Date]) {
        guard dict.count > Self.bound else { return }
        let oldest = dict.sorted { $0.value < $1.value }.prefix(dict.count - Self.bound)
        for (k, _) in oldest { dict[k] = nil }
    }

    /// Merge a live message into the list. Precedence mirrors
    /// mergeMessageIntoThread(): same id → replace; optimistic claim by
    /// optimisticId → replace; positional optimistic (depth+role) → replace;
    /// same slot, other id → truncate forward and append; else append.
    mutating func merge(_ incoming: ChatMessage, into list: inout [ChatMessage]) {
        var m = incoming
        if let i = list.firstIndex(where: { $0.id == m.id }) {
            if m.metadata.slotId == nil { m.metadata.slotId = list[i].metadata.slotId }
            list[i] = m
            return
        }
        if let opt = m.metadata.optimisticId, let i = list.firstIndex(where: { $0.id == opt && $0.isOptimistic }) {
            if m.metadata.slotId == nil { m.metadata.slotId = list[i].metadata.slotId }
            list[i] = m
            return
        }
        if let depth = m.metadata.depth,
           let i = list.firstIndex(where: { $0.isOptimistic && $0.metadata.depth == depth && $0.role == m.role }) {
            if m.metadata.slotId == nil { m.metadata.slotId = list[i].metadata.slotId }
            list[i] = m
            return
        }
        if let slot = m.metadata.slotId, let i = list.firstIndex(where: { $0.slotId == slot && $0.id != m.id }) {
            for dropped in list[i...] { markPathDropped(dropped.id) }
            list.removeSubrange(i...)
            list.append(m)
            return
        }
        list.append(m)
    }

    /// Reconcile a server snapshot requested at `requestedAt` against the
    /// live list. Returns the merged list and the ids it legitimately dropped.
    mutating func reconcile(prev: [ChatMessage]?, snapshot: [ChatMessage], requestedAt: Date) -> (messages: [ChatMessage], dropped: [String]) {
        guard let prev else {
            return (snapshot.filter { !isTombstoned($0.id) }, [])
        }
        let prevById = Dictionary(prev.map { ($0.id, $0) }, uniquingKeysWith: { $1 })
        var base: [ChatMessage] = []
        for s in snapshot {
            if isTombstoned(s.id) { continue }
            if let live = prevById[s.id] {
                var chosen = (liveWrites[s.id].map { $0 > requestedAt } ?? false) ? live : s
                if let slot = live.metadata.slotId { chosen.metadata.slotId = slot }
                base.append(chosen)
            } else {
                base.append(s)
            }
        }
        var dropped: [String] = []
        let baseIds = Set(base.map(\.id))
        let baseOptimisticIds = Set(base.compactMap(\.metadata.optimisticId))
        let baseSlots = Set(base.map(\.slotId))
        for (k, p) in prev.enumerated() where !baseIds.contains(p.id) && !isTombstoned(p.id) {
            if p.isOptimistic {
                if baseOptimisticIds.contains(p.id) || baseSlots.contains(p.slotId) { continue }
                mergeHeld(p, at: k, of: prev, into: &base)
                continue
            }
            if let w = liveWrites[p.id], w > requestedAt {
                mergeHeld(p, at: k, of: prev, into: &base)
            } else {
                dropped.append(p.id)
                markPathDropped(p.id)
            }
        }
        return (base, dropped)
    }

    /// `merge` for prev[k], a message the list already held that a
    /// snapshot lacks. merge's last resort is the end of the list: right
    /// for a message new to the thread, wrong for one that had rows after
    /// it. A user message a fetch did not have went below the reply
    /// streaming to it, and that reply, no longer last, read as the end of
    /// the answer before it. It goes back before the first row that
    /// followed it in prev and is still in the list; with none (it was
    /// last), at the end as before.
    private mutating func mergeHeld(_ m: ChatMessage, at k: Int, of prev: [ChatMessage], into list: inout [ChatMessage]) {
        let n = list.count
        merge(m, into: &list)
        guard list.count == n + 1, let last = list.last, last.id == m.id else { return }
        for after in prev[(k + 1)...] {
            if let i = list.dropLast().firstIndex(where: { $0.id == after.id || (after.isOptimistic && $0.metadata.optimisticId == after.id) }) {
                list.removeLast()
                list.insert(last, at: i)
                return
            }
        }
    }
}

// MARK: - Row identity (postmortem/364)

extension ChatMessage {
    /// The message's identity across the optimistic → server swap: the
    /// placeholder's id, which goes out as optimisticId and which the
    /// server keeps in its row's metadata, so the placeholder, its echo and
    /// every later fetch agree. A row with none is its own key.
    ///
    /// Whatever the chat keeps per row — the list's identity, a row's
    /// state, an appear animation — is keyed by this, never by `id`: the id
    /// changes when the server's row takes the placeholder's place, and a
    /// view keyed by it is torn down and built again. On the desktop that
    /// played the sent bubble's float-in a second time, again and again.
    var sendKey: String { metadata.optimisticId ?? id }
}

/// A chat list row: a message under its row key (`sendKey`, unique).
struct KeyedMessage: Identifiable {
    let id: String
    let message: ChatMessage
}

enum RowKeys {
    /// The rows of `messages`, keyed by send. Two rows of one send (the
    /// ledger never keeps both) fall back to their ids, then to
    /// id and index: keys must differ.
    static func keyed(_ messages: [ChatMessage]) -> [KeyedMessage] {
        var seen = Set<String>()
        seen.reserveCapacity(messages.count)
        return messages.enumerated().map { i, m in
            var k = m.sendKey
            if !seen.insert(k).inserted {
                k = m.id
                if !seen.insert(k).inserted {
                    k = "\(m.id)#\(i)"
                    seen.insert(k)
                }
            }
            return KeyedMessage(id: k, message: m)
        }
    }

    /// The row key of message `id` in `messages` (what a scroll to it
    /// targets); `id` itself when it is not there.
    static func key(of id: String, in messages: [ChatMessage]) -> String {
        keyed(messages).first { $0.message.id == id }?.id ?? id
    }
}
