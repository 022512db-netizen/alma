// Line-level diff for the Changes view. Common prefix/suffix are peeled
// off first, then an LCS over what is left; very large middles fall back
// to "all removed, all added" rather than a multi-second table.

import Foundation

enum LineDiff {
    enum Op: Sendable, Equatable { case equal, insert, delete }

    struct Line: Identifiable, Sendable, Equatable {
        let id: Int
        let op: Op
        let text: String
        let oldNumber: Int?
        let newNumber: Int?
    }

    /// One row of a rendered diff: a line, or a folded run of unchanged lines.
    enum Row: Identifiable, Equatable {
        case line(Line)
        case gap(id: Int, count: Int)

        var id: String {
            switch self {
            case .line(let l): return "l\(l.id)"
            case .gap(let id, _): return "g\(id)"
            }
        }
    }

    static func lines(_ text: String) -> [Substring] {
        var parts = text.split(separator: "\n", omittingEmptySubsequences: false)
        if parts.last?.isEmpty == true { parts.removeLast() }
        return parts
    }

    static func counts(_ old: String, _ new: String) -> (added: Int, removed: Int) {
        var added = 0, removed = 0
        for l in diff(old, new) {
            if l.op == .insert { added += 1 } else if l.op == .delete { removed += 1 }
        }
        return (added, removed)
    }

    static func diff(_ old: String, _ new: String) -> [Line] {
        let a = lines(old), b = lines(new)
        var pre = 0
        while pre < a.count, pre < b.count, a[pre] == b[pre] { pre += 1 }
        var suf = 0
        while suf < a.count - pre, suf < b.count - pre, a[a.count - 1 - suf] == b[b.count - 1 - suf] { suf += 1 }

        var ops: [(Op, Substring)] = []
        ops.reserveCapacity(a.count + b.count)
        for i in 0..<pre { ops.append((.equal, a[i])) }
        ops += middle(Array(a[pre..<(a.count - suf)]), Array(b[pre..<(b.count - suf)]))
        for i in (a.count - suf)..<a.count { ops.append((.equal, a[i])) }

        var out: [Line] = []
        out.reserveCapacity(ops.count)
        var oldNo = 1, newNo = 1
        for (i, (op, text)) in ops.enumerated() {
            switch op {
            case .equal:
                out.append(Line(id: i, op: .equal, text: String(text), oldNumber: oldNo, newNumber: newNo))
                oldNo += 1; newNo += 1
            case .delete:
                out.append(Line(id: i, op: .delete, text: String(text), oldNumber: oldNo, newNumber: nil))
                oldNo += 1
            case .insert:
                out.append(Line(id: i, op: .insert, text: String(text), oldNumber: nil, newNumber: newNo))
                newNo += 1
            }
        }
        return out
    }

    private static func middle(_ a: [Substring], _ b: [Substring]) -> [(Op, Substring)] {
        if a.isEmpty { return b.map { (.insert, $0) } }
        if b.isEmpty { return a.map { (.delete, $0) } }
        let n = a.count, m = b.count
        guard n * m <= 4_000_000 else {
            return a.map { (.delete, $0) } + b.map { (.insert, $0) }
        }
        // lcs[i][j] = LCS length of a[i...] and b[j...]
        let w = m + 1
        var lcs = [Int32](repeating: 0, count: (n + 1) * w)
        for i in stride(from: n - 1, through: 0, by: -1) {
            for j in stride(from: m - 1, through: 0, by: -1) {
                lcs[i * w + j] = a[i] == b[j] ? lcs[(i + 1) * w + j + 1] + 1 : max(lcs[(i + 1) * w + j], lcs[i * w + j + 1])
            }
        }
        var out: [(Op, Substring)] = []
        var i = 0, j = 0
        while i < n, j < m {
            if a[i] == b[j] {
                out.append((.equal, a[i])); i += 1; j += 1
            } else if lcs[(i + 1) * w + j] >= lcs[i * w + j + 1] {
                out.append((.delete, a[i])); i += 1
            } else {
                out.append((.insert, b[j])); j += 1
            }
        }
        while i < n { out.append((.delete, a[i])); i += 1 }
        while j < m { out.append((.insert, b[j])); j += 1 }
        return out
    }

    /// Fold long unchanged runs down to `context` lines either side of a change.
    static func rows(_ lines: [Line], context: Int = 3) -> [Row] {
        guard lines.contains(where: { $0.op != .equal }) else {
            return lines.map { .line($0) }
        }
        var keep = [Bool](repeating: false, count: lines.count)
        for (i, l) in lines.enumerated() where l.op != .equal {
            for k in max(0, i - context)...min(lines.count - 1, i + context) { keep[k] = true }
        }
        var rows: [Row] = []
        var i = 0
        var gapId = 0
        while i < lines.count {
            if keep[i] {
                rows.append(.line(lines[i])); i += 1
            } else {
                var j = i
                while j < lines.count, !keep[j] { j += 1 }
                rows.append(.gap(id: gapId, count: j - i))
                gapId += 1
                i = j
            }
        }
        return rows
    }
}
