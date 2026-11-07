import AppKit
import ApplicationServices
import Foundation

let TEXT_BUDGET = 8000
let MAX_DEPTH = 30
let MAX_CHILDREN_PER_NODE = 80

func axStringAttr(_ el: AXUIElement, _ name: String) -> String? {
    var v: AnyObject?
    let r = AXUIElementCopyAttributeValue(el, name as CFString, &v)
    if r != .success { return nil }
    if let s = v as? String { return s }
    if let u = v as? URL { return u.absoluteString }
    return nil
}

func axChildren(_ el: AXUIElement) -> [AXUIElement] {
    var v: AnyObject?
    let r = AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &v)
    if r != .success { return [] }
    return (v as? [AXUIElement]) ?? []
}

func axElementAttr(_ el: AXUIElement, _ name: String) -> AXUIElement? {
    var v: AnyObject?
    let r = AXUIElementCopyAttributeValue(el, name as CFString, &v)
    if r != .success { return nil }
    return (v as! AXUIElement?)
}

func nodeText(_ el: AXUIElement) -> String? {
    if let v = axStringAttr(el, kAXValueAttribute as String), !v.isEmpty { return v }
    if let t = axStringAttr(el, kAXTitleAttribute as String), !t.isEmpty { return t }
    if let d = axStringAttr(el, kAXDescriptionAttribute as String), !d.isEmpty { return d }
    return nil
}

func walk(_ el: AXUIElement, depth: Int, budget: inout Int, out: inout [String]) {
    if budget <= 0 { return }
    if depth > MAX_DEPTH { return }

    if let txt = nodeText(el) {
        let squeezed = txt.replacingOccurrences(of: "\t", with: " ")
        let take = min(squeezed.count, budget)
        if take > 0 {
            out.append(String(squeezed.prefix(take)))
            budget -= take
            if budget <= 0 { return }
        }
    }

    let children = axChildren(el)
    for (i, c) in children.enumerated() {
        if i >= MAX_CHILDREN_PER_NODE { break }
        walk(c, depth: depth + 1, budget: &budget, out: &out)
        if budget <= 0 { return }
    }
}

func jsonEscape(_ s: String) -> String {
    var out = ""
    for ch in s.unicodeScalars {
        switch ch {
        case "\\": out += "\\\\"
        case "\"":  out += "\\\""
        case "\n":  out += "\\n"
        case "\r":  out += "\\r"
        case "\t":  out += "\\t"
        case let c where c.value < 0x20:
            out += String(format: "\\u%04x", c.value)
        default:
            out.unicodeScalars.append(ch)
        }
    }
    return out
}

// ─── front mode ───
// Uses NSWorkspace (not AppleScript) for speed — returns in <20ms typically.
// Pulls selected text from the focused element if AX trust is granted.
func modeFront() {
    guard let front = NSWorkspace.shared.frontmostApplication else {
        print("{\"ok\":false,\"reason\":\"no_frontmost\"}")
        exit(0)
    }
    let pid = front.processIdentifier
    let appName = front.localizedName ?? ""
    let bundleId = front.bundleIdentifier ?? ""
    let appPath = front.bundleURL?.path ?? ""

    let appEl = AXUIElementCreateApplication(pid)
    var windowTitle = ""
    var focusedValue = ""
    var selectedText = ""

    if let win = axElementAttr(appEl, kAXFocusedWindowAttribute as String) {
        windowTitle = axStringAttr(win, kAXTitleAttribute as String) ?? ""
        if let focused = axElementAttr(win, kAXFocusedUIElementAttribute as String) {
            if let v = axStringAttr(focused, kAXValueAttribute as String), !v.isEmpty {
                focusedValue = String(v.prefix(2000))
            }
            if let s = axStringAttr(focused, kAXSelectedTextAttribute as String), !s.isEmpty {
                selectedText = s
            }
        }
    }

    print("{\"ok\":true,\"pid\":" + String(pid) +
          ",\"appName\":\"" + jsonEscape(appName) +
          "\",\"bundleId\":\"" + jsonEscape(bundleId) +
          "\",\"appPath\":\"" + jsonEscape(appPath) +
          "\",\"windowTitle\":\"" + jsonEscape(windowTitle) +
          "\",\"focusedValue\":\"" + jsonEscape(focusedValue) +
          "\",\"selectedText\":\"" + jsonEscape(selectedText) +
          "\"}")
}

