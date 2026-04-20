import CoreGraphics
import Foundation

/// Bridge to `CGWindowListCopyWindowInfo` — used when the AX tree is empty
/// (Qt / custom-drawn / AX-disabled apps) so we can still find *something*
/// to anchor a screenshot + pixel click against.
///
/// Rationale: AX's `AXWindowsAttribute` is cooperative — if the app hasn't
/// implemented NSAccessibility (or hides windows behind a custom role), we
/// get nothing. CGWindowList doesn't care; it reports any window owned by
/// the pid that's composited on screen.
enum WindowList {
    struct Entry {
        let id: CGWindowID
        let title: String?
        let bounds: CGRect
        let pid: pid_t
        let layer: Int
    }

    /// Topmost on-screen window (smallest layer, largest area) belonging to
    /// `pid`. Ignores Dock/menubar-like windows by filtering out non-zero
    /// layers, which is good enough for real user-facing apps.
    static func topWindow(for pid: pid_t) -> Entry? {
        let entries = windows(for: pid)
        return entries.first { $0.layer == 0 }
            ?? entries.first
    }

    static func windows(for pid: pid_t) -> [Entry] {
        let opts: CGWindowListOption = [.excludeDesktopElements, .optionOnScreenOnly]
        guard let arr = CGWindowListCopyWindowInfo(opts, kCGNullWindowID) as? [[String: Any]] else {
            return []
        }
        var out: [Entry] = []
        for info in arr {
            guard
                let owner = info[kCGWindowOwnerPID as String] as? pid_t,
                owner == pid,
                let wid = info[kCGWindowNumber as String] as? CGWindowID,
                let boundsDict = info[kCGWindowBounds as String] as? [String: Any]
            else { continue }
            let rect = CGRect(
                x: (boundsDict["X"] as? CGFloat) ?? 0,
                y: (boundsDict["Y"] as? CGFloat) ?? 0,
                width: (boundsDict["Width"] as? CGFloat) ?? 0,
                height: (boundsDict["Height"] as? CGFloat) ?? 0
            )
            // Skip trivially sized windows — menubar overlays, tooltips, etc.
            if rect.width < 40 || rect.height < 40 { continue }
            let layer = (info[kCGWindowLayer as String] as? Int) ?? 0
            let title = info[kCGWindowName as String] as? String
            out.append(Entry(id: wid, title: title, bounds: rect, pid: pid, layer: layer))
        }
        // Topmost (smallest layer) first, then largest area.
        return out.sorted {
            if $0.layer != $1.layer { return $0.layer < $1.layer }
            return ($0.bounds.width * $0.bounds.height) > ($1.bounds.width * $1.bounds.height)
        }
    }
}
