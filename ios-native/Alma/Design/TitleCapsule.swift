import SwiftUI

/// A page's title in the middle of the bar, drawn as Amp draws it on a
/// phone: a glass capsule floating over the conversation, the name on top
/// and, under it, what the page is about as small marked tokens — where it
/// lives (a folder), what answers (a model's or an agent's mark), whether it
/// is pinned. One grey line of words joined by dots read as a footnote; the
/// marks read at a glance and the capsule makes the whole thing one control.
///
/// The capsule hugs its content and never grows past `maxWidth`, so a short
/// title stays a small pill and a long one truncates instead of running
/// under the buttons either side.
struct TitleCapsule<Meta: View>: View {
    let title: String
    var chevron = false
    let maxWidth: CGFloat
    @ViewBuilder var meta: Meta

    var body: some View {
        CappedWidth(cap: max(80, maxWidth - Self.inset * 2)) {
            VStack(spacing: 1) {
                HStack(spacing: 3) {
                    Text(title)
                        .font(.subheadline.weight(.semibold))
                        .lineLimit(1)
                    if chevron {
                        Image(systemName: "chevron.down")
                            .font(.system(size: 8, weight: .bold))
                            .foregroundStyle(Theme.Text.tertiary)
                    }
                }
                HStack(spacing: 8) { meta }
                    .font(.caption2.weight(.medium))
                    .foregroundStyle(Theme.Text.secondary)
                    .lineLimit(1)
            }
        }
        .foregroundStyle(Theme.Text.primary)
        .padding(.horizontal, Self.inset)
        // As tall as the bar's circle buttons either side, so the three
        // read as one row of glass.
        .frame(minHeight: Self.height)
        .floatingChrome(Capsule(), interactive: false)
        .contentShape(Capsule())
        // Held for its menu, the capsule lifts as a capsule. The default
        // preview is the view's rectangle with small corners, which cut
        // the glass's rounded top and bottom off.
        .contentShape(.contextMenuPreview, Capsule())
    }

    static var inset: CGFloat { 14 }
    /// The bar's glass circle buttons (iOS 26 toolbar items).
    static var height: CGFloat { 44 }
}

/// One token under a capsule title: a small mark and, when there is one,
/// a word. The word gives way first when the capsule runs out of room,
/// down to a few letters, and then goes.
struct TitleToken<Icon: View>: View {
    var text: String?
    var icon: Icon

    init(text: String?, @ViewBuilder icon: () -> Icon) {
        self.text = text
        self.icon = icon()
    }

    var body: some View {
        TokenLayout {
            icon.imageScale(.small)
            if let text, !text.isEmpty {
                Text(text).truncationMode(.tail)
            }
        }
    }
}

/// A token's mark and word side by side. Too narrow for a few letters, the
/// word goes and the mark stays: an ellipsis alone after a folder read as a
/// stray dot.
private struct TokenLayout: Layout {
    static let gap: CGFloat = 3
    static let minWord: CGFloat = 24

    private func sizes(_ proposal: ProposedViewSize, _ subviews: Subviews) -> (CGSize, CGSize?) {
        let mark = subviews[0].sizeThatFits(.unspecified)
        guard subviews.count > 1 else { return (mark, nil) }
        guard let width = proposal.width else {
            return (mark, subviews[1].sizeThatFits(ProposedViewSize(width: nil, height: proposal.height)))
        }
        let room = width - mark.width - Self.gap
        // A short word ("模型") is narrower than the floor: it goes only
        // when it doesn't fit whole.
        let whole = subviews[1].sizeThatFits(ProposedViewSize(width: nil, height: proposal.height))
        guard room >= min(Self.minWord, whole.width) else { return (mark, nil) }
        return (mark, room >= whole.width ? whole : subviews[1].sizeThatFits(ProposedViewSize(width: room, height: proposal.height)))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard !subviews.isEmpty else { return .zero }
        let (mark, word) = sizes(proposal, subviews)
        guard let word else { return mark }
        return CGSize(width: mark.width + Self.gap + word.width, height: max(mark.height, word.height))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        guard !subviews.isEmpty else { return }
        let (mark, word) = sizes(ProposedViewSize(width: bounds.width, height: proposal.height), subviews)
        subviews[0].place(at: CGPoint(x: bounds.minX, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(mark))
        guard subviews.count > 1 else { return }
        if let word {
            subviews[1].place(at: CGPoint(x: bounds.minX + mark.width + Self.gap, y: bounds.midY), anchor: .leading, proposal: ProposedViewSize(word))
        } else {
            // Out of room: the word is placed out of sight, with no size.
            subviews[1].place(at: CGPoint(x: -10_000, y: -10_000), proposal: .zero)
        }
    }
}

extension TitleToken where Icon == Image {
    init(_ text: String?, systemImage: String) {
        self.text = text
        icon = Image(systemName: systemImage)
    }
}

/// Lays its one child out at its own width, never wider than `cap` (or the
/// width offered, if less): a `.frame(maxWidth:)` would stretch to the cap
/// whenever more is offered, and the bar offers its middle item all it has.
private struct CappedWidth: Layout {
    let cap: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        guard let child = subviews.first else { return .zero }
        let width = min(proposal.width ?? cap, cap)
        let size = child.sizeThatFits(ProposedViewSize(width: width, height: proposal.height))
        return CGSize(width: min(size.width, width), height: size.height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }
}

/// A model's mark for a title token: Claude's for Claude models, a plain
/// sparkle for the rest. Drawn in the token's own colour.
struct ModelMark: View {
    let modelID: String?
    @ScaledMetric(relativeTo: .caption2) private var size: CGFloat = 10

    var body: some View {
        if let id = modelID?.lowercased(), id.contains("claude") || id.contains("anthropic") {
            Image("AgentClaude")
                .resizable()
                .scaledToFit()
                .frame(width: size, height: size)
        } else {
            Image(systemName: "sparkle")
        }
    }
}
