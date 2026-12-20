import Foundation
import Observation

/// Work over every chat, kept until something it read changes.
///
/// ThreadsView's navigation path is its own state, so every push and pop
/// (and every tap that writes the view's state: a search bar, a toast, a
/// side switch) ran its body again, and the list was worked out again with
/// it: filtered, grouped into projects or GTD sections, nested, counted,
/// over every chat. With ~2000 chats that is a frame or more on the main
/// thread before the page could move, so every tap hitched (postmortem/374).
///
/// `compute` runs under observation tracking: whatever it read from an
/// `@Observable` model marks the value stale when it changes, and bumps
/// `generation`, which the body reads, so the view still renders the
/// change. What it read from the view's own state is `key`.
@MainActor
@Observable
final class ObservedMemo<Key: Equatable, Value> {
    private var generation = 0
    @ObservationIgnored private var key: Key?
    @ObservationIgnored private var value: Value?
    @ObservationIgnored private var stale = true
    /// How many times `compute` ran (tests).
    @ObservationIgnored private(set) var computed = 0

    init() {}

    func callAsFunction(_ key: Key, _ compute: () -> Value) -> Value {
        _ = generation
        if !stale, let value, self.key == key { return value }
        stale = false
        computed += 1
        MemoStats.computed += 1
        let v = withObservationTracking(compute) { [weak self] in
            // Called in the model's willSet, before the new value is in:
            // only mark it; the render this bump causes reads the new one.
            if Thread.isMainThread {
                MainActor.assumeIsolated { self?.invalidate() }
            } else {
                Task { @MainActor in self?.invalidate() }
            }
        }
        self.key = key
        value = v
        return v
    }

    private func invalidate() {
        guard !stale else { return }
        stale = true
        generation &+= 1
    }
}

/// How many times any `ObservedMemo` worked its value out (tests).
@MainActor
enum MemoStats {
    static var computed = 0
}
