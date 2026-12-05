import SwiftUI

/// The pull request an agent's folder is on, as `#N` on its row: green when
/// the checks passed, red when they failed, amber while they run, purple once
/// merged, grey for a draft or a closed one. Only the number carries the
/// colour; the capsule under it is the same quiet grey on every row — four
/// tinted capsules in one list read as confetti (Discord: Alex).
struct PRBadge: View {
    let pr: HerdrPR

    var body: some View {
        Text(verbatim: "#\(pr.number)")
            .font(.caption2.monospacedDigit().weight(.semibold))
            .foregroundStyle(tint)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .background(Color.primary.opacity(0.06), in: Capsule())
            .accessibilityLabel(Text(label))
    }

    var tint: Color { Self.tint(pr) }

    static func tint(_ pr: HerdrPR) -> Color {
        switch pr.state {
        // Merged is done with: a quiet lavender, not the system purple,
        // which glared next to the titles in a list full of them.
        case .merged: return merged
        case .closed: return .gray
        case .open:
            if pr.draft { return .gray }
            switch pr.checks {
            case .failure: return .red
            case .pending: return .orange
            case .success, nil: return .green
            }
        }
    }

    private static let merged = Color(uiColor: UIColor { traits in
        traits.userInterfaceStyle == .dark
            ? UIColor(red: 0.62, green: 0.58, blue: 0.76, alpha: 1)
            : UIColor(red: 0.47, green: 0.42, blue: 0.64, alpha: 1)
    })

    private var label: String {
        switch pr.state {
        case .merged: return String(localized: "Pull request \(pr.number), merged")
        case .closed: return String(localized: "Pull request \(pr.number), closed")
        case .open:
            if pr.draft { return String(localized: "Pull request \(pr.number), draft") }
            switch pr.checks {
            case .failure: return String(localized: "Pull request \(pr.number), checks failing")
            case .pending: return String(localized: "Pull request \(pr.number), checks running")
            case .success, nil: return String(localized: "Pull request \(pr.number)")
            }
        }
    }
}

/// A PR and the pane whose folder is on it: what the actions act on.
struct PRTarget: Identifiable {
    var pr: HerdrPR
    var pane: HerdrPane
    /// The computer the pane is on, when not the page's own.
    var agents: AgentsModel? = nil
    var id: String { "\(pane.id)#\(pr.number)" }
}

/// Open, Fix CI and Merge, for a row's context menu or a pane's More menu.
struct PRMenuItems: View {
    let target: PRTarget
    let agents: AgentsModel
    @Binding var merging: PRTarget?
    @Environment(\.openURL) private var openURL

    var body: some View {
        let pr = target.pr
        Section {
            Button {
                openURL(pr.url)
            } label: {
                Label("Open Pull Request #\(pr.number)", systemImage: "arrow.triangle.pull")
                Text(pr.title)
            }
            if pr.failing, target.pane.agent != nil {
                Button("Fix CI", systemImage: "wrench.and.screwdriver") {
                    Haptics.selection()
                    Task {
                        do {
                            try await agents.fixCI(pr, pane: target.pane)
                            Haptics.notify(.success)
                        } catch {
                            Haptics.notify(.error)
                        }
                    }
                }
            }
            if pr.canMerge {
                Button("Merge Pull Request…", systemImage: "arrow.triangle.merge") { merging = target }
            }
        }
    }
}

/// Asks before a merge, then runs it on the computer and says if it failed.
struct PRMergeDialog: ViewModifier {
    let agents: AgentsModel?
    @Binding var merging: PRTarget?
    @State private var failure: String?

    func body(content: Content) -> some View {
        content
            .confirmationDialog(
                "Merge pull request #\(merging?.pr.number ?? 0)?",
                isPresented: Binding { merging != nil } set: { if !$0 { merging = nil } },
                titleVisibility: .visible,
                presenting: merging
            ) { target in
                Button("Merge") {
                    Task {
                        do {
                            try await (target.agents ?? agents)?.mergePR(target.pr, pane: target.pane)
                            Haptics.notify(.success)
                        } catch {
                            Haptics.notify(.error)
                            failure = error.localizedDescription
                        }
                    }
                }
                Button("Cancel", role: .cancel) {}
            } message: { target in
                Text(verbatim: "\(target.pr.title)\n\(target.pr.branch) → \(target.pr.base)")
            }
            .alert("Couldn't merge", isPresented: Binding { failure != nil } set: { if !$0 { failure = nil } }) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(failure ?? "")
            }
    }
}
