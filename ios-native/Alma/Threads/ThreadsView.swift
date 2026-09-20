// Root screen: the thread list. Search, swipe actions, a new-chat button
// and a quiet connection line under the title.

import SwiftUI

struct ThreadsView: View {
    @Environment(AppModel.self) private var app
    @State private var path: [String] = []
    @State private var query = ""
    @State private var showSettings = false
    @State private var creating = false

    private var filtered: [ChatThread] {
        let q = query.trimmingCharacters(in: .whitespaces)
        let base = app.threads
        return q.isEmpty ? base : base.filter { $0.title.localizedCaseInsensitiveContains(q) }
    }

    var body: some View {
        NavigationStack(path: $path) {
            List {
                if !app.threadsLoaded {
                    ForEach(0..<6, id: \.self) { _ in
                        ThreadRowSkeleton()
                    }
                    .listRowBackground(Color.clear)
                } else if filtered.isEmpty {
                    ContentUnavailableView(
                        query.isEmpty ? "No chats yet" : "No results",
                        systemImage: query.isEmpty ? "bubble.left.and.text.bubble.right" : "magnifyingglass",
                        description: Text(query.isEmpty ? "Start one below." : "Try another search.")
                    )
                    .listRowSeparator(.hidden)
                    .listRowBackground(Color.clear)
                } else {
                    ForEach(filtered) { t in
                        NavigationLink(value: t.id) {
                            ThreadRow(thread: t)
                        }
                        .swipeActions(edge: .trailing, allowsFullSwipe: true) {
                            Button(role: .destructive) {
                                Haptics.impact(.medium)
                                Task { await app.deleteThread(t.id) }
                            } label: { Label("Delete", systemImage: "trash") }
                        }
                        .swipeActions(edge: .leading) {
                            Button {
                                Haptics.selection()
                                Task { await app.toggleFavorite(t) }
                            } label: { Label(t.isFavorited ? "Unfavorite" : "Favorite", systemImage: t.isFavorited ? "star.slash" : "star") }
                            .tint(.orange)
                        }
                        .listRowBackground(Color.clear)
                    }
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.background.ignoresSafeArea())
            .refreshable { await app.refreshThreads() }
            .task {
                #if DEBUG
                // Headless screenshot runs: open a thread straight away.
                if path.isEmpty, let id = ProcessInfo.processInfo.environment["ALMA_DEV_OPEN_THREAD"], !id.isEmpty { path.append(id) }
                if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "settings" { showSettings = true }
                #endif
            }
            .searchable(text: $query, placement: .navigationBarDrawer(displayMode: .automatic), prompt: "Search")
            .navigationTitle("Chats")
            .navigationBarTitleDisplayMode(.large)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button { showSettings = true } label: { Image(systemName: "gearshape") }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        guard !creating else { return }
                        creating = true
                        Haptics.impact(.light)
                        Task {
                            defer { creating = false }
                            if let t = try? await app.createThread(title: "New chat") { path.append(t.id) }
                        }
                    } label: { Image(systemName: "square.and.pencil") }
                    .disabled(!app.status.isOnline)
                }
            }
            .safeAreaInset(edge: .top, spacing: 0) { ConnectionBanner() }
            .navigationDestination(for: String.self) { id in
                ChatView(model: app.threadModel(for: id))
            }
            .sheet(isPresented: $showSettings) { SettingsView() }
        }
        .tint(Theme.accent)
    }
}

struct ThreadRow: View {
    let thread: ChatThread

    var body: some View {
        HStack(spacing: 12) {
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    if thread.isFavorited {
                        Image(systemName: "star.fill").font(.caption2).foregroundStyle(.orange)
                    }
                    Text(thread.title.isEmpty ? "New chat" : thread.title)
                        .font(.body.weight(.medium))
                        .lineLimit(1)
                }
                HStack(spacing: 6) {
                    if thread.isGenerating {
                        GeneratingDot()
                        Text("Working…").foregroundStyle(Theme.accent)
                    } else {
                        Text(thread.updatedAt, format: .relative(presentation: .named))
                    }
                }
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .lineLimit(1)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 4)
    }
}

struct ThreadRowSkeleton: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            RoundedRectangle(cornerRadius: 4).fill(Theme.Surface.code).frame(width: 200, height: 14)
            RoundedRectangle(cornerRadius: 4).fill(Theme.Surface.code).frame(width: 90, height: 11)
        }
        .padding(.vertical, 6)
        .redacted(reason: .placeholder)
    }
}

struct GeneratingDot: View {
    @State private var on = false
    var body: some View {
        Circle()
            .fill(Theme.accent)
            .frame(width: 7, height: 7)
            .opacity(on ? 1 : 0.35)
            .animation(.easeInOut(duration: 0.9).repeatForever(autoreverses: true), value: on)
            .onAppear { on = true }
    }
}

/// A single quiet line that only appears when something is wrong.
struct ConnectionBanner: View {
    @Environment(AppModel.self) private var app

    var body: some View {
        switch app.status {
        case .online, .unpaired:
            EmptyView()
        case .connecting:
            line("Connecting to your Mac…", icon: "dot.radiowaves.left.and.right", color: .secondary)
        case .offline(let msg):
            line(msg, icon: "wifi.exclamationmark", color: .orange)
        }
    }

    private func line(_ text: String, icon: String, color: Color) -> some View {
        HStack(spacing: 6) {
            Image(systemName: icon).font(.caption)
            Text(text).font(.caption)
            Spacer()
            Button("Retry") { app.resume() }.font(.caption.weight(.semibold))
        }
        .foregroundStyle(color)
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.vertical, 6)
        .background(Theme.Surface.grouped)
    }
}
