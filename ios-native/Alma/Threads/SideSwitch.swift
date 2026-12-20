// A phone's chat list and herdr's list are laid out as the desktop's
// sidebar (Discord: Alex): the computer's name on top, then one switch for
// Alma, herdr and the computer's screen (the desktop's SidebarSideToggle,
// hds_toggle.go), the list, and along the foot Settings and the layout on
// the left, a new chat on the right.

import SwiftUI

enum SidebarSide: Hashable {
    case alma, herdr, screen
}

extension EnvironmentValues {
    /// Set over herdr's list on a phone: picks the other side of the
    /// switch (the chats, or the computer's screen).
    @Entry var sidebarSidePick: ((SidebarSide) -> Void)? = nil
    /// …and opens Settings, and pairs one more computer, as the chats' foot
    /// and title do: herdr's list keeps them where the chats have them.
    @Entry var sidebarSettings: (() -> Void)? = nil
    @Entry var sidebarAddMac: (() -> Void)? = nil
}

/// A phone's search field over the list, shown by pulling the list down
/// past its top (the chats' and herdr's alike).
struct SidebarSearchField: View {
    @Binding var query: String
    var focused: FocusState<Bool>.Binding
    var identifier: String
    let cancel: () -> Void

    var body: some View {
        HStack(spacing: 8) {
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                TextField("Search", text: $query)
                    .focused(focused)
                    .submitLabel(.search)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .onSubmit { focused.wrappedValue = false }
                    .accessibilityIdentifier(identifier)
                if !query.isEmpty {
                    Button {
                        query = ""
                    } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Clear Search")
                }
            }
            .padding(.horizontal, 10)
            .frame(height: 36)
            .background(Color(.tertiarySystemFill), in: Capsule())
            .contentShape(Capsule())
            .onTapGesture { focused.wrappedValue = true }
            if focused.wrappedValue || !query.isEmpty {
                Button("Cancel", action: cancel)
                    .transition(.opacity)
            }
        }
        .animation(Motion.snappy, value: focused.wrappedValue)
    }
}

/// The gear at the foot of a phone's list, on the left.
struct SidebarSettingsButton: View {
    let settings: () -> Void

    var body: some View {
        Button {
            Haptics.selection()
            settings()
        } label: {
            Image(systemName: "gearshape").desktopUpdateDot()
                .frame(width: 36, height: 36)
                .contentShape(Rectangle())
        }
        .accessibilityLabel("Settings")
        .accessibilityIdentifier("threadsSettings")
    }
}

/// The raised thumb's fill. Out here, not in `body`: a closure written in a
/// view's body runs on the main actor, and SwiftUI resolves a dynamic
/// colour on its render thread too, where that check trapped and the app
/// crashed while the Duo's list slid between the chats and herdr.
private let sideSwitchThumb = Color(UIColor { $0.userInterfaceStyle == .dark ? .systemGray2 : .white })

/// Alma | herdr | Remote Desktop, each with its icon as on the desktop's
/// switch (hds_toggle.go: the app icon, herdr's ram, a monitor; Discord:
/// Alex). The side shown stays picked; picking another hands it to
/// `pick`, which goes there. Supports both tap and 1:1 finger-tracking drag
/// across segments, with an optional live Alma↔herdr progress callback.
struct SideSwitch: View {
    let side: SidebarSide
    /// herdr is set up on the computer.
    var herdr = true
    /// Alma's side: off when the computer is set to Use herdr only.
    var alma = true
    /// Live drag progress between Alma (0) and herdr (1) while dragging; nil when idle.
    var onDragProgress: ((CGFloat?) -> Void)? = nil
    /// The track is a glass capsule of its own (beside a page, where the
    /// band is see-through), not a grey fill: a fill inside a glass ring
    /// read as two capsules, one in the other (Discord: yetone, an open
    /// Duo's herdr list, "丑得要死").
    var glass = false
    let pick: (SidebarSide) -> Void

