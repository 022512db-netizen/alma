// The phone's own account of its tunnel and thread socket, for the moments
// a message fails to land and there is no Mac console to look at.

import SwiftUI

struct ConnectionLogView: View {
    @Environment(AppModel.self) private var app
    @State private var entries: [LogEntry] = []
    @State private var copied = false

    var body: some View {
        Group {
            if entries.isEmpty {
                ContentUnavailableView("Nothing logged yet", systemImage: "waveform.path", description: Text("Connection and send activity shows up here."))
            } else {
                ScrollViewReader { proxy in
                    List {
                        ForEach(entries) { e in
                            Row(entry: e)
                                .listRowInsets(EdgeInsets(top: 6, leading: Theme.Spacing.gutter, bottom: 6, trailing: Theme.Spacing.gutter))
                                .listRowSeparator(.hidden)
                                .listRowBackground(Color.clear)
                                .id(e.id)
                        }
                    }
                    .listStyle(.plain)
                    .onAppear { if let last = entries.last { proxy.scrollTo(last.id, anchor: .bottom) } }
                }
            }
        }
        .background(Theme.Surface.background)
        .navigationTitle("Connection log")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    UIPasteboard.general.string = header + "\n" + LogStore.shared.text()
                    Haptics.selection()
                    withAnimation(Motion.snappy) { copied = true }
                    Task { try? await Task.sleep(for: .seconds(1.5)); withAnimation(Motion.snappy) { copied = false } }
                } label: {
                    Image(systemName: copied ? "checkmark" : "doc.on.doc")
                }
                .accessibilityLabel("Copy log")
                .disabled(entries.isEmpty)
            }
        }
        .task {
            entries = LogStore.shared.snapshot()
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                let fresh = LogStore.shared.snapshot()
                if fresh != entries { entries = fresh }
            }
        }
    }

    private var header: String {
        let status: String
        switch app.status {
        case .online: status = app.route.map { "connected (\($0.rawValue))" } ?? "connected"
        case .connecting: status = "connecting"
        case .offline(let m): status = "offline: \(m)"
        case .unpaired: status = "unpaired"
        }
        return "\(Log.deviceLine) · \(status) · \(Date().formatted(date: .abbreviated, time: .standard))"
    }

    private struct Row: View {
        let entry: LogEntry

        var body: some View {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(LogStore.stamp.string(from: entry.at))
                    Text(entry.category)
                        .padding(.horizontal, 5).padding(.vertical, 1)
                        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: 4))
                }
                .font(.caption2.monospaced())
                .foregroundStyle(Theme.Text.tertiary)
                Text(entry.message)
                    .font(.caption.monospaced())
                    .foregroundStyle(entry.level == .error ? Theme.Text.destructive : Theme.Text.primary)
                    .textSelection(.enabled)
            }
        }
    }
}
