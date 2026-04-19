import ApplicationServices
import Foundation

/// Maps opaque refs (e1, e2, …) to live AXUIElements.
///
/// One snapshot at a time, per process (per PID of the target app).
/// Rationale: we want LLMs to operate on refs, never coordinates.
/// Stale detection: before every action we re-query an attribute; if AX returns
/// `.invalidUIElement` we surface `ref_stale` and ask the agent to re-`snap`.
final class ElementStore {
    struct Entry {
        let element: AXUIElement
        let snapshotId: String
        let pid: pid_t
    }

    private var table: [String: Entry] = [:]
    private var counter: Int = 0
    private let lock = NSLock()

    func beginSnapshot() -> String {
        lock.lock(); defer { lock.unlock() }
        // Invalidate previous refs — only the most recent snapshot is valid.
        // (v1 keeps it simple; agents always re-snap before a fresh action chain.)
        table.removeAll(keepingCapacity: true)
        counter = 0
        return "s_" + ISO8601DateFormatter().string(from: Date()).replacingOccurrences(of: ":", with: "")
    }

    func register(_ element: AXUIElement, snapshotId: String, pid: pid_t) -> String {
        lock.lock(); defer { lock.unlock() }
        counter += 1
        let ref = "e\(counter)"
        table[ref] = Entry(element: element, snapshotId: snapshotId, pid: pid)
        return ref
    }

    func resolve(_ ref: String) -> Entry? {
        lock.lock(); defer { lock.unlock() }
        return table[ref]
    }

    func clear() {
        lock.lock(); defer { lock.unlock() }
        table.removeAll()
        counter = 0
    }
}
