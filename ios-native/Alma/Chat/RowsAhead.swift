import SwiftUI
import UIKit

/// Rows of the conversation built before the page reaches them.
///
/// A reply with a code block, a table and a picture takes several frames to
/// build, lay out and draw, and the list builds a row in the very frame it
/// scrolls in, so the page stopped under the finger once for every long
/// reply. While the page is still, the rows of the next screen, on the side
/// it was last scrolled towards, are built here one at a time and wait
/// beside the list, in the window, so that they are laid out and drawn. A
/// cell that comes to show one takes it as it is (BuiltRowView); a row that
/// is not here, or has changed since, is built by its cell as ever.
@MainActor
final class RowsAhead {
    /// How far ahead rows are built, in heights of the page.
    static let reach: CGFloat = 1
    /// No more rows than this wait, however short they are.
    static let most = 24
    /// How long the page has to have been still.
    static let still: TimeInterval = 0.12
    /// How long after a chat is opened, or shown again.
    static let settled: TimeInterval = 0.6

    /// Rows built: waiting here, or in a cell and gone with it.
    private(set) var rows: [ChatListItem: BuiltRow] = [:]
    let room = RowRoom()

    /// Whether the page goes down. A chat opens at its end: up it is.
    private(set) var down = false
    private var lastY: CGFloat = 0
    private var quietAt: CFTimeInterval = 0
    private var due = false

    /// Builds or lets go of what the page now needs, a row at most; whether
    /// there is more to do. Not called while the page moves.
    var step: (() -> Bool)?

    func attach(to page: UIView, list: UIScrollView) {
        room.list = list
        page.addSubview(room)
    }

    /// The page moved to `y`: rows are built once it is still. Only a page
    /// scrolled there says where it goes next, not one put there (older
    /// messages loaded above, a jump).
    func moved(to y: CGFloat, scrolled: Bool) {
        if !scrolled {
            lastY = y
        } else if abs(y - lastY) > 8 {
            down = y > lastY
            lastY = y
        }
        wake(after: Self.still)
    }

    func wake(after seconds: TimeInterval) {
        quietAt = max(quietAt, CACurrentMediaTime() + seconds)
        guard !due else { return }
        due = true
        fire(after: seconds)
    }

    // One call is under way at a time: a frame of scrolling costs a date.
    private func fire(after seconds: TimeInterval) {
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds) { [weak self] in
            MainActor.assumeIsolated { self?.fired() }
        }
    }

    private func fired() {
        let wait = quietAt - CACurrentMediaTime()
        if wait > 0.001 { return fire(after: wait) }
        // A frame between two rows, for whatever else is waiting.
        if step?() == true { return fire(after: 1.0 / 40) }
        due = false
    }

    /// Opens at the end again.
    func reset() {
        letGoAll()
        down = false
        lastY = 0
    }

    /// Lists a row its cell has just built.
    func list(_ row: BuiltRow) {
        letGo(row.item)
        rows[row.item] = row
        row.cellLeft = { [weak self] row in
            if self?.rows[row.item] === row { self?.rows[row.item] = nil }
        }
    }

    /// Has a row wait, laid out as in a cell `width` wide.
    func add(_ row: BuiltRow, width: CGFloat) {
        list(row)
        row.content.translatesAutoresizingMaskIntoConstraints = true
        room.addSubview(row.content)
        let size = row.content.systemLayoutSizeFitting(
            CGSize(width: width, height: 0), withHorizontalFittingPriority: .required, verticalFittingPriority: .fittingSizeLevel)
        row.content.frame = CGRect(x: 0, y: 0, width: width, height: size.height)
        row.content.layoutIfNeeded()
    }

    /// A row in a cell stays there and goes with it.
    func letGo(_ item: ChatListItem) {
        guard let row = rows.removeValue(forKey: item) else { return }
        if row.content.superview === room { row.content.removeFromSuperview() }
    }

    func keep(only items: Set<ChatListItem>) {
        for item in rows.keys where !items.contains(item) { letGo(item) }
    }

    func letGoAll() { keep(only: []) }
}

