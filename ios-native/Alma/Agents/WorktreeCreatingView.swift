import SwiftUI

/// A step the computer took making a worktree, as its worktree_progress
/// said it: repo, fetch, base, dir, branch, then open (electron/herdr/worktree.ts).
struct WorktreeStep: Equatable, Sendable {
    let step: String
    let detail: String

    /// The step as the page's log says it; nil for one this app doesn't know.
    var text: String? {
        let d = detail
        switch step {
        case "repo": return String(localized: "Checking repository \(d)")
        case "fetch": return String(localized: "Pulling the latest from \(d)")
        case "base": return String(localized: "Starting from \(d)")
        case "dir": return String(localized: "Creating folder \(d)")
        case "branch": return String(localized: "Checking out branch \(d)")
        case "open": return String(localized: "Opening the tab")
        default: return nil
        }
    }
}

/// A new chat opened in a worktree of its own. Making the worktree takes
/// the computer seconds (a fetch, a checkout), so its page opens at once and
/// shows it being made, then turns into the chat (desktop: hds_worktree.go).
@MainActor @Observable
final class WorktreeCreation: Identifiable {
    let id: String
    /// The workspace's name, for the page's title.
    let title: String
    /// The branch it starts from; empty: the repository's default.
    let base: String
    fileprivate(set) var busy = false
    /// Why the last try failed, shown with Try again.
    fileprivate(set) var error: String?
    /// What the computer said it is doing this try, oldest first.
    fileprivate(set) var log: [WorktreeStep] = []
    /// Its page is on screen (it opens with it): the chat takes its place once made.
    var shown = true
    /// Makes the tab (true: in a worktree), telling each step it hears; its pane, scoped.
    fileprivate let make: (Bool, @escaping @MainActor (WorktreeStep) -> Void) async throws -> String?
    fileprivate let open: (String) -> Void
    /// A failure after the page was left: told the way a failed start is.
    fileprivate let failedAway: (String) -> Void

    fileprivate init(id: String, title: String, base: String, make: @escaping (Bool, @escaping @MainActor (WorktreeStep) -> Void) async throws -> String?, open: @escaping (String) -> Void, failedAway: @escaping (String) -> Void) {
        self.id = id
        self.title = title
        self.base = base
        self.make = make
        self.open = open
        self.failedAway = failedAway
    }
}

/// The worktrees being made, by their pages' ids.
@MainActor @Observable
final class WorktreeCreations {
    static let shared = WorktreeCreations()

    private(set) var items: [String: WorktreeCreation] = [:]
    private var seq = 0

    /// Starts making one; the route of its page.
    @discardableResult
    func begin(title: String, base: String, make: @escaping (Bool, @escaping @MainActor (WorktreeStep) -> Void) async throws -> String?, open: @escaping (String) -> Void, failedAway: @escaping (String) -> Void) -> String {
        seq += 1
        let c = WorktreeCreation(id: "\(seq)-\(Int(Date().timeIntervalSince1970 * 1000))", title: title, base: base, make: make, open: open, failedAway: failedAway)
        items[c.id] = c
        run(c, worktree: true)
        return AgentRoute.creating(c.id)
    }

    /// Tries again (true), or opens the chat in the workspace's own folder.
    @discardableResult
    func run(_ c: WorktreeCreation, worktree: Bool) -> Task<Void, Never>? {
        guard !c.busy else { return nil }
        c.busy = true
        c.error = nil
        c.log = []
        return Task { @MainActor in
            do {
                let pane = try await c.make(worktree) { [weak c] step in
                    guard let c, c.busy, step.text != nil, c.log.count < 12 else { return }
                    c.log.append(step)
                }
                c.busy = false
                guard let pane else {
                    finish(c, failed: String(localized: "The computer didn't open the tab."))
                    return
                }
                items[c.id] = nil
                if c.shown { c.open(pane) }
            } catch {
                c.busy = false
                finish(c, failed: error.localizedDescription)
            }
        }
    }

    /// Its page left: once nothing runs, it is forgotten.
    func left(_ c: WorktreeCreation) {
        c.shown = false
        if !c.busy { items[c.id] = nil }
    }

    private func finish(_ c: WorktreeCreation, failed message: String) {
        if c.shown {
            c.error = message
            Haptics.notify(.error)
        } else {
            items[c.id] = nil
            c.failedAway(message)
        }
    }
}

/// The page of a chat whose worktree is being made.
struct WorktreeCreatingView: View {
    let id: String
    @Environment(\.chatHeaderInPage) private var headerInPage
    private var creations: WorktreeCreations { .shared }

    var body: some View {
        let c = creations.items[id]
        ZStack {
            Theme.Surface.background.ignoresSafeArea()
            if let c { content(c).frame(maxWidth: 320).padding(.horizontal, Theme.Spacing.gutter) }
        }
        .navigationTitle(c?.title ?? "")
        .navigationBarTitleDisplayMode(.inline)
        .headerInPage(headerInPage) {
            HStack(spacing: 8) {
                PageHeaderBack()
                Text(c?.title ?? "")
                    .font(.headline)
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(1)
                    .padding(.leading, 4)
                    .accessibilityAddTraits(.isHeader)
                Spacer(minLength: 0)
            }
        }
        .onAppear { c?.shown = true }
        .onDisappear { if let c { creations.left(c) } }
    }

