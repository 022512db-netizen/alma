import AppKit
import ApplicationServices
import Foundation

/// All interactions with the macOS Accessibility tree live here.
///
/// Design notes mirrored from Codex's `SkyComputerUseService`:
/// - Clicks are `AXUIElementPerformAction(kAXPressAction)`, NEVER `CGEventPost`.
///   This is why the user's cursor never moves.
/// - Window raising is `kAXRaiseAction` on the window element — raises the
///   window in the app's window list without activating the app, so keyboard
///   focus stays with the user's frontmost app.
/// - Electron/Chromium apps default to a reduced AX tree. We toggle
///   `AXEnhancedUserInterface` when inspecting them and restore it on exit.
enum AXBridge {

    // MARK: - Permission

    /// True if the current process can read/drive the AX tree.
    /// Pass `prompt: true` once when the user first asks Alma to do something;
    /// macOS will show the system TCC dialog.
    static func isTrusted(prompt: Bool) -> Bool {
        let key = "AXTrustedCheckOptionPrompt" as CFString
        let opts: [CFString: CFBoolean] = [key: prompt ? kCFBooleanTrue : kCFBooleanFalse]
        return AXIsProcessTrustedWithOptions(opts as CFDictionary)
    }

    // MARK: - App / window discovery

    struct AppInfo {
        let bundleId: String?
        let name: String
        let pid: pid_t
        let active: Bool
    }

    static func runningApps() -> [AppInfo] {
        let active = NSWorkspace.shared.frontmostApplication?.processIdentifier
        return NSWorkspace.shared.runningApplications
            .filter { $0.activationPolicy == .regular }
            .map {
                AppInfo(
                    bundleId: $0.bundleIdentifier,
                    name: $0.localizedName ?? "(unknown)",
                    pid: $0.processIdentifier,
                    active: $0.processIdentifier == active
                )
            }
            .sorted { $0.name.lowercased() < $1.name.lowercased() }
    }

    static func resolveApp(bundle: String?, pid: pid_t?) throws -> NSRunningApplication {
        if let p = pid, let app = NSRunningApplication(processIdentifier: p) {
            return app
        }
        if let b = bundle {
            let matches = NSRunningApplication.runningApplications(withBundleIdentifier: b)
            if let first = matches.first { return first }
            // Fallback: exact localized name.
            if let byName = NSWorkspace.shared.runningApplications.first(where: { $0.localizedName == b }) {
                return byName
            }
        }
        throw CUError.appNotFound(bundle ?? "pid=\(pid ?? 0)")
    }

    struct WindowInfo {
        let element: AXUIElement
        let id: CGWindowID
        let title: String
        let bounds: CGRect
        let minimized: Bool
        let focused: Bool
    }

    static func windows(of app: NSRunningApplication) throws -> [WindowInfo] {
        let appEl = AXUIElementCreateApplication(app.processIdentifier)
        let windows = (try copyAttr(appEl, kAXWindowsAttribute) as? [AXUIElement]) ?? []
        var focusedRaw: CFTypeRef?
        let fwErr = AXUIElementCopyAttributeValue(appEl, kAXFocusedWindowAttribute as CFString, &focusedRaw)
        let focusedWin: AXUIElement? = (fwErr == .success) ? (focusedRaw as! AXUIElement) : nil
        return windows.compactMap { win -> WindowInfo? in
            let title = ((try? copyAttr(win, kAXTitleAttribute)) as? String) ?? ""
            let pos = axPoint(win) ?? .zero
            let size = axSize(win) ?? .zero
            let minimized = ((try? copyAttr(win, kAXMinimizedAttribute)) as? Bool) ?? false
            let focused = focusedWin.map { CFEqual($0, win) } ?? false
            var wid: CGWindowID = 0
            _ = _AXUIElementGetWindow(win, &wid)
            return WindowInfo(
                element: win,
                id: wid,
                title: title,
                bounds: CGRect(origin: pos, size: size),
                minimized: minimized,
                focused: focused
            )
        }
    }