// ─── traverse mode (flat text) ───
func modeTraverse(pid: pid_t) {
    let appEl = AXUIElementCreateApplication(pid)
    guard let window = axElementAttr(appEl, kAXFocusedWindowAttribute as String) else {
        print("{\"ok\":false,\"reason\":\"no_focused_window\"}")
        exit(0)
    }

    let windowTitle = axStringAttr(window, kAXTitleAttribute as String) ?? ""

    var budget = TEXT_BUDGET
    var lines: [String] = []
    walk(window, depth: 0, budget: &budget, out: &lines)
    let truncated = budget <= 0
    let text = lines.joined(separator: "\n")

    print("{\"ok\":true,\"windowTitle\":\"" + jsonEscape(windowTitle) +
          "\",\"text\":\"" + jsonEscape(text) +
          "\",\"truncated\":" + (truncated ? "true" : "false") + "}")
}

// ─── traverse-tree mode ───
// Emits a flat list of {role, text, url?, depth} for each text-bearing node.
// TS parsers can filter/group these by role or path for per-app cleanup.

let MAX_NODES = 400
let MAX_TEXT_PER_NODE = 800

func walkTree(_ el: AXUIElement, depth: Int, nodes: inout [String], count: inout Int) {
    if count >= MAX_NODES { return }
    if depth > MAX_DEPTH { return }

    let role = axStringAttr(el, kAXRoleAttribute as String) ?? ""
    var text: String? = nil
    if let v = axStringAttr(el, kAXValueAttribute as String), !v.isEmpty {
        text = v
    } else if let t = axStringAttr(el, kAXTitleAttribute as String), !t.isEmpty {
        text = t
    } else if let d = axStringAttr(el, kAXDescriptionAttribute as String), !d.isEmpty {
        text = d
    }

    if let rawText = text, !rawText.isEmpty {
        let trimmed = String(rawText.prefix(MAX_TEXT_PER_NODE))
        let url = axStringAttr(el, "AXURL")
        var entry = "{\"role\":\"" + jsonEscape(role) +
                    "\",\"depth\":" + String(depth) +
                    ",\"text\":\"" + jsonEscape(trimmed) + "\""
        if let u = url, !u.isEmpty {
            entry += ",\"url\":\"" + jsonEscape(u) + "\""
        }
        entry += "}"
        nodes.append(entry)
        count += 1
        if count >= MAX_NODES { return }
    }

    let children = axChildren(el)
    for (i, c) in children.enumerated() {
        if i >= MAX_CHILDREN_PER_NODE { break }
        walkTree(c, depth: depth + 1, nodes: &nodes, count: &count)
        if count >= MAX_NODES { return }
    }
}

func modeTraverseTree(pid: pid_t) {
    let appEl = AXUIElementCreateApplication(pid)
    guard let window = axElementAttr(appEl, kAXFocusedWindowAttribute as String) else {
        print("{\"ok\":false,\"reason\":\"no_focused_window\"}")
        exit(0)
    }
    let windowTitle = axStringAttr(window, kAXTitleAttribute as String) ?? ""

    var nodes: [String] = []
    var count = 0
    walkTree(window, depth: 0, nodes: &nodes, count: &count)
    let truncated = count >= MAX_NODES

    var out = "{\"ok\":true,\"windowTitle\":\"" + jsonEscape(windowTitle) + "\",\"nodes\":["
    out += nodes.joined(separator: ",")
    out += "],\"truncated\":" + (truncated ? "true" : "false") + "}"
    print(out)
}

// ─── daemon mode ───
// Read newline-delimited JSON requests from stdin; write responses to
// stdout. Each request: {"id":"...","type":"front|traverse|traverse-tree|ping","pid":1234}
// Each response: {"id":"...","ok":true,"result":{...}} or {"id":"...","ok":false,"error":"..."}
//
// This is the long-lived subprocess managed by focusedWindowDaemon.ts
// on the Node side. Keeping it simple: one request at a time, no
// concurrency, no restart logic (Node respawns on exit).

struct DaemonResponse {
    let id: String
    let payload: String
}

func writeResponse(_ id: String, _ payload: String) {
    // Include a sentinel prefix so Node can resync if stdout is
    // interleaved with stray prints.
    let line = "<<LB>>{\"id\":\"" + jsonEscape(id) + "\"," + payload + "}\n"
    FileHandle.standardOutput.write(line.data(using: .utf8) ?? Data())
}