    @State private var dragThumbX: CGFloat? = nil
    @State private var hoveredIndex: Int? = nil
    @Environment(\.dynamicTypeSize) private var typeSize

    /// What each segment says: its full name, a short one, or only its icon.
    /// All segments say the same kind, so one never reads cut off beside
    /// another that doesn't (Discord: yetone, "远程桌面" clipped in an open
    /// Duo's narrow list, "也太丑了").
    enum Labels: String { case full, short, icons }

    /// Space a segment needs around its words: the icon, the gap after it,
    /// and a margin each side.
    static let segmentChrome: CGFloat = 16 + 5 + 2 * 8

    /// The longest kind of name that fits every segment whole at `width`,
    /// measured in `font` (the picked segment's weight, the wider one).
    static func labels(segmentWidth width: CGFloat, full: [String], short: [String], font: UIFont) -> Labels {
        func fits(_ titles: [String]) -> Bool {
            titles.allSatisfy { ceil(($0 as NSString).size(withAttributes: [.font: font]).width) + segmentChrome <= width }
        }
        if fits(full) { return .full }
        if fits(short) { return .short }
        return .icons
    }

    private var labelFont: UIFont {
        let base = UIFont.preferredFont(forTextStyle: .footnote,
                                        compatibleWith: UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(typeSize)))
        return .systemFont(ofSize: base.pointSize, weight: .semibold)
    }

    private var sides: [SidebarSide] {
        (alma || side == .alma ? [.alma] : []) + (herdr || side == .herdr ? [.herdr] : []) + [.screen]
    }

    private var activeIndex: Int {
        sides.firstIndex(of: side) ?? 0
    }

    var body: some View {
        let items = sides
        let count = max(1, items.count)
        let currentIdx = activeIndex
        GeometryReader { geo in
            let inset: CGFloat = 2
            let innerW = max(1, geo.size.width - inset * 2)
            let segW = innerW / CGFloat(count)
            let maxX = innerW - segW
            let restingX = CGFloat(currentIdx) * segW
            let thumbX = min(max(dragThumbX ?? restingX, 0), maxX)
            let highlightedIdx = hoveredIndex ?? currentIdx
            let labels = Self.labels(segmentWidth: segW, full: items.map(title), short: items.map(shortTitle), font: labelFont)

            ZStack(alignment: .leading) {
                if !glass {
                    Capsule()
                        .fill(Color(.tertiarySystemFill))
                }

                // Sliding raised pill thumb: tracks the finger 1:1 during drag,
                // springs smoothly on tap or release.
                Capsule()
                    .fill(sideSwitchThumb)
                    // One shadow radius: an animated radius blurred anew every frame of the lift.
                    .shadow(color: .black.opacity(dragThumbX != nil ? 0.14 : 0.08), radius: 3, y: 1)
                    .frame(width: segW, height: geo.size.height - inset * 2)
                    .scaleEffect(dragThumbX != nil ? 1.03 : 1.0)
                    .offset(x: inset + thumbX)
                    .animation(dragThumbX == nil ? Motion.snappy : nil, value: currentIdx)
                    .animation(Motion.press, value: dragThumbX != nil)

                HStack(spacing: 0) {
                    ForEach(Array(items.enumerated()), id: \.element) { idx, s in
                        segment(s, labels: labels, highlighted: idx == highlightedIdx, selected: s == side)
                    }
                }
                .padding(inset)
            }
            .contentShape(Capsule())
            .simultaneousGesture(
                DragGesture(minimumDistance: 8, coordinateSpace: .local)
                    .onChanged { value in
                        let rawX = value.location.x - inset - segW / 2
                        let clampedX = min(max(rawX, 0), maxX)
                        dragThumbX = clampedX
                        let idx = min(max(Int((value.location.x - inset) / segW), 0), count - 1)
                        if hoveredIndex != idx {
                            hoveredIndex = idx
                            Haptics.selection()
                        }
                        if items.first == .alma, items.contains(.herdr), segW > 0 {
                            let p = min(max(clampedX / segW, 0), 1)
                            onDragProgress?(p)
                        }
                    }
                    .onEnded { value in
                        let idx = min(max(Int((value.location.x - inset) / segW), 0), count - 1)
                        let target = items[idx]
                        withAnimation(Motion.snappy) {
                            dragThumbX = nil
                            hoveredIndex = nil
                        }
                        onDragProgress?(nil)
                        if target != side {
                            pick(target)
                        }
                    }
            )
        }
        .frame(height: 32)
        .floatingChrome(Capsule(), when: glass)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sidebarSideSwitch")
    }

    private func segment(_ s: SidebarSide, labels: Labels, highlighted: Bool, selected: Bool) -> some View {
        Button {
            guard !selected else { return }
            Haptics.selection()
            pick(s)
        } label: {
            HStack(spacing: 5) {
                icon(s)
                switch labels {
                case .full: Text(title(s)).lineLimit(1)
                case .short: Text(shortTitle(s)).lineLimit(1)
                case .icons: EmptyView()
                }
            }
            .font(.footnote.weight(highlighted ? .semibold : .medium))
            .foregroundStyle(highlighted ? AnyShapeStyle(.primary) : AnyShapeStyle(.secondary))
            .frame(maxWidth: .infinity)
            .frame(height: 28)
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(title(s)))
        .accessibilityAddTraits(selected ? .isSelected : [])
        .accessibilityIdentifier("side.\(s)")
    }

    private func title(_ s: SidebarSide) -> String {
        switch s {
        case .alma: "Alma"
        case .herdr: "herdr"
        case .screen: String(localized: "Remote Desktop")
        }
    }

    /// A narrower name where the full one doesn't fit: the computer's
    /// screen is just "Desktop" beside Alma and herdr.
    private func shortTitle(_ s: SidebarSide) -> String {
        switch s {
        case .screen: String(localized: "Desktop")
        default: title(s)
        }
    }

    @ViewBuilder
    private func icon(_ s: SidebarSide) -> some View {
        switch s {
        case .alma:
            Image(AppIconStore.shared.current.displayAssetName)
                .resizable()
                .scaledToFit()
                .frame(width: 16, height: 16)
                .clipShape(RoundedRectangle(cornerRadius: 3.6, style: .continuous))
        case .herdr:
            Image("HerdrMark")
                .resizable()
                .scaledToFit()
                .frame(width: 15, height: 15)
        case .screen:
            Image(systemName: "display")
                .font(.system(size: 12, weight: .semibold))
                .frame(width: 16, height: 16)
        }
    }
}

/// Settings and the list's layout at the foot of a phone's list, on the
/// left, as the desktop sidebar's footer has them.
struct SidebarFootTools: View {
    @Binding var layout: ThreadsLayout
    let settings: () -> Void

    var body: some View {
        HStack(spacing: 4) {
            SidebarSettingsButton(settings: settings)
            Menu {
                Picker("Layout", selection: $layout) {
                    ForEach(ThreadsLayout.allCases, id: \.self) { l in
                        Label(l.label, systemImage: l.symbol).tag(l)
                    }
                }
                if layout != .recents {
                    Divider()
                    ChatSortPicker(layout: layout)
                }
            } label: {
                Image(systemName: layout.symbol)
                    .frame(width: 36, height: 36)
                    .contentShape(Rectangle())
            }
            .accessibilityLabel("Layout")
            .accessibilityValue(layout.label)
            .accessibilityIdentifier("threadsLayoutMenu")
        }
        .font(.system(size: 17, weight: .medium))
    }
}

extension ThreadsLayout {
    var symbol: String {
        switch self {
        case .recents: "clock"
        case .projects: "folder"
        case .gtd: "checklist"
        }
    }
}