    // MARK: - Snapshot

    struct SerializedElement {
        let ref: String
        let role: String
        let subrole: String?
        let roleDescription: String?
        let title: String?
        let value: String?
        let description: String?
        let bounds: CGRect?
        let actions: [String]
        let enabled: Bool
        let focused: Bool
        let selected: Bool?
        let childrenCount: Int

        func toDict() -> [String: Any?] {
            var out: [String: Any?] = [
                "ref": ref,
                "role": role,
                "enabled": enabled,
                "focused": focused,
                "actions": actions,
                "children_count": childrenCount,
            ]
            if let v = subrole { out["subrole"] = v }
            if let v = roleDescription { out["role_description"] = v }
            if let v = title { out["title"] = v }
            if let v = value { out["value"] = v }
            if let v = description { out["description"] = v }
            if let s = selected { out["selected"] = s }
            if let b = bounds {
                out["bounds"] = [
                    "x": Double(b.origin.x),
                    "y": Double(b.origin.y),
                    "w": Double(b.size.width),
                    "h": Double(b.size.height),
                ]
            }
            return out
        }
    }

    struct SnapshotResult {
        let snapshotId: String
        let app: NSRunningApplication
        let windowId: CGWindowID?
        let windowTitle: String?
        let windowBounds: CGRect?
        let elements: [SerializedElement]
    }

    static func snapshot(
        bundle: String?,
        pid: pid_t?,
        windowId: CGWindowID?,
        depth: Int,
        interactiveOnly: Bool,
        store: ElementStore
    ) throws -> SnapshotResult {
        guard isTrusted(prompt: false) else { throw CUError.axDenied() }

        let app = try resolveApp(bundle: bundle, pid: pid)
        setEnhancedUI(app, on: true)

        let wins = try windows(of: app)
        guard !wins.isEmpty else {
            throw CUError.internalError("App \(app.localizedName ?? "?") has no AX windows (is it minimized, or does it hide its AX tree?).")
        }
        let target: WindowInfo = {
            if let wid = windowId, let m = wins.first(where: { $0.id == wid }) { return m }
            return wins.first(where: { $0.focused }) ?? wins[0]
        }()

        let snapId = store.beginSnapshot()
        var out: [SerializedElement] = []
        walk(target.element, depth: depth, maxDepth: depth, interactiveOnly: interactiveOnly,
             pid: app.processIdentifier, snapId: snapId, store: store, out: &out)

        return SnapshotResult(
            snapshotId: snapId,
            app: app,
            windowId: target.id,
            windowTitle: target.title,
            windowBounds: target.bounds,
            elements: out
        )
    }

