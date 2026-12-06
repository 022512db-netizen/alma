import SwiftUI
import UIKit

/// The composer's bar. As a pill: the leading button (+) on the left, the
/// field, then the other buttons on the right, bottoms aligned (Discord: Alex). As a card: the field across the whole width,
/// and under it the leading buttons (+, a conversation's tools) on the
/// left, the rest on the right. The same views either way, so the field keeps its focus and
/// the change animates as a move.
struct ComposerBarLayout: Layout {
    var card: Bool
    var spacing: CGFloat = 2
    /// Between the field and the buttons' row, as a card.
    var rowGap: CGFloat = 2

    /// Marks the button that sits on the left of the card's lower row.
    struct Leading: LayoutValueKey {
        static let defaultValue = false
    }

    /// Whether `text` needs more than one line of the pill whose bar is
    /// `barWidth` wide (or holds a line break): then the bar is a card.
    /// With `pieces` (ComposerView's glass pieces) + and send are 48pt
    /// circles 6pt off the field, whose capsule insets the words 14 and 10.
    static func wraps(_ text: String, barWidth: CGFloat, pieces: Bool = false,
                      font: UIFont = .almaBody) -> Bool {
        guard !text.isEmpty, barWidth > 0 else { return false }
        if text.contains("\n") { return true }
        // The pill's field: the bar less its padding, + and send, and the field's own inset.
        let width = pieces ? barWidth - 48 - 48 - 6 - 6 - 14 - 10 : barWidth - 16 - 36 - 36 - 4 - 4
        guard width > 40 else { return false }
        let h = (text as NSString).boundingRect(with: CGSize(width: width, height: .greatestFiniteMagnitude),
                                                options: [.usesLineFragmentOrigin, .usesFontLeading],
                                                attributes: [.font: font], context: nil).height
        return h > font.lineHeight * 1.5
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let field = subviews.first else { return .zero }
        let buttons = subviews.dropFirst().map { $0.sizeThatFits(.unspecified) }
        let buttonsHeight = buttons.map(\.height).max() ?? 0
        let width = proposal.width ?? 320
        if card {
            let fh = field.sizeThatFits(ProposedViewSize(width: width, height: nil)).height
            return CGSize(width: width, height: fh + (buttons.isEmpty ? 0 : rowGap + buttonsHeight))
        }
        // A slot with nothing in it (send, between sends) takes no spacing.
        let taken = buttons.reduce(0) { $0 + $1.width + ($1.width > 0 ? spacing : 0) }
        let fh = field.sizeThatFits(ProposedViewSize(width: max(0, width - taken), height: nil)).height
        return CGSize(width: width, height: max(fh, buttonsHeight))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard let field = subviews.first else { return }
        let buttons = Array(subviews.dropFirst())
        if card {
            let fieldProposal = ProposedViewSize(width: bounds.width, height: nil)
            field.place(at: bounds.origin, anchor: .topLeading, proposal: fieldProposal)
            var x = bounds.maxX
            for b in buttons.reversed() where !b[Leading.self] {
                let size = b.sizeThatFits(.unspecified)
                b.place(at: CGPoint(x: x, y: bounds.maxY), anchor: .bottomTrailing, proposal: .unspecified)
                x -= size.width + (size.width > 0 ? spacing : 0)
            }
            // The leading buttons left to right (+, then a conversation's
            // tools); one that would run into the right side's gets what
            // room is left, and a label in it ends in an ellipsis.
            var left = bounds.minX
            for b in buttons where b[Leading.self] {
                let ideal = b.sizeThatFits(.unspecified)
                let room = max(0, x - left)
                let proposal = ideal.width > room ? ProposedViewSize(width: room, height: ideal.height) : .unspecified
                let width = ideal.width > room ? b.sizeThatFits(proposal).width : ideal.width
                b.place(at: CGPoint(x: left, y: bounds.maxY), anchor: .bottomLeading, proposal: proposal)
                left += width + (width > 0 ? spacing : 0)
            }
            return
        }
        var x = bounds.maxX
        for b in buttons.reversed() where !b[Leading.self] {
            let size = b.sizeThatFits(.unspecified)
            b.place(at: CGPoint(x: x, y: bounds.maxY), anchor: .bottomTrailing, proposal: .unspecified)
            x -= size.width + (size.width > 0 ? spacing : 0)
        }
        var left = bounds.minX
        for b in buttons where b[Leading.self] {
            let size = b.sizeThatFits(.unspecified)
            b.place(at: CGPoint(x: left, y: bounds.maxY), anchor: .bottomLeading, proposal: .unspecified)
            left += size.width + (size.width > 0 ? spacing : 0)
        }
        let fieldWidth = max(0, x - left)
        let fh = field.sizeThatFits(ProposedViewSize(width: fieldWidth, height: nil)).height
        field.place(at: CGPoint(x: left, y: bounds.maxY - fh), anchor: .topLeading,
                    proposal: ProposedViewSize(width: fieldWidth, height: fh))
    }
}
