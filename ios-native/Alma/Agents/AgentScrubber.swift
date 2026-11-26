// The scrubber at the Agents list's right edge: hold its handle and a grid
// of time × project opens under the finger. Up and down picks a stretch of
// time, left picks a project; letting go lands the list there.

import SwiftUI

struct AgentScrubber: View {
    let grid: AgentScrubGrid
    /// The chat to land on, and the project to show (nil: every project).
    let pick: (_ tabID: String, _ row: AgentScrubGrid.Row, _ column: AgentScrubGrid.Column) -> Void

    @State private var active = false
    @State private var cell: Cell?
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private struct Cell: Equatable { var row: Int; var column: Int }

    private static let allWidth: CGFloat = 92
    private static let columnWidth: CGFloat = 30
    private static let headerHeight: CGFloat = 26

    var body: some View {
        GeometryReader { box in
            let layout = layout(in: box.size)
            ZStack(alignment: .topLeading) {
                if active {
                    panel(layout)
                        .transition(.opacity.combined(with: .scale(scale: 0.95, anchor: .trailing)))
                    if let cell { bubble(cell, layout) }
                }
                handle(layout, box.size)
            }
            .animation(.timingCurve(0.23, 1, 0.32, 1, duration: 0.2), value: active)
        }
        .sensoryFeedback(.selection, trigger: cell)
        #if DEBUG
        // ALMA_DEV_HERDR_SCRUB=<row>,<column>: the panel open on that cell.
        .onAppear {
            let v = ProcessInfo.processInfo.environment["ALMA_DEV_HERDR_SCRUB"]?.split(separator: ",").compactMap { Int($0) } ?? []
            guard v.count == 2, grid.rows.indices.contains(v[0]), grid.columns.indices.contains(v[1]) else { return }
            active = true
            cell = grid.nearestFilled(row: v[0], column: v[1]).map { Cell(row: $0, column: v[1]) }
        }
        #endif
    }

    private struct Layout {
        var frame: CGRect
        var rowHeight: CGFloat
    }

    private func layout(in size: CGSize) -> Layout {
        let width = Self.allWidth + CGFloat(grid.columns.count - 1) * Self.columnWidth + 8
        let rowHeight = min(32, max(18, (size.height - 80 - Self.headerHeight) / CGFloat(max(grid.rows.count, 1))))
        let height = Self.headerHeight + rowHeight * CGFloat(grid.rows.count) + 8
        let y = max(8, (size.height - height) / 2)
        return Layout(frame: CGRect(x: size.width - width - 6, y: y, width: width, height: min(height, size.height - 16)), rowHeight: rowHeight)
    }

    private func handle(_ layout: Layout, _ size: CGSize) -> some View {
        Capsule()
            .fill(Theme.Text.secondary.opacity(active ? 0 : 0.45))
            .frame(width: 4, height: 40)
            .frame(width: 22, height: 72)
            .contentShape(Rectangle())
            .position(x: size.width - 11, y: size.height / 2)
            .gesture(
                DragGesture(minimumDistance: 0, coordinateSpace: .named("agentScrub"))
                    .onChanged { g in
                        if !active { active = true }
                        cell = hit(g.location, layout)
                    }
                    .onEnded { g in
                        let at = hit(g.location, layout)
                        active = false
                        cell = nil
                        guard let at, let tab = grid.first[at.row][at.column] else { return }
                        pick(tab, grid.rows[at.row], grid.columns[at.column])
                    }
            )
            .accessibilityLabel("Jump by Time and Project")
    }

    /// The cell under the finger: the row by height, the column by how far
    /// left of the edge; an empty cell gives way to the nearest one filled.
    private func hit(_ p: CGPoint, _ layout: Layout) -> Cell? {
        let f = layout.frame
        let row = Int(((p.y - f.minY - Self.headerHeight - 4) / layout.rowHeight).rounded(.down))
        let fromEdge = f.maxX - 4 - p.x
        let column = fromEdge <= Self.allWidth ? 0 : min(grid.columns.count - 1, 1 + Int(((fromEdge - Self.allWidth) / Self.columnWidth).rounded(.down)))
        guard let r = grid.nearestFilled(row: row, column: column) else { return nil }
        return Cell(row: r, column: column)
    }