    private static func walk(
        _ el: AXUIElement,
        depth: Int,
        maxDepth: Int,
        interactiveOnly: Bool,
        pid: pid_t,
        snapId: String,
        store: ElementStore,
        out: inout [SerializedElement]
    ) {
        let role = (try? copyAttr(el, kAXRoleAttribute) as? String) ?? ""
        let actions = copyActionNames(el)
        let isInteractive = !actions.isEmpty || interactiveRoles.contains(role)

        let children = (try? copyAttr(el, kAXChildrenAttribute) as? [AXUIElement]) ?? []

        if !interactiveOnly || isInteractive {
            let subrole = (try? copyAttr(el, kAXSubroleAttribute)) as? String
            let roleDesc = (try? copyAttr(el, kAXRoleDescriptionAttribute)) as? String
            // Many apps (Calculator, toolbar buttons) leave kAXTitleAttribute
            // empty and put the label in kAXLabelValueAttribute or kAXTitleUIElement.
            // Try title → titleUIElement → label → description → help, in order,
            // and collapse them into one visible `title` field so LLMs have a
            // single stable name.
            let title: String? = {
                if let s = (try? copyAttr(el, kAXTitleAttribute)) as? String, !s.isEmpty { return s }
                if let t = (try? copyAttr(el, kAXTitleUIElementAttribute)) {
                    let titleEl = t as! AXUIElement
                    if let s = (try? copyAttr(titleEl, kAXValueAttribute)) as? String, !s.isEmpty { return s }
                }
                if let s = (try? copyAttr(el, "AXLabelValue")) as? String, !s.isEmpty { return s }
                return nil
            }()
            let value = readValueString(el)
            let description = ((try? copyAttr(el, kAXDescriptionAttribute)) as? String)
                ?? ((try? copyAttr(el, kAXHelpAttribute)) as? String)
            let enabled = ((try? copyAttr(el, kAXEnabledAttribute)) as? Bool) ?? true
            let focused = ((try? copyAttr(el, kAXFocusedAttribute)) as? Bool) ?? false
            let selected = ((try? copyAttr(el, kAXSelectedAttribute)) as? Bool)

            let bounds = boundsRect(el)

            let ref = store.register(el, snapshotId: snapId, pid: pid)
            out.append(SerializedElement(
                ref: ref, role: role, subrole: subrole, roleDescription: roleDesc,
                title: title.flatMap(nonEmpty),
                value: value.flatMap(nonEmpty),
                description: description.flatMap(nonEmpty),
                bounds: bounds,
                actions: actions, enabled: enabled, focused: focused, selected: selected,
                childrenCount: children.count
            ))
        }

        if depth > 0 {
            for child in children {
                walk(child, depth: depth - 1, maxDepth: maxDepth,
                     interactiveOnly: interactiveOnly, pid: pid, snapId: snapId,
                     store: store, out: &out)
            }
        }
    }

    private static let interactiveRoles: Set<String> = [
        kAXButtonRole, kAXCheckBoxRole, kAXRadioButtonRole, kAXPopUpButtonRole,
        kAXMenuButtonRole, kAXMenuItemRole,
        // "AXTab" / "AXLink" have no header constants on macOS — use string literals.
        "AXTab", "AXLink",
        kAXTextFieldRole, kAXTextAreaRole, kAXComboBoxRole, kAXSliderRole,
        kAXIncrementorRole, kAXDisclosureTriangleRole, kAXCellRole, kAXRowRole,
    ]

    // MARK: - Actions (click / type / press / scroll / raise)

    static func click(ref: String, store: ElementStore, showCursor: Bool = true) throws {
        let entry = try resolveRef(ref, store: store)
        let actions = copyActionNames(entry.element)
        let center = boundsRect(entry.element).map { CGPoint(x: $0.midX, y: $0.midY) }
        let shouldRenderLens = showCursor && isTargetForeground(element: entry.element, pid: entry.pid)
        if shouldRenderLens, let c = center { LensOverlay.shared.showAt(axPoint: c) }
        defer { if shouldRenderLens { LensOverlay.shared.hide() } }
        // Preferred action order matches how Codex's service binary looks up actions.
        for a in [kAXPressAction, kAXPickAction, kAXConfirmAction] where actions.contains(a as String) {
            let err = AXUIElementPerformAction(entry.element, a as CFString)
            try throwIfAXError(err, context: "performing \(a)", ref: ref)
            if shouldRenderLens { LensOverlay.shared.clickPulse() }
            return
        }
        throw CUError.actionUnsupported("click (no AXPress/AXPick/AXConfirm on element)")
    }

