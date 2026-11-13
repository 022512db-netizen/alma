// Folding a list section. A List takes rows out by fading them where they
// stand while everything below slides up over them, so for a moment the
// next header ran across the text of the rows going away. Here the rows
// go in two steps that never overlap: folding, they fade out first and
// only then leave, so the sections below slide into empty space; unfolding,
// the space opens first and the rows fade in as it settles. The header's
// chevron and count answer at once, on the tap.

import SwiftUI

@MainActor @Observable
final class SectionFolds {
    /// Sections whose rows are fading out, still in the list.
    private var closing: Set<String> = []
    /// Sections whose rows are in the list again, not yet faded in.
    private var opening: Set<String> = []
    private var pending: [String: Task<Void, Never>] = [:]

    static let fadeOut = Animation.timingCurve(0.23, 1, 0.32, 1, duration: 0.12)
    static let fadeIn = Animation.timingCurve(0.23, 1, 0.32, 1, duration: 0.2)

    /// Whether the rows of `key` are see-through now.
    func hidden(_ key: String) -> Bool { closing.contains(key) || opening.contains(key) }

    /// Whether the header of `key` shows the section folded: it turns on the tap.
    func looksFolded(_ key: String, _ folded: Bool) -> Bool { folded || closing.contains(key) }

    func toggle(_ key: String, folded: Binding<Bool>) {
        pending.removeValue(forKey: key)?.cancel()
        if closing.contains(key) {
            // Tapped again while fading out: back, from where it is.
            withAnimation(Self.fadeIn) { _ = closing.remove(key) }
        } else if folded.wrappedValue {
            withAnimation(Motion.snappy) {
                opening.insert(key)
                folded.wrappedValue = false
            }
            pending[key] = Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(90))
                guard let self, !Task.isCancelled else { return }
                withAnimation(Self.fadeIn) { _ = opening.remove(key) }
            }
        } else {
            withAnimation(Self.fadeOut) {
                _ = opening.remove(key)
                closing.insert(key)
            }
            pending[key] = Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(100))
                guard let self, !Task.isCancelled else { return }
                withAnimation(Motion.snappy) {
                    folded.wrappedValue = true
                    _ = closing.remove(key)
                }
            }
        }
    }
}

/// The header of a folding section: its title, the count while folded, a
/// chevron that turns.
struct FoldHeader: View {
    let title: LocalizedStringKey
    let count: Int
    let folded: Bool
    let toggle: () -> Void

    var body: some View {
        Button(action: toggle) {
            HStack(spacing: 6) {
                Text(title)
                if folded {
                    Text(count, format: .number)
                        .fontWeight(.regular)
                        .monospacedDigit()
                        .transition(.opacity)
                }
                Spacer(minLength: 0)
                Image(systemName: "chevron.down")
                    .font(.caption2.weight(.semibold))
                    .rotationEffect(.degrees(folded ? -90 : 0))
            }
            .font(.footnote.weight(.semibold))
            .foregroundStyle(Theme.Text.secondary)
            .contentShape(Rectangle())
            .animation(Motion.snappy, value: folded)
        }
        .buttonStyle(.plain)
        .textCase(nil)
        .accessibilityValue(folded ? "Collapsed" : "Expanded")
    }
}

extension View {
    /// A row of a folding section: see-through while its section folds or unfolds.
    func foldingRow(_ folds: SectionFolds, _ key: String) -> some View {
        let hidden = folds.hidden(key)
        // The rules between rows go with them, or they stand in the gap.
        return opacity(hidden ? 0 : 1)
            .listRowSeparator(hidden ? .hidden : .automatic)
            .allowsHitTesting(!hidden)
    }
}
