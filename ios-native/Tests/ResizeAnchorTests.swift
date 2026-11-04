// Rules for keeping a chat's place across a width change (iPhone Duo fold).
// Run: ios-native/scripts/test-resize-anchor.sh

import Foundation

var failures = 0
func check(_ cond: Bool, _ name: String, line: Int = #line) {
    if cond { print("ok   \(name)") } else { failures += 1; print("FAIL \(name) (line \(line))") }
}

/// The rules before this fix (fbf775f0), for the regression cases: only the
/// lazy stack's targets were known, the place was read at the moment of the
/// width change, and the follow could be turned on mid-settle.
struct LegacyAnchor {
    var visibleRows: [String] = []
    func target(following: Bool, order: (String) -> Int?) -> ResizeAnchor.Target {
        if following { return .end }
        return visibleRows.min { (order($0) ?? .max) < (order($1) ?? .max) }.map(ResizeAnchor.Target.row) ?? .none
    }
    func mayEngageFollow() -> Bool { true }
}

let messages = (0..<40).map { "m\($0)" }
let order: (String) -> Int? = { messages.firstIndex(of: $0) }
let t0 = Date(timeIntervalSince1970: 1_000_000)

// 1. A reader in the newest exchange (rows that are not lazy-stack targets).
do {
    var a = ResizeAnchor()
    a.headRows([], now: t0)
    a.tailRow("m31", visible: true, now: t0)
    a.tailRow("m32", visible: true, now: t0)
    let target = a.beginWidthChange(following: false, now: t0.addingTimeInterval(5), order: order)
    check(target == .row("m31"), "reader in the newest exchange keeps the row at the top")
    let legacy = LegacyAnchor(visibleRows: []).target(following: false, order: order)
    check(legacy == .none, "legacy: newest exchange is invisible to the anchor (bug reproduced)")
}

// 2. A frame that passes near the end mid-settle does not turn the follow on.
do {
    var a = ResizeAnchor()
    a.headRows(["m3", "m4"], now: t0)
    _ = a.beginWidthChange(following: false, now: t0.addingTimeInterval(5), order: order)
    check(!a.mayEngageFollow(t0.addingTimeInterval(5.2)), "no follow while the rows re-measure")
    check(a.mayEngageFollow(t0.addingTimeInterval(5 + ResizeAnchor.settle + 0.01)), "follow may engage again after settling")
    check(LegacyAnchor().mayEngageFollow(), "legacy: follow engages mid-settle (bug reproduced)")
}

// 3. The place is the one at rest, not the one the resize's own layout pass reported.
do {
    var a = ResizeAnchor()
    a.headRows(["m3", "m4"], now: t0)
    let fold = t0.addingTimeInterval(5)
    // The fold's layout pass jumped the offset; the stack reports it first.
    a.headRows(["m38", "m39"], now: fold.addingTimeInterval(-0.01))
    check(a.beginWidthChange(following: false, now: fold, order: order) == .row("m3"), "a visibility change in the fold's own pass is ignored")
}

// 4. Moves during settling (our own scrollTo, re-measuring) are not recorded,
//    and a second width report in the same fold keeps the first target.
do {
    var a = ResizeAnchor()
    a.headRows(["m10", "m11"], now: t0)
    let fold = t0.addingTimeInterval(5)
    _ = a.beginWidthChange(following: false, now: fold, order: order)
    a.headRows(["m38", "m39"], now: fold.addingTimeInterval(0.3))
    check(a.beginWidthChange(following: true, now: fold.addingTimeInterval(0.5), order: order) == .row("m10"), "a second width report keeps the first target")
    // After settling, the next fold reads the place the reader has then.
    a.headRows(["m20"], now: fold.addingTimeInterval(4))
    check(a.beginWidthChange(following: false, now: fold.addingTimeInterval(9), order: order) == .row("m20"), "the next fold reads the new place")
}

// 5. A follower keeps the end; a row gone from the conversation is skipped.
do {
    var a = ResizeAnchor()
    a.headRows(["m5"], now: t0)
    check(a.beginWidthChange(following: true, now: t0.addingTimeInterval(5), order: order) == .end, "a follower keeps the end")
    var b = ResizeAnchor()
    b.headRows(["gone", "m7"], now: t0)
    check(b.beginWidthChange(following: false, now: t0.addingTimeInterval(5), order: order) == .row("m7"), "rows no longer in the conversation are skipped")
    var c = ResizeAnchor()
    c.tailRow("m30", visible: true, now: t0)
    c.tailRow("m30", visible: false, now: t0.addingTimeInterval(1))
    c.headRows(["m29"], now: t0.addingTimeInterval(1))
    check(c.beginWidthChange(following: false, now: t0.addingTimeInterval(5), order: order) == .row("m29"), "a tail row that left the screen is not the anchor")
}

if failures > 0 { print("\(failures) failed"); exit(1) }
print("all passed")