    static func type(ref: String, text: String, replace: Bool, store: ElementStore, showCursor: Bool = true) throws {
        let entry = try resolveRef(ref, store: store)
        let center = boundsRect(entry.element).map { CGPoint(x: $0.midX, y: $0.midY) }
        let shouldRenderLens = showCursor && isTargetForeground(element: entry.element, pid: entry.pid)
        if shouldRenderLens, let c = center {
            LensOverlay.shared.showAt(axPoint: c, slideMs: 140)
            LensOverlay.shared.typeBadge()
        }
        defer { if shouldRenderLens { LensOverlay.shared.hide() } }

        // Focus the element first so Cmd-Z etc. land correctly.
        _ = AXUIElementSetAttributeValue(entry.element, kAXFocusedAttribute as CFString, kCFBooleanTrue)

        if replace {
            let err = AXUIElementSetAttributeValue(entry.element, kAXValueAttribute as CFString, text as CFString)
            try throwIfAXError(err, context: "setting AXValue", ref: ref)
            return
        }

        // Insert at current selection using kAXSelectedTextAttribute if supported,
        // otherwise append to kAXValue.
        var settable: DarwinBoolean = false
        let q = AXUIElementIsAttributeSettable(entry.element, kAXSelectedTextAttribute as CFString, &settable)
        if q == .success, settable.boolValue {
            let err = AXUIElementSetAttributeValue(entry.element, kAXSelectedTextAttribute as CFString, text as CFString)
            try throwIfAXError(err, context: "inserting at selection", ref: ref)
            return
        }
        // Fallback: append.
        let existing = ((try? copyAttr(entry.element, kAXValueAttribute)) as? String) ?? ""
        let err = AXUIElementSetAttributeValue(entry.element, kAXValueAttribute as CFString, (existing + text) as CFString)
        try throwIfAXError(err, context: "appending to AXValue", ref: ref)
    }

    static func press(ref: String, key: String, store: ElementStore, showCursor: Bool = true) throws {
        let entry = try resolveRef(ref, store: store)
        let center = boundsRect(entry.element).map { CGPoint(x: $0.midX, y: $0.midY) }
        let shouldRenderLens = showCursor && isTargetForeground(element: entry.element, pid: entry.pid)
        if shouldRenderLens, let c = center { LensOverlay.shared.showAt(axPoint: c) }
        defer { if shouldRenderLens { LensOverlay.shared.hide() } }
        let actions = copyActionNames(entry.element)
        let mapped: String
        switch key.lowercased() {
        case "enter", "return": mapped = kAXConfirmAction as String
        case "escape", "esc": mapped = kAXCancelAction as String
        case "space":
            // Press is the nearest AX equivalent of space for buttons.
            mapped = kAXPressAction as String
        case "increment", "up":
            mapped = kAXIncrementAction as String
        case "decrement", "down":
            mapped = kAXDecrementAction as String
        case "showmenu", "menu":
            mapped = kAXShowMenuAction as String
        default:
            throw CUError.actionUnsupported("press \(key) (only Enter/Escape/Space/Increment/Decrement/ShowMenu are supported over AX in v1)")
        }
        guard actions.contains(mapped) else {
            throw CUError.actionUnsupported("press \(key) → \(mapped) not on element")
        }
        let err = AXUIElementPerformAction(entry.element, mapped as CFString)
        try throwIfAXError(err, context: "performing \(mapped)", ref: ref)
        if shouldRenderLens { LensOverlay.shared.clickPulse() }
    }

    static func scroll(ref: String, direction: String, pages: Int, store: ElementStore, showCursor: Bool = true) throws {
        let entry = try resolveRef(ref, store: store)
        let center = boundsRect(entry.element).map { CGPoint(x: $0.midX, y: $0.midY) }
        let shouldRenderLens = showCursor && isTargetForeground(element: entry.element, pid: entry.pid)
        if shouldRenderLens, let c = center {
            LensOverlay.shared.showAt(axPoint: c, slideMs: 140)
            LensOverlay.shared.scrollBadge(direction: direction)
        }
        defer { if shouldRenderLens { LensOverlay.shared.hide() } }
        let action: String
        switch direction.lowercased() {
        case "up": action = "AXScrollUpByPage"
        case "down": action = "AXScrollDownByPage"
        case "left": action = "AXScrollLeftByPage"
        case "right": action = "AXScrollRightByPage"
        default: throw CUError.invalidArg("direction must be up|down|left|right")
        }
        let actions = copyActionNames(entry.element)
        guard actions.contains(action) else {
            throw CUError.actionUnsupported("\(action) not available on element (ref points at an unscrollable element — snap the parent ScrollArea)")
        }
        for _ in 0..<max(1, pages) {
            let err = AXUIElementPerformAction(entry.element, action as CFString)
            try throwIfAXError(err, context: "performing \(action)", ref: ref)
            if shouldRenderLens { LensOverlay.shared.clickPulse() }
        }
    }

