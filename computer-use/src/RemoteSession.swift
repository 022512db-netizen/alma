import AppKit
import ApplicationServices
import CoreGraphics
import Foundation

/// What a phone driving this Mac needs to know beyond the picture.
///
/// - The pointer: in the phone's mouse mode the phone draws the pointer
///   itself, where the finger put it, at once. The Mac's own cursor is then
///   hidden, or the picture shows a second one trailing behind by the
///   video's delay — and the user aims with the wrong one.
/// - The keyboard focus: whether it is in something that takes text, so
///   the phone can raise its keyboard on its own when a field is clicked
///   (and put it away again), the way remote-desktop apps do.
enum RemoteSession {

    // MARK: - Cursor

    private static let cursorLock = NSLock()
    private static var cursorHidden = false
    private static var cursorDeadline: DispatchWorkItem?
    /// A hide lasts this long unless renewed: the app renews it while the
    /// phone is in mouse mode, so a phone or app that goes away without
    /// saying so never leaves the Mac without a cursor.
    private static let cursorLease: TimeInterval = 6

    static func setCursorHidden(_ hidden: Bool) {
        let apply = {
            cursorLock.lock(); defer { cursorLock.unlock() }
            cursorDeadline?.cancel()
            cursorDeadline = nil
            if hidden {
                if !cursorHidden {
                    allowCursorChangesInBackground()
                    CGDisplayHideCursor(CGMainDisplayID())
                    cursorHidden = true
                }
                let expire = DispatchWorkItem { setCursorHidden(false) }
                cursorDeadline = expire
                DispatchQueue.main.asyncAfter(deadline: .now() + cursorLease, execute: expire)
            } else if cursorHidden {
                CGDisplayShowCursor(CGMainDisplayID())
                cursorHidden = false
            }
        }
        if Thread.isMainThread { apply() } else { DispatchQueue.main.sync(execute: apply) }
    }

    /// A background process may hide the cursor only with this set on its
    /// window-server connection (otherwise the call is ignored).
    private static func allowCursorChangesInBackground() {
        typealias MainConnection = @convention(c) () -> Int32
        typealias SetProperty = @convention(c) (Int32, Int32, CFString, CFTypeRef) -> Int32
        let h = dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", RTLD_NOW)
        guard let h,
              let mainSym = dlsym(h, "_CGSDefaultConnection"),
              let setSym = dlsym(h, "CGSSetConnectionProperty")
        else { return }
        let cid = unsafeBitCast(mainSym, to: MainConnection.self)()
        _ = unsafeBitCast(setSym, to: SetProperty.self)(cid, cid, "SetsCursorInBackground" as CFString, kCFBooleanTrue)
    }

    // MARK: - Keyboard focus

    struct Focus {
        /// The focused element takes typed text.
        var editable: Bool
        /// …and it is a password field.
        var secure: Bool
    }

    private static let textRoles: Set<String> = [
        kAXTextFieldRole as String, kAXTextAreaRole as String, kAXComboBoxRole as String,
        "AXSearchField",
    ]

    /// Where the keyboard goes now. Asks Accessibility for the focused
    /// element and whether it is text-like; a slow app answers "no".
    static func focus() -> Focus {
        if LockScreen.isLocked { return Focus(editable: true, secure: true) }
        let system = AXUIElementCreateSystemWide()
        AXUIElementSetMessagingTimeout(system, 0.25)
        var raw: CFTypeRef?
        guard AXUIElementCopyAttributeValue(system, kAXFocusedUIElementAttribute as CFString, &raw) == .success,
              let raw, CFGetTypeID(raw) == AXUIElementGetTypeID()
        else { return Focus(editable: false, secure: false) }
        let el = raw as! AXUIElement
        AXUIElementSetMessagingTimeout(el, 0.25)
        let role = string(el, kAXRoleAttribute)
        let subrole = string(el, kAXSubroleAttribute)
        let secure = subrole == (kAXSecureTextFieldSubrole as String)
        if secure { return Focus(editable: true, secure: true) }
        if let role, textRoles.contains(role) {
            // A read-only text area (a log, a label) is not somewhere to type.
            var settable: DarwinBoolean = false
            if AXUIElementIsAttributeSettable(el, kAXValueAttribute as CFString, &settable) == .success, !settable.boolValue,
               role == (kAXTextAreaRole as String), !hasEditableAncestor(el) {
                // Terminals and code editors report their text area's value
                // as read-only but take keys; a caret says they do.
                return Focus(editable: hasCaret(el), secure: false)
            }
            return Focus(editable: true, secure: false)
        }
        // Web content: a contenteditable region (Docs, Notion, a chat box)
        // marks its parts with an editable ancestor.
        if hasEditableAncestor(el) { return Focus(editable: true, secure: false) }
        return Focus(editable: false, secure: false)
    }

    private static func string(_ el: AXUIElement, _ attr: String) -> String? {
        var v: CFTypeRef?
        guard AXUIElementCopyAttributeValue(el, attr as CFString, &v) == .success else { return nil }
        return v as? String
    }

    private static func hasEditableAncestor(_ el: AXUIElement) -> Bool {
        var v: CFTypeRef?
        return AXUIElementCopyAttributeValue(el, "AXEditableAncestor" as CFString, &v) == .success && v != nil
    }

    private static func hasCaret(_ el: AXUIElement) -> Bool {
        var v: CFTypeRef?
        return AXUIElementCopyAttributeValue(el, kAXSelectedTextRangeAttribute as CFString, &v) == .success && v != nil
    }
}