/// Where rows wait: far beside the list, not in it, where every one of them
/// moved with each scrolled frame and was placed again. A scroll view too,
/// for it takes the safe area in, as the list does: in a plain view a row
/// was laid out with the navigation bar's height on top of its own, and once
/// more, without it, in its cell.
final class RowRoom: UIScrollView {
    /// The list its rows are of, for a row that looks for it (SwipeReply).
    weak var list: UIScrollView?

    init() {
        super.init(frame: CGRect(x: 20_000, y: 0, width: 1, height: 1))
        contentInsetAdjustmentBehavior = .always
        scrollsToTop = false
        showsVerticalScrollIndicator = false
        showsHorizontalScrollIndicator = false
        isScrollEnabled = false
        isUserInteractionEnabled = false
        accessibilityElementsHidden = true
    }

    required init?(coder: NSCoder) { fatalError("not used") }
}

/// A row of the conversation, built.
@MainActor
final class BuiltRow {
    let item: ChatListItem
    /// What its content reads (CellPayloadBox, MoreCell).
    let box: AnyObject
    let content: UIView & UIContentView
    /// Its cell went on to show another row: it is not kept, so that a long
    /// scroll leaves no rows behind.
    var cellLeft: ((BuiltRow) -> Void)?
    /// Its view shows another row by now.
    private(set) var spent = false
    var height: CGFloat { content.bounds.height }

    init(item: ChatListItem, box: AnyObject, content: UIView & UIContentView) {
        self.item = item
        self.box = box
        self.content = content
    }

    func giveView() -> UIView & UIContentView {
        cellLeft?(self)
        spent = true
        return content
    }
}

/// Has a cell show a row already built.
struct BuiltRowConfiguration: UIContentConfiguration {
    let row: BuiltRow

    @MainActor func makeContentView() -> UIView & UIContentView { BuiltRowView(self) }
    nonisolated func updated(for state: UIConfigurationState) -> BuiltRowConfiguration { self }
}

final class BuiltRowView: UIView, UIContentView {
    private var shown: BuiltRowConfiguration
    var configuration: UIContentConfiguration {
        get { shown }
        set {
            guard let next = newValue as? BuiltRowConfiguration else { return }
            if next.row !== shown.row {
                leave()
                let last = shown.row.content
                if last !== next.row.content, last.superview === self { last.removeFromSuperview() }
                invalidateIntrinsicContentSize()
            }
            shown = next
            take()
        }
    }

    func supports(_ configuration: UIContentConfiguration) -> Bool { configuration is BuiltRowConfiguration }

    init(_ configuration: BuiltRowConfiguration) {
        shown = configuration
        super.init(frame: configuration.row.content.bounds)
        take()
    }

    required init?(coder: NSCoder) { fatalError("not used") }

    /// As high as its row. The list may ask while the row waits for the
    /// page, and it stays there.
    override func systemLayoutSizeFitting(_ target: CGSize, withHorizontalFittingPriority h: UILayoutPriority, verticalFittingPriority v: UILayoutPriority) -> CGSize {
        let content = shown.row.content
        if content.superview !== self {
            if content.bounds.width == target.width, content.bounds.height > 0 { return content.bounds.size }
            take()
        }
        return content.systemLayoutSizeFitting(target, withHorizontalFittingPriority: h, verticalFittingPriority: v)
    }

    private func take() {
        let content = shown.row.content
        guard content.superview !== self, !shown.row.spent else { return }
        content.translatesAutoresizingMaskIntoConstraints = false
        addSubview(content)
        NSLayoutConstraint.activate([
            content.leadingAnchor.constraint(equalTo: leadingAnchor),
            content.trailingAnchor.constraint(equalTo: trailingAnchor),
            content.topAnchor.constraint(equalTo: topAnchor),
            content.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])
    }

    /// Another cell may have the row by now.
    private func leave() {
        if shown.row.content.superview === self { shown.row.cellLeft?(shown.row) }
    }

    override func willMove(toSuperview next: UIView?) {
        super.willMove(toSuperview: next)
        if next == nil { leave() }
    }
}