    static func raise(bundle: String?, pid: pid_t?, windowId: CGWindowID?) throws {
        let app = try resolveApp(bundle: bundle, pid: pid)
        let wins = try windows(of: app)
        let target: WindowInfo = {
            if let wid = windowId, let m = wins.first(where: { $0.id == wid }) { return m }
            return wins.first(where: { $0.focused }) ?? wins.first!
        }()
        let err = AXUIElementPerformAction(target.element, kAXRaiseAction as CFString)
        try throwIfAXError(err, context: "raising window", ref: "(window \(target.id))")
    }

    // MARK: - Visibility gating
    //
    // The lens overlay is a visual-feedback affordance. It must NEVER appear
    // when the user is working in another app — a floating ring over their
    // current window would be intrusive noise. So every action asks this
    // gate first; if the target isn't genuinely in front of the user, we
    // perform the AX action silently (matching Codex's background behaviour).
    //
    // "In front of the user" means:
    //   1. The target app is the frontmost application.
    //   2. The element lives under that app's focused window (not a minimised
    //      or background window of the same app).
    //   3. That window is on the user's current Space (the AX-reported bounds
    //      are on-screen).
    static func isTargetForeground(element: AXUIElement, pid: pid_t) -> Bool {
        guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else { return false }

        // Walk up to the enclosing window element.
        var cursor: AXUIElement? = element
        var window: AXUIElement?
        for _ in 0..<32 { // depth guard against cycles
            guard let cur = cursor else { break }
            let role = (try? copyAttr(cur, kAXRoleAttribute)) as? String
            if role == (kAXWindowRole as String) { window = cur; break }
            var raw: CFTypeRef?
            let err = AXUIElementCopyAttributeValue(cur, kAXParentAttribute as CFString, &raw)
            if err == .success, let parent = raw { cursor = (parent as! AXUIElement) } else { break }
        }
        guard let win = window else { return false }

        // Compare against the app's focused window. Some apps (notably
        // browsers with side panels) may not set focus correctly; in that
        // case we accept any non-minimised window bound to a real Space.
        let appEl = AXUIElementCreateApplication(pid)
        var raw: CFTypeRef?
        let ferr = AXUIElementCopyAttributeValue(appEl, kAXFocusedWindowAttribute as CFString, &raw)
        if ferr == .success, let focusedAny = raw {
            let focused = focusedAny as! AXUIElement
            if !CFEqual(win, focused) { return false }
        }

        // Minimised / off-screen guard.
        if let minimised = ((try? copyAttr(win, kAXMinimizedAttribute)) as? Bool), minimised { return false }

        // Space check: CGWindowID of zero means the window is not drawable on
        // the current Space (e.g. collapsed Finder desktop). Skip.
        var wid: CGWindowID = 0
        _ = _AXUIElementGetWindow(win, &wid)
        if wid == 0 { return false }

        return true
    }

    // MARK: - Enhanced UI toggle
    //
    // Electron/Chromium lazily populate their AX tree. Setting
    // AXEnhancedUserInterface=true forces the full tree. We restore the
    // previous value on daemon shutdown.
    private static var enhancedOriginal: [pid_t: Bool] = [:]
    private static let enhancedLock = NSLock()

    static func setEnhancedUI(_ app: NSRunningApplication, on: Bool) {
        enhancedLock.lock(); defer { enhancedLock.unlock() }
        let pid = app.processIdentifier
        let el = AXUIElementCreateApplication(pid)
        if on {
            if enhancedOriginal[pid] == nil {
                let prev = (try? copyAttr(el, "AXEnhancedUserInterface") as? Bool) ?? false
                enhancedOriginal[pid] = prev
            }
            _ = AXUIElementSetAttributeValue(el, "AXEnhancedUserInterface" as CFString, kCFBooleanTrue)
        } else {
            let prev = enhancedOriginal[pid] ?? false
            _ = AXUIElementSetAttributeValue(el, "AXEnhancedUserInterface" as CFString,
                                             prev ? kCFBooleanTrue : kCFBooleanFalse)
            enhancedOriginal.removeValue(forKey: pid)
        }
    }

