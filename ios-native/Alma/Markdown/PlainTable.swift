import MarkdownUI
import SwiftUI

/// A table of text, read once and drawn straight from it (PM-435).
///
/// MarkdownUI draws every cell as a paragraph of its own: five style readers,
/// two picture providers, a task that looks for pictures, and an anchor the
/// lines between the rows are measured from. Five rows of four took as long
/// as two frames last, each time a reply with a table scrolled in. Nearly
/// every cell is text, code or a link, and those are a Text each here. A
/// table with anything else in it (a picture, a formula, HTML) is MarkdownUI's
/// as before.
final class PlainTable {
    let alignments: [MarkdownTableModel.ColumnAlignment]
    let rows: [[AttributedString]]

    private init(alignments: [MarkdownTableModel.ColumnAlignment], rows: [[AttributedString]]) {
        self.alignments = alignments
        self.rows = rows
    }

    /// What a table's box needs to know of it.
    final class Read {
        /// Nil for a table MarkdownUI is to draw.
        let table: PlainTable?
        /// See WideBound.table.
        let least: CGFloat
        /// See MarkdownCache.hasLink.
        let linked: Bool

        init(table: PlainTable?, least: CGFloat, linked: Bool) {
            self.table = table
            self.least = least
            self.linked = linked
        }
    }

    @MainActor private static let cache: NSCache<NSString, Read> = {
        let c = NSCache<NSString, Read>()
        c.countLimit = 64
        return c
    }()

    /// `markdown`: as MarkdownUI writes the table back (renderMarkdown), its
    /// links, pictures and formulas already in Markdown's own words.
    @MainActor static func read(_ markdown: String, typeSize: DynamicTypeSize) -> Read {
        let key = "\(typeSize)\n\(markdown)" as NSString
        if let hit = cache.object(forKey: key) { return hit }
        let read = Read(table: make(markdown, typeSize: typeSize), least: WideBound.table(markdown, typeSize: typeSize),
                        linked: MarkdownCache.hasLink(markdown))
        cache.setObject(read, forKey: key)
        return read
    }

    @MainActor private static func make(_ markdown: String, typeSize: DynamicTypeSize) -> PlainTable? {
        guard let model = MarkdownTableModel.parse(markdown) else { return nil }
        let size = typeSize.markdownBody * 15 / 17
        var rows: [[AttributedString]] = []
        for (r, row) in model.allRows.enumerated() {
            let look = PlainLook(size: size, strong: r == 0)
            var cells: [AttributedString] = []
            for cell in row {
                guard let text = text(cell, look: look) else { return nil }
                cells.append(text)
            }
            rows.append(cells)
        }
        return PlainTable(alignments: model.alignments, rows: rows)
    }

    /// A cell's text, as Theme.alma's `tableCell` has it. Nil for a cell with
    /// more than text in it.
    @MainActor private static func text(_ cell: String, look: PlainLook) -> AttributedString? {
        guard cell.contains(where: { "\\*_`[]<>&~!\n".contains($0) }) else {
            var out = AttributedString(cell)
            out.font = look.font([])
            return out
        }
        guard var out = try? AttributedString(markdown: cell, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)),
              look.style(&out, marksInLinks: PlainProse.hasMarkInLink(cell), breaks: false) else { return nil }
        return out
    }
}

struct PlainTableView: View {
    let table: PlainTable

    var body: some View {
        // A point round the table and between its columns, and the lines
        // between its rows, as wide as the table.
        Grid(horizontalSpacing: 1, verticalSpacing: 0) {
            ForEach(table.rows.indices, id: \.self) { r in
                if r > 0 {
                    Theme.Surface.separator
                        .frame(height: 1)
                        .padding(.horizontal, -1)
                        .gridCellUnsizedAxes(.horizontal)
                }
                GridRow {
                    ForEach(table.rows[r].indices, id: \.self) { c in
                        Text(table.rows[r][c])
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .frame(minWidth: 72, alignment: .leading)
                            .gridColumnAlignment(table.alignments[c].horizontalAlignment)
                    }
                }
            }
        }
        .padding(1)
    }
}
