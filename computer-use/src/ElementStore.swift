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

    /// Refs minted during the current snapshot — used to dedupe when
    /// `walk` visits the same live AXUIElement that was already assigned
    /// a ref in a previous snapshot.
    private var currentSnapshotRefs: Set<String> = []

    /// Matches Codex's UIElementTreeInvalidationMonitor: on a new
    /// snapshot we prune refs whose underlying AXUIElement is no longer
    /// valid (window closed, element destroyed, …) but KEEP valid refs
    /// with their existing IDs. This way e.g. `e7` before and after
    /// clicking a toolbar button still refers to the same element,
    /// letting the model chain actions without a round-trip re-snap.
    func beginSnapshot() -> String {
        lock.lock(); defer { lock.unlock() }
        currentSnapshotRefs.removeAll(keepingCapacity: true)
        // Prune refs whose element is gone. A single cheap attribute
        // read per entry: invalidUIElement → drop; anything else → keep.
        var stale: [String] = []
        for (ref, entry) in table {
            var raw: CFTypeRef?
            let err = AXUIElementCopyAttributeValue(entry.element, kAXRoleAttribute as CFString, &raw)
            if err == .invalidUIElement {
                stale.append(ref)
            }
        }
        for ref in stale { table.removeValue(forKey: ref) }
        return "s_" + ISO8601DateFormatter().string(from: Date()).replacingOccurrences(of: ":", with: "")
    }

    /// Register `element`, reusing an existing ref if the same AXUIElement
    /// was registered in a prior snapshot (matched by CFEqual). Otherwise
    /// mint a fresh ref.
    func register(_ element: AXUIElement, snapshotId: String, pid: pid_t) -> String {
        lock.lock(); defer { lock.unlock() }
        // Look for a surviving entry that points at the same element.
        for (ref, entry) in table {
            if entry.pid == pid, CFEqual(entry.element, element), !currentSnapshotRefs.contains(ref) {
                // Refresh the entry's snapshotId so stale-detection in
                // resolveRef knows this ref was seen in the latest snap.
                table[ref] = Entry(element: element, snapshotId: snapshotId, pid: pid)
                currentSnapshotRefs.insert(ref)
                return ref
            }
        }
        counter += 1
        let ref = "e\(counter)"
        table[ref] = Entry(element: element, snapshotId: snapshotId, pid: pid)
        currentSnapshotRefs.insert(ref)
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