    static func restoreAllEnhancedUI() {
        enhancedLock.lock()
        let snapshot = enhancedOriginal
        enhancedOriginal.removeAll()
        enhancedLock.unlock()
        for (pid, prev) in snapshot {
            let el = AXUIElementCreateApplication(pid)
            _ = AXUIElementSetAttributeValue(el, "AXEnhancedUserInterface" as CFString,
                                             prev ? kCFBooleanTrue : kCFBooleanFalse)
        }
    }

    // MARK: - Helpers

    private static func resolveRef(_ ref: String, store: ElementStore) throws -> ElementStore.Entry {
        guard let entry = store.resolve(ref) else { throw CUError.elementNotFound(ref) }
        // Cheap liveness check.
        var raw: CFTypeRef?
        let err = AXUIElementCopyAttributeValue(entry.element, kAXRoleAttribute as CFString, &raw)
        if err == .invalidUIElement { throw CUError.refStale(ref) }
        return entry
    }

    static func copyAttr(_ el: AXUIElement, _ name: String) throws -> Any? {
        var raw: CFTypeRef?
        let err = AXUIElementCopyAttributeValue(el, name as CFString, &raw)
        switch err {
        case .success: return raw
        case .noValue, .attributeUnsupported: return nil
        case .apiDisabled: throw CUError.axDenied()
        default: return nil
        }
    }

    static func copyActionNames(_ el: AXUIElement) -> [String] {
        var raw: CFArray?
        let err = AXUIElementCopyActionNames(el, &raw)
        guard err == .success, let arr = raw as? [String] else { return [] }
        return arr
    }

    static func axPoint(_ el: AXUIElement) -> CGPoint? {
        guard let v = try? copyAttr(el, kAXPositionAttribute) else { return nil }
        let val = v as! AXValue
        var p = CGPoint.zero
        if AXValueGetValue(val, .cgPoint, &p) { return p }
        return nil
    }

    static func axSize(_ el: AXUIElement) -> CGSize? {
        guard let v = try? copyAttr(el, kAXSizeAttribute) else { return nil }
        let val = v as! AXValue
        var s = CGSize.zero
        if AXValueGetValue(val, .cgSize, &s) { return s }
        return nil
    }

    static func boundsRect(_ el: AXUIElement) -> CGRect? {
        if let p = axPoint(el), let s = axSize(el) {
            return CGRect(origin: p, size: s)
        }
        return nil
    }

    private static func readValueString(_ el: AXUIElement) -> String? {
        if let s = try? copyAttr(el, kAXValueAttribute) as? String { return s }
        if let n = try? copyAttr(el, kAXValueAttribute) as? NSNumber { return n.stringValue }
        return nil
    }

    private static func nonEmpty(_ s: String) -> String? { s.isEmpty ? nil : s }

    private static func throwIfAXError(_ err: AXError, context: String, ref: String) throws {
        switch err {
        case .success: return
        case .invalidUIElement: throw CUError.refStale(ref)
        case .actionUnsupported, .attributeUnsupported: throw CUError.actionUnsupported(context)
        case .apiDisabled: throw CUError.axDenied()
        default: throw CUError.axFailure(err, context: context)
        }
    }
}

// Private CoreGraphics SPI present since 10.0; provides the CGWindowID for
// an AXUIElement window so we can cross-reference with ScreenCaptureKit / CGWindowList.
@_silgen_name("_AXUIElementGetWindow")
func _AXUIElementGetWindow(_ element: AXUIElement, _ idOut: UnsafeMutablePointer<CGWindowID>) -> AXError