    /// Columns right to left: every project at the edge (with the times),
    /// then each project, the busiest nearest.
    private func x(ofColumn c: Int, _ f: CGRect) -> CGFloat {
        c == 0 ? f.maxX - 4 - Self.allWidth : f.maxX - 4 - Self.allWidth - CGFloat(c) * Self.columnWidth
    }

    private func panel(_ layout: Layout) -> some View {
        let f = layout.frame
        let peak = Double(max(grid.maxCount, 1))
        return ZStack(alignment: .topLeading) {
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .fill(.regularMaterial)
                .frame(width: f.width, height: f.height)
                .shadow(color: .black.opacity(0.18), radius: 18, y: 6)
                .offset(x: f.minX, y: f.minY)
            ForEach(Array(grid.columns.enumerated()), id: \.element.id) { c, col in
                let x0 = x(ofColumn: c, f)
                let w = c == 0 ? Self.allWidth : Self.columnWidth
                Text(c == 0 ? col.title : Self.short(col.title))
                    .font(.caption2.weight(cell?.column == c ? .bold : .regular))
                    .foregroundStyle(cell?.column == c ? Theme.Text.primary : Theme.Text.secondary)
                    .lineLimit(1)
                    .frame(width: w - 2, height: Self.headerHeight)
                    .offset(x: x0 + 1, y: f.minY + 2)
                ForEach(Array(grid.rows.enumerated()), id: \.element.id) { r, row in
                    let n = grid.counts[r][c]
                    let on = cell == Cell(row: r, column: c)
                    let y0 = f.minY + Self.headerHeight + 4 + CGFloat(r) * layout.rowHeight
                    ZStack(alignment: .leading) {
                        RoundedRectangle(cornerRadius: 5, style: .continuous)
                            .fill(n == 0 ? Color.clear : Theme.accent.opacity(0.18 + 0.62 * Double(n) / peak))
                            .overlay {
                                if on { RoundedRectangle(cornerRadius: 5, style: .continuous).strokeBorder(Theme.Text.primary, lineWidth: 1.5) }
                            }
                        if c == 0 {
                            Text(row.title)
                                .font(.caption.weight(cell?.row == r ? .semibold : .regular))
                                .foregroundStyle(Theme.Text.primary)
                                .lineLimit(1)
                                .padding(.leading, 6)
                        }
                    }
                    .frame(width: w - 3, height: layout.rowHeight - 3)
                    .offset(x: x0 + 1.5, y: y0 + 1.5)
                }
            }
        }
        .allowsHitTesting(false)
    }

    /// A project's name in a column 30pt wide: two characters of Chinese or
    /// Japanese, three letters otherwise, the first in capitals.
    static func short(_ name: String) -> String {
        let wide = name.unicodeScalars.contains { $0.properties.isIdeographic || (0x3040...0x30FF).contains($0.value) }
        let s = String(name.prefix(wide ? 2 : 3))
        return wide ? s : s.prefix(1).uppercased() + s.dropFirst()
    }

    private func bubble(_ cell: Cell, _ layout: Layout) -> some View {
        let f = layout.frame
        let col = grid.columns[cell.column]
        let row = grid.rows[cell.row]
        let n = grid.counts[cell.row][cell.column]
        let y = f.minY + Self.headerHeight + 4 + (CGFloat(cell.row) + 0.5) * layout.rowHeight
        return Text("\(col.title) · \(row.title) · \(n) chats")
            .font(.subheadline.weight(.semibold))
            .foregroundStyle(Theme.Text.primary)
            .lineLimit(1)
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
            .background(Capsule().fill(.regularMaterial).shadow(color: .black.opacity(0.15), radius: 10, y: 3))
            .fixedSize()
            .frame(width: max(f.minX - 10, 0), alignment: .trailing)
            .position(x: max(f.minX - 10, 0) / 2 + 2, y: y)
            .allowsHitTesting(false)
            .animation(reduceMotion ? nil : .timingCurve(0.77, 0, 0.175, 1, duration: 0.12), value: cell)
    }
}
