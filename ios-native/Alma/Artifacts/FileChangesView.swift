// Every change the agent made to one file, oldest first, each as a line
// diff. A rewrite with a known previous version diffs against it; a fresh
// write shows all lines as added; an edit diffs old string against new.

import SwiftUI

struct FileChangesView: View {
    let ws: WorkspaceModel
    let filePath: String

    private var group: FileChangeGroup? { ws.groups.first { $0.filePath == filePath } }

    var body: some View {
        ScrollView {
            if let group {
                VStack(alignment: .leading, spacing: 20) {
                    HStack(spacing: 8) {
                        DiffCount(added: group.added, removed: group.removed)
                        if !group.folder.isEmpty {
                            PathLine(group.folder).foregroundStyle(.secondary)
                        }
                    }
                    .font(.footnote)
                    ForEach(Array(group.writes.enumerated()), id: \.element.id) { i, w in
                        VStack(alignment: .leading, spacing: 8) {
                            HStack(spacing: 6) {
                                Image(systemName: w.isEdit ? "pencil.line" : "square.and.pencil")
                                    .font(.caption.weight(.semibold))
                                Text(w.isEdit ? "Edited" : "Wrote")
                                    .font(.subheadline.weight(.semibold))
                                Text(w.timestamp, format: .dateTime.hour().minute())
                                    .font(.footnote).foregroundStyle(.secondary)
                                Spacer()
                                if group.writes.count > 1 {
                                    Text("\(i + 1) of \(group.writes.count)").font(.caption.monospacedDigit()).foregroundStyle(.tertiary)
                                }
                            }
                            DiffView(rows: rows(for: w))
                        }
                    }
                }
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.vertical, 12)
            } else {
                ContentUnavailableView("No changes", systemImage: "pencil.slash")
            }
        }
        .background(Theme.Surface.background.ignoresSafeArea())
        .navigationTitle((filePath as NSString).lastPathComponent)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let rel = group?.relativePath, ws.workspaceId != nil {
                ToolbarItem(placement: .topBarTrailing) {
                    NavigationLink(value: WorkspaceRoute.file(rel)) {
                        Image(systemName: "doc.text")
                    }
                    .accessibilityLabel("Open file")
                }
            }
        }
    }

    private func rows(for w: FileWrite) -> [LineDiff.Row] {
        switch w.kind {
        case .write(let content, let previous):
            if let previous { return LineDiff.rows(LineDiff.diff(previous, content)) }
            return LineDiff.rows(LineDiff.diff("", content))
        case .edit(let old, let new, _):
            return LineDiff.rows(LineDiff.diff(old, new))
        }
    }
}

struct DiffView: View {
    let rows: [LineDiff.Row]
    @State private var width: CGFloat = 0

    private static let font = Font.system(.footnote, design: .monospaced)
    private var gutterWidth: CGFloat {
        let maxNo = rows.compactMap { r -> Int? in
            if case .line(let l) = r { return max(l.oldNumber ?? 0, l.newNumber ?? 0) }
            return nil
        }.max() ?? 1
        return CGFloat(max(2, String(maxNo).count)) * 8 + 10
    }

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(rows) { row in
                    switch row {
                    case .line(let l): line(l)
                    case .gap(_, let count): gap(count)
                    }
                }
            }
            .fixedSize(horizontal: true, vertical: false)
            .frame(minWidth: width, alignment: .leading)
        }
        // At least as wide as the box: the screen's width overflowed a box
        // in an iPad's narrower detail column.
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .background(Theme.Surface.code)
        .clipShape(RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: Theme.Radius.code, style: .continuous).strokeBorder(Theme.Surface.separator.opacity(0.5)))
    }

    private func line(_ l: LineDiff.Line) -> some View {
        HStack(spacing: 0) {
            Text(l.oldNumber.map(String.init) ?? "")
                .frame(width: gutterWidth, alignment: .trailing)
            Text(l.newNumber.map(String.init) ?? "")
                .frame(width: gutterWidth, alignment: .trailing)
            Text(l.op == .insert ? "+" : l.op == .delete ? "−" : " ")
                .frame(width: 18)
                .foregroundStyle(l.op == .insert ? Diff.addedText : l.op == .delete ? Diff.removedText : Color.clear)
            // A colour, not .primary: under the row's .tertiary a
            // hierarchical .primary resolved to tertiary grey.
            Text(l.text.isEmpty ? " " : l.text)
                .foregroundStyle(Theme.Text.primary)
                .padding(.trailing, 12)
        }
        .font(Self.font)
        .foregroundStyle(.tertiary)
        .padding(.vertical, 1.5)
        // Every row as wide as the box at least: a short diff's fills
        // stopped at its longest line.
        .frame(minWidth: width, maxWidth: .infinity, alignment: .leading)
        .background(l.op == .insert ? Diff.addedFill : l.op == .delete ? Diff.removedFill : Color.clear)
    }

    private func gap(_ count: Int) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "ellipsis").font(.caption2.weight(.bold))
            Text("\(count) unchanged line\(count == 1 ? "" : "s")").font(.caption)
        }
        .foregroundStyle(.tertiary)
        .padding(.vertical, 5)
        .padding(.leading, gutterWidth * 2 + 18)
        .frame(minWidth: width, maxWidth: .infinity, alignment: .leading)
        .background(Theme.Surface.separator.opacity(0.25))
    }
}