func handleFront(id: String) {
    guard let front = NSWorkspace.shared.frontmostApplication else {
        writeResponse(id, "\"ok\":false,\"error\":\"no_frontmost\"")
        return
    }
    let pid = front.processIdentifier
    let appName = front.localizedName ?? ""
    let bundleId = front.bundleIdentifier ?? ""
    let appPath = front.bundleURL?.path ?? ""

    let appEl = AXUIElementCreateApplication(pid)
    var windowTitle = ""
    var focusedValue = ""
    var selectedText = ""

    if let win = axElementAttr(appEl, kAXFocusedWindowAttribute as String) {
        windowTitle = axStringAttr(win, kAXTitleAttribute as String) ?? ""
        if let focused = axElementAttr(win, kAXFocusedUIElementAttribute as String) {
            if let v = axStringAttr(focused, kAXValueAttribute as String), !v.isEmpty {
                focusedValue = String(v.prefix(2000))
            }
            if let s = axStringAttr(focused, kAXSelectedTextAttribute as String), !s.isEmpty {
                selectedText = s
            }
        }
    }

    let payload = "\"ok\":true,\"result\":{\"pid\":" + String(pid) +
        ",\"appName\":\"" + jsonEscape(appName) +
        "\",\"bundleId\":\"" + jsonEscape(bundleId) +
        "\",\"appPath\":\"" + jsonEscape(appPath) +
        "\",\"windowTitle\":\"" + jsonEscape(windowTitle) +
        "\",\"focusedValue\":\"" + jsonEscape(focusedValue) +
        "\",\"selectedText\":\"" + jsonEscape(selectedText) + "\"}"
    writeResponse(id, payload)
}

func handleTraverse(id: String, pid: pid_t) {
    let appEl = AXUIElementCreateApplication(pid)
    guard let window = axElementAttr(appEl, kAXFocusedWindowAttribute as String) else {
        writeResponse(id, "\"ok\":false,\"error\":\"no_focused_window\"")
        return
    }
    let windowTitle = axStringAttr(window, kAXTitleAttribute as String) ?? ""
    var budget = TEXT_BUDGET
    var lines: [String] = []
    walk(window, depth: 0, budget: &budget, out: &lines)
    let truncated = budget <= 0
    let text = lines.joined(separator: "\n")

    let payload = "\"ok\":true,\"result\":{\"windowTitle\":\"" + jsonEscape(windowTitle) +
        "\",\"text\":\"" + jsonEscape(text) +
        "\",\"truncated\":" + (truncated ? "true" : "false") + "}"
    writeResponse(id, payload)
}

func handleTraverseTree(id: String, pid: pid_t) {
    let appEl = AXUIElementCreateApplication(pid)
    guard let window = axElementAttr(appEl, kAXFocusedWindowAttribute as String) else {
        writeResponse(id, "\"ok\":false,\"error\":\"no_focused_window\"")
        return
    }
    let windowTitle = axStringAttr(window, kAXTitleAttribute as String) ?? ""
    var nodes: [String] = []
    var count = 0
    walkTree(window, depth: 0, nodes: &nodes, count: &count)
    let truncated = count >= MAX_NODES
    var payload = "\"ok\":true,\"result\":{\"windowTitle\":\"" + jsonEscape(windowTitle) + "\",\"nodes\":["
    payload += nodes.joined(separator: ",")
    payload += "],\"truncated\":" + (truncated ? "true" : "false") + "}"
    writeResponse(id, payload)
}

func runDaemon() {
    writeResponse("_ready", "\"ok\":true,\"result\":{\"ready\":true}")
    while let raw = readLine(strippingNewline: true) {
        guard let data = raw.data(using: .utf8) else { continue }
        guard let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { continue }
        let id = (obj["id"] as? String) ?? ""
        let type = (obj["type"] as? String) ?? ""
        switch type {
        case "ping":
            writeResponse(id, "\"ok\":true,\"result\":{\"pong\":true}")
        case "front":
            handleFront(id: id)
        case "traverse":
            let pidVal = (obj["pid"] as? Int) ?? 0
            handleTraverse(id: id, pid: pid_t(pidVal))
        case "traverse-tree":
            let pidVal = (obj["pid"] as? Int) ?? 0
            handleTraverseTree(id: id, pid: pid_t(pidVal))
        default:
            writeResponse(id, "\"ok\":false,\"error\":\"unknown_type\"")
        }
    }
}

// ─── dispatch ───
let args = CommandLine.arguments
if args.count >= 2 && args[1] == "front" {
    modeFront()
} else if args.count >= 3 && args[1] == "traverse", let pid = pid_t(args[2]) {
    modeTraverse(pid: pid)
} else if args.count >= 3 && args[1] == "traverse-tree", let pid = pid_t(args[2]) {
    modeTraverseTree(pid: pid)
} else if args.count >= 2 && args[1] == "daemon" {
    runDaemon()
} else {
    fputs("usage: probe daemon | probe front | probe traverse <pid> | probe traverse-tree <pid>\n", stderr)
    exit(2)
}
