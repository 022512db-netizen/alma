// Probe whether AXManualAccessibility + AXEnhancedUserInterface wake up
// a target app's AX tree. Samples the tree at t=0 (baseline), then flips
// the two "special bits" on the application element, then re-samples at
// t = 0, 200ms, 500ms, 1s, 2s. Prints tree-size counters for each stage.
//
// Usage:   swift probe-ax-bit.swift <pid>
// Example: swift probe-ax-bit.swift 24291    # WeChat on this machine
//
// Requires: the running terminal / IDE already has Accessibility permission
// (System Settings → Privacy & Security → Accessibility).

import AppKit
import ApplicationServices
import Foundation

guard CommandLine.arguments.count == 2, let pid = pid_t(CommandLine.arguments[1]) else {
    FileHandle.standardError.write(Data("usage: probe-ax-bit.swift <pid>\n".utf8))
    exit(2)
}

let axEnhanced = "AXEnhancedUserInterface"
let axManual = "AXManualAccessibility"
let app = AXUIElementCreateApplication(pid)

func copyAttr<T>(_ el: AXUIElement, _ name: String, _: T.Type) -> T? {
    var raw: CFTypeRef?
    let err = AXUIElementCopyAttributeValue(el, name as CFString, &raw)
    guard err == .success else { return nil }
    return raw as? T
}

func readBit(_ name: String) -> String {
    var raw: CFTypeRef?
    let err = AXUIElementCopyAttributeValue(app, name as CFString, &raw)
    if err != .success { return "err(\(err.rawValue))" }
    if let b = raw as? Bool { return b ? "true" : "false" }
    return "nonbool"
}

struct Counts {
    var rootChildren: Int = 0
    var windows: Int = 0
    var firstWindowChildren: Int = 0
    var totalDescendants: Int = 0
    var interactive: Int = 0
    var firstWindowTitle: String = "(none)"
}

let interactiveRoles: Set<String> = [
    "AXButton", "AXCheckBox", "AXRadioButton", "AXPopUpButton",
    "AXTextField", "AXTextArea", "AXSearchField", "AXComboBox",
    "AXLink", "AXMenuItem", "AXCell", "AXRow", "AXOutline",
    "AXSlider", "AXTable", "AXList",
]

func walk(_ el: AXUIElement, depth: Int, maxDepth: Int, counts: inout Counts) {
    if depth > maxDepth { return }
    counts.totalDescendants += 1
    if let role = copyAttr(el, kAXRoleAttribute as String, String.self),
       interactiveRoles.contains(role) {
        counts.interactive += 1
    }
    if let children = copyAttr(el, kAXChildrenAttribute as String, [AXUIElement].self) {
        for c in children { walk(c, depth: depth + 1, maxDepth: maxDepth, counts: &counts) }
    }
}

func sample(label: String) {
    var c = Counts()
    if let children = copyAttr(app, kAXChildrenAttribute as String, [AXUIElement].self) {
        c.rootChildren = children.count
    }
    if let wins = copyAttr(app, kAXWindowsAttribute as String, [AXUIElement].self) {
        c.windows = wins.count
        if let first = wins.first {
            c.firstWindowTitle = copyAttr(first, kAXTitleAttribute as String, String.self) ?? ""
            if let wc = copyAttr(first, kAXChildrenAttribute as String, [AXUIElement].self) {
                c.firstWindowChildren = wc.count
            }
            walk(first, depth: 0, maxDepth: 12, counts: &c)
        }
    }
    let title = c.firstWindowTitle.isEmpty ? "(empty)" : c.firstWindowTitle
    let pad = label.padding(toLength: 14, withPad: " ", startingAt: 0)
    print("[\(pad)] rootChildren=\(c.rootChildren)  windows=\(c.windows)  win0Children=\(c.firstWindowChildren)  descendants=\(c.totalDescendants)  interactive=\(c.interactive)  win0Title=\(title)")
}

print("probing pid=\(pid) (\(NSRunningApplication(processIdentifier: pid)?.localizedName ?? "?"))")
print("before: AXEnhancedUserInterface=\(readBit(axEnhanced))  AXManualAccessibility=\(readBit(axManual))")

sample(label: "baseline")

// Flip both bits.
let e1 = AXUIElementSetAttributeValue(app, axEnhanced as CFString, kCFBooleanTrue)
let e2 = AXUIElementSetAttributeValue(app, axManual as CFString, kCFBooleanTrue)
print("set Enhanced=\(e1.rawValue)  Manual=\(e2.rawValue)")
print("after-set: AXEnhancedUserInterface=\(readBit(axEnhanced))  AXManualAccessibility=\(readBit(axManual))")

for ms in [0, 200, 500, 1000, 2000] {
    if ms > 0 { Thread.sleep(forTimeInterval: Double(ms) / 1000.0) }
    sample(label: "after+\(ms)ms")
}

// Restore.
_ = AXUIElementSetAttributeValue(app, axEnhanced as CFString, kCFBooleanFalse)
_ = AXUIElementSetAttributeValue(app, axManual as CFString, kCFBooleanFalse)
print("restored both bits to false")
