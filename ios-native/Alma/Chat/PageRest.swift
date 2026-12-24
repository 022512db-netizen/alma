import SwiftUI

/// What a row leaves until the page is still (PM-435).
///
/// Text that can be selected takes far longer to make than text that cannot,
/// and in a table every cell is a text of its own: five rows of four took a
/// frame more, in the frame the table scrolled in. Nobody selects a word of
/// a page on the move, so a table comes in without, and is given its
/// selection once the page has been still (RowsAhead), one table at a time.
@MainActor
final class PageRest {
    @Observable
    final class Wait {
        fileprivate(set) var over = false
        nonisolated init() {}
    }

    private struct Waiting { weak var wait: Wait? }
    private var waiting: [Waiting] = []
    /// Something waits: the page is to come by (`next`) once it is still.
    var asked: (() -> Void)?

    var isEmpty: Bool { !waiting.contains { $0.wait != nil } }

    func add(_ wait: Wait) {
        guard !wait.over, !waiting.contains(where: { $0.wait === wait }) else { return }
        waiting.append(Waiting(wait: wait))
        asked?()
    }

    /// Lets the one that has waited longest go on; whether there was one. A
    /// row let go in the meantime waits no more.
    @discardableResult
    func next() -> Bool {
        while !waiting.isEmpty {
            guard let wait = waiting.removeFirst().wait else { continue }
            wait.over = true
            return true
        }
        return false
    }
}

extension EnvironmentValues {
    /// The page a row is on; none in a sheet or a view of its own.
    @Entry var pageRest: PageRest? = nil
}

/// Selectable as what is round it, on a page once that has been still.
struct SelectableOnceStill: ViewModifier {
    @Environment(\.pageRest) private var rest
    @State private var wait = PageRest.Wait()

    func body(content: Content) -> some View {
        if let rest, !wait.over {
            content
                .textSelection(.disabled)
                .onAppear { rest.add(wait) }
        } else {
            content
        }
    }
}