    @ViewBuilder
    private func content(_ c: WorktreeCreation) -> some View {
        VStack(spacing: 10) {
            if let error = c.error {
                Image(systemName: "exclamationmark.triangle")
                    .font(.title2)
                    .foregroundStyle(Theme.Text.destructive)
                Text("Couldn't create the worktree")
                    .font(.headline)
                    .foregroundStyle(Theme.Text.primary)
                if !error.isEmpty {
                    Text(error)
                        .font(.footnote)
                        .foregroundStyle(Theme.Text.secondary)
                        .multilineTextAlignment(.center)
                        .lineLimit(8)
                        .textSelection(.enabled)
                }
                HStack(spacing: 10) {
                    Button("Open without worktree") { creations.run(c, worktree: false) }
                        .buttonStyle(.bordered)
                    Button("Try Again") { creations.run(c, worktree: true) }
                        .buttonStyle(.borderedProminent).foregroundStyle(Theme.Palette.primaryForeground)
                }
                .controlSize(.regular)
                .disabled(c.busy)
                .padding(.top, 8)
            } else {
                Image(systemName: "arrow.triangle.branch")
                    .font(.title2)
                    .foregroundStyle(Theme.Text.secondary)
                Text("Creating worktree…")
                    .font(.headline)
                    .foregroundStyle(Theme.Text.primary)
                Text(c.base.isEmpty ? String(localized: "From the default branch") : String(localized: "From \(c.base)"))
                    .font(.subheadline)
                    .foregroundStyle(Theme.Text.secondary)
                    .lineLimit(1)
                SweepBar()
                    .frame(width: 160, height: 2)
                    .padding(.top, 10)
                    .accessibilityHidden(true)
                WorktreeLog(log: c.log)
                    .padding(.top, 12)
            }
        }
        .animation(Motion.snappy, value: c.error)
    }
}

/// What the computer says it is doing, a line a step under the bar: the
/// steps done with a check, the one under way with a breathing dot. Each
/// line rises into place as it comes; its height is held from the start,
/// so the page above never moves (desktop: hdsCreatingLog).
private struct WorktreeLog: View {
    let log: [WorktreeStep]
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    private static let rows = 6
    private static let rowHeight: CGFloat = 20

    var body: some View {
        let from = max(0, log.count - Self.rows)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(from..<log.count), id: \.self) { i in
                row(log[i], last: i == log.count - 1)
                    .transition(reduceMotion ? .opacity : .opacity.combined(with: .offset(y: 4)))
            }
        }
        .frame(maxWidth: .infinity, minHeight: Self.rowHeight * CGFloat(Self.rows), maxHeight: Self.rowHeight * CGFloat(Self.rows), alignment: .topLeading)
        .animation(.timingCurve(0.23, 1, 0.32, 1, duration: 0.22), value: log.count)
        .accessibilityElement(children: .combine)
    }

    private func row(_ step: WorktreeStep, last: Bool) -> some View {
        HStack(spacing: 7) {
            ZStack {
                if last {
                    BreathingDot(color: Theme.Text.primary, size: 4, breathing: true, low: 0.35, high: 0.7, period: 0.7)
                } else {
                    Image(systemName: "checkmark")
                        .font(.system(size: 9, weight: .semibold))
                        .foregroundStyle(Theme.Text.secondary.opacity(0.6))
                }
            }
            .frame(width: 11, height: 11)
            .accessibilityHidden(true)
            Text(step.text ?? "")
                .font(.footnote)
                .foregroundStyle(last ? Theme.Text.primary.opacity(0.75) : Theme.Text.secondary.opacity(0.7))
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .frame(height: Self.rowHeight)
    }
}

/// A hairline with a third of it sweeping across, linearly, while
/// something takes the time it takes. Reduced motion: it breathes instead.
private struct SweepBar: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    private static let period = 1.2

    var body: some View {
        TimelineView(.animation) { tl in
            let t = tl.date.timeIntervalSinceReferenceDate.truncatingRemainder(dividingBy: Self.period) / Self.period
            Canvas { ctx, size in
                let track = Path(roundedRect: CGRect(origin: .zero, size: size), cornerRadius: size.height / 2)
                ctx.fill(track, with: .color(Theme.Text.primary.opacity(0.08)))
                if reduceMotion {
                    ctx.fill(track, with: .color(Theme.Text.primary.opacity(0.15 + 0.3 * (0.5 - 0.5 * cos(2 * .pi * t)))))
                    return
                }
                let w = size.width / 3
                let x = -w + (size.width + w) * t
                let lo = max(0, x), hi = min(size.width, x + w)
                guard hi > lo else { return }
                ctx.fill(Path(roundedRect: CGRect(x: lo, y: 0, width: hi - lo, height: size.height), cornerRadius: size.height / 2),
                         with: .color(Theme.Text.primary.opacity(0.5)))
            }
        }
    }
}
