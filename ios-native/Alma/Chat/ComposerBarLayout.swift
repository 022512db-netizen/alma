import SwiftUI

/// The composer's bar. As a pill (Alma's own chat, at every length of the
/// draft): the leading button (+) on the left, the field, then the other
/// buttons on the right, bottoms aligned (Discord: Alex), so a longer
/// draft only makes the field taller. As a card (a conversation, always):
/// the field across the whole width, and under it the leading buttons
/// (+, the conversation's tools) on the left, the rest on the right. The
/// same views either way, so the field keeps its focus through a hold,
/// which turns the card into the pill, and the change animates as a move.
struct ComposerBarLayout: Layout {
    var card: Bool
    var spacing: CGFloat = 2
    /// Between the field and the buttons' row, as a card.
    var rowGap: CGFloat = 2

    /// Marks the button that sits on the left of the card's lower row.
    struct Leading: LayoutValueKey {
        static let defaultValue = false
    }

    /// Marks the leading button that, as a card, takes a line of its own
    /// above the row rather than be cut short in it: the model, whose whole
    /// name a router's long ones ("deepseek-ai/DeepSeek-V3.2-Exp", and where
    /// it comes from) lost to the row's ellipsis (X: @iamforu_).
    struct OwnLine: LayoutValueKey {
        static let defaultValue = false
    }

    /// The `OwnLine` button and its height on a line of its own, when the
    /// row, after everything else in it, has less room than it asks for.
    private func ownLine(width: CGFloat, subviews: Subviews) -> (view: LayoutSubview, height: CGFloat)? {
        let buttons = subviews.dropFirst()
        guard let view = buttons.first(where: { $0[OwnLine.self] }) else { return nil }
        let taken = buttons.filter { $0 != view }.reduce(CGFloat(0)) {
            let w = $1.sizeThatFits(.unspecified).width
            return $0 + w + (w > 0 ? spacing : 0)
        }
        guard view.sizeThatFits(.unspecified).width > width - taken else { return nil }
        return (view, view.sizeThatFits(ProposedViewSize(width: width, height: nil)).height)
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let field = subviews.first else { return .zero }
        let buttons = subviews.dropFirst().map { $0.sizeThatFits(.unspecified) }
        let buttonsHeight = buttons.map(\.height).max() ?? 0
        let width = proposal.width ?? 320
        if card {
            let fh = field.sizeThatFits(ProposedViewSize(width: width, height: nil)).height
            if let own = ownLine(width: width, subviews: subviews) {
                let row = subviews.dropFirst().filter { $0 != own.view }.map { $0.sizeThatFits(.unspecified).height }.max() ?? 0
                return CGSize(width: width, height: fh + rowGap + own.height + rowGap + row)
            }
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
            // The model's name with no room in the row: on its own line
            // between the field and the row, as wide as the card.
            let own = ownLine(width: bounds.width, subviews: subviews)
            if let own {
                let fh = field.sizeThatFits(fieldProposal).height
                own.view.place(at: CGPoint(x: bounds.minX, y: bounds.minY + fh + rowGap), anchor: .topLeading,
                               proposal: ProposedViewSize(width: bounds.width, height: nil))
            }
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
            for b in buttons where b[Leading.self] && b != own?.view {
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
