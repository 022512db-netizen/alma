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
    /// The height the bar's slot lets the glass have (`barSlotRoom`).
    @State private var room: CGFloat?

    /// As tall as the circles either side where the slot has the room; in
    /// a slot that clips shorter (an iPhone Duo's title strip, ~33pt) the
    /// glass fits inside it, a point clear of its edges for the rim. Glass
    /// taller than the slot lost its top and bottom to a straight cut.
    private var glassHeight: CGFloat {
        guard let room else { return Self.height }
        return min(Self.height, max(28, room - Self.rimClearance * 2))
    }

    /// Short of the usual height, the title steps down a size and the two
    /// lines close up, so both stay inside the glass.
    private var tight: Bool { glassHeight < Self.height - 6 }

    var body: some View {
        CappedWidth(cap: max(80, maxWidth - Self.inset * 2)) {
            VStack(spacing: tight ? 0 : 1) {
                HStack(spacing: 3) {
                    Text(title)
                        .font((tight ? Font.footnote : .subheadline).weight(.semibold))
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
        // Fitted to a clipping slot it is exactly the room's height;
        // elsewhere at least the circles' height, more if the type needs it.
        .frame(height: room == nil ? nil : glassHeight)
        .frame(minHeight: room == nil ? Self.height : nil)
        .floatingChrome(Capsule(), interactive: false)
        .contentShape(Capsule())
        // Held for its menu, the capsule lifts as a capsule. The default
        // preview is the view's rectangle with small corners, which cut
        // the glass's rounded top and bottom off.
        .contentShape(.contextMenuPreview, Capsule())
        .background(BarSlotRoom { if room != $0 { room = $0 } })
    }

    static var inset: CGFloat { 14 }
    /// The bar's glass circle buttons (iOS 26 toolbar items).
    static var height: CGFloat { TitleCapsuleHeight.full }
    static var rimClearance: CGFloat { TitleCapsuleHeight.clearance }
}

/// How tall a shape centred on this view can be before something above it
/// in UIKit clips it: every ancestor up to the window that clips to its
/// bounds or wears a mask cuts the room down. The bar's title slot does
/// on an iPhone Duo (its strip clipped the capsule to ~33pt), not on other
/// phones; nil until it is in a window, or when nothing clips under 200pt.
private struct BarSlotRoom: UIViewRepresentable {
    let report: (CGFloat?) -> Void

    func makeUIView(context: Context) -> Probe {
        let view = Probe()
        view.isUserInteractionEnabled = false
        view.report = report
        return view
    }

    func updateUIView(_ view: Probe, context: Context) {
        view.report = report
        view.setNeedsLayout()
    }

    final class Probe: UIView {
        var report: (CGFloat?) -> Void = { _ in }
        private var last: CGFloat??
        private var logged = false

        override func didMoveToWindow() { super.didMoveToWindow(); measure() }
        override func layoutSubviews() { super.layoutSubviews(); measure() }

        private func measure() {
            guard let window else { return }
            #if DEBUG
            DevBarClip.apply(from: self)
            #endif
            let me = convert(bounds, to: nil)
            var room = CGFloat.infinity
            var cutters: [String] = []
            var view = superview
            while let v = view, v !== window {
                var box: CGRect?
                if v.clipsToBounds || v.layer.masksToBounds { box = v.convert(v.bounds, to: nil) }
                if let mask = v.layer.mask {
                    let m = v.layer.convert(mask.frame, to: window.layer)
                    box = box.map { $0.intersection(m) } ?? m
                }
                if let box, !box.isNull {
                    let r = 2 * min(me.midY - box.minY, box.maxY - me.midY)
                    if r < room { room = r }
                    if r < 200 { cutters.append("\(type(of: v)) \(Int(box.height))") }
                }
                view = v.superview
            }
            var value: CGFloat? = room < 200 ? max(0, room) : nil
            #if DEBUG
            // ALMA_DEV_BAR_CLIP_NOFIT: the clip without the fit, as it was.
            if ProcessInfo.processInfo.environment["ALMA_DEV_BAR_CLIP_NOFIT"] != nil { value = nil }
            #endif
            if last != .some(value) {
                last = .some(value)
                if let value, value < TitleCapsuleHeight.full + 2 * TitleCapsuleHeight.clearance, !logged {
                    logged = true
                    Log.view.info("title capsule: slot clips at \(Int(value))pt — \(cutters.joined(separator: ", "))")
                }
                DispatchQueue.main.async { [report] in report(value) }
            }
        }
    }
}

/// TitleCapsule's sizes, shared with the probe.
private enum TitleCapsuleHeight {
    /// The bar's glass circle buttons (iOS 26 toolbar items).
    static let full: CGFloat = 44
    /// Kept between the glass and a clipping edge: the rim's highlight and
    /// shadow run a little past the shape.
    static let clearance: CGFloat = 1
}

#if DEBUG
/// ALMA_DEV_BAR_CLIP=<pt>: the bar's title slot clips to a band that tall,
/// centred, as an iPhone Duo's title strip does (~33pt) — the simulator's
/// bars don't. The mask goes on the nearest ancestor that holds the slot.
enum DevBarClip {
    static let height: CGFloat? = ProcessInfo.processInfo.environment["ALMA_DEV_BAR_CLIP"].flatMap { Double($0) }.map { CGFloat($0) }

    static func apply(from probe: UIView) {
        guard let height else { return }
        var view = probe.superview
        // The toolbar item's host: the first ancestor that is a UIKit bar
        // part, not SwiftUI's own hosting views.
        while let v = view {
            let name = NSStringFromClass(type(of: v))
            if !name.contains("Hosting"), !name.contains("SwiftUI"), v.bounds.height > 0 {
                if v.layer.mask == nil || v.layer.mask?.name != "devBarClip" {
                    let mask = CALayer()
                    mask.name = "devBarClip"
                    mask.backgroundColor = UIColor.black.cgColor
                    v.layer.mask = mask
                }
                let mid = probe.convert(CGPoint(x: probe.bounds.midX, y: probe.bounds.midY), to: v).y
                v.layer.mask?.frame = CGRect(x: -2000, y: mid - height / 2, width: v.bounds.width + 4000, height: height)
                return
            }
            view = v.superview
        }
    }
}
#endif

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
