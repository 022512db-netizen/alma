// Unified top hub card (Alma, Bots, Rooms), sleek layout tabs, and the
// bottom search fade for the chat list. One serene surface with concentric
// corners, quiet section headers, and soft borderless controls.

import SwiftUI

/// Visual tokens for the unified top hub card (Alma + Bots + Rooms).
/// Shares `Theme.Surface.card` with Projects and GTD cards so switching
/// layouts never shifts tone or horizontal geometry.
enum BotsCardSurface {
    static let cornerRadius: CGFloat = 22
    static let rowHorizontalInset: CGFloat = 6
    /// Mathematically concentric with `cornerRadius` (22 - 6 = 16).
    static let innerCornerRadius: CGFloat = cornerRadius - rowHorizontalInset
    static let contentPadding: CGFloat = 14
    static let fill: Color = Theme.Surface.card
    static let edge: Color = Theme.dynA(0x1c1c21, 0.045, 0xffffff, 0.055)
    static let heroDivider: Color = Theme.Palette.line2.opacity(0.75)
    static let sectionDivider: Color = Theme.Palette.line2.opacity(0.45)
    static let actionFill: Color = Theme.dynA(0x1c1c21, 0.05, 0xffffff, 0.065)
    static let roomBadgeFill: Color = Theme.dyn(0xe6e6ec, 0x2f2f36)
}

/// Clean underline tab strip for Recents | Projects | GTD beside a page
/// (iPad, Duo), matching `SideSwitch`'s calm typographic language instead
/// of a heavy capsule segmented control. Supports tap and interactive
/// horizontal drag across all tabs.
struct LayoutTabBar: View {
    @Binding var selection: ThreadsLayout

    @State private var dragX: CGFloat? = nil
    @State private var hoveredIndex: Int? = nil

    private static let barSize = CGSize(width: 24, height: 2.5)
    private var items: [ThreadsLayout] { ThreadsLayout.allCases }
    private var activeIndex: Int { items.firstIndex(of: selection) ?? 0 }

    var body: some View {
        let tabs = items
        let count = max(1, tabs.count)
        let currentIdx = activeIndex
        GeometryReader { geo in
            let segW = max(1, geo.size.width) / CGFloat(count)
            let maxX = max(0, geo.size.width - segW)
            let restingX = CGFloat(currentIdx) * segW
            let barX = min(max(dragX ?? restingX, 0), maxX)
            let highlightedIdx = hoveredIndex ?? currentIdx

            ZStack(alignment: .bottomLeading) {
                HStack(spacing: 0) {
                    ForEach(Array(tabs.enumerated()), id: \.element) { idx, tab in
                        let selected = tab == selection
                        let highlighted = idx == highlightedIdx
                        Button {
                            guard !selected else { return }
                            selection = tab
                        } label: {
                            Text(tab.label)
                                .font(.subheadline.weight(highlighted ? .semibold : .regular))
                                .foregroundStyle(highlighted ? Theme.Text.primary : Theme.Text.secondary)
                                .lineLimit(1)
                                .animation(.easeOut(duration: 0.15), value: highlighted)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                                .padding(.bottom, 6)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(Text(tab.label))
                        .accessibilityAddTraits(selected ? .isSelected : [])
                    }
                }

                Capsule()
                    .fill(Theme.Text.primary)
                    .frame(width: Self.barSize.width, height: Self.barSize.height)
                    .offset(x: barX + (segW - Self.barSize.width) / 2, y: -1)
                    .animation(dragX == nil ? Motion.snappy : nil, value: currentIdx)
                    .allowsHitTesting(false)
            }
            .contentShape(Rectangle())
            .simultaneousGesture(
                DragGesture(minimumDistance: 8, coordinateSpace: .local)
                    .onChanged { value in
                        let clampedX = min(max(value.location.x - segW / 2, 0), maxX)
                        dragX = clampedX
                        let idx = min(max(Int(value.location.x / segW), 0), count - 1)
                        if hoveredIndex != idx {
                            hoveredIndex = idx
                            Haptics.selection()
                        }
                    }
                    .onEnded { value in
                        let idx = min(max(Int(value.location.x / segW), 0), count - 1)
                        let target = tabs[idx]
                        withAnimation(Motion.snappy) {
                            dragX = nil
                            hoveredIndex = nil
                        }
                        if target != selection {
                            selection = target
                        }
                    }
            )
        }
        .frame(height: 36)
        .accessibilityElement(children: .contain)
    }
}

/// Quiet collapsible sub-section header inside the unified top hub card:
/// small secondary title, count, animated disclosure chevron, and soft
/// borderless pill controls on the trailing edge.
struct BotsSidebarHeader: View {
    let title: String
    /// Bots or rooms in this group, shown quietly beside the title.
    let count: Int
    /// Draws a subtle warm indicator when pending proposals need attention.
    var badgeDot = false
    /// nil: nothing to fold (a header on its own).
    let open: Bool?
    /// Divider style along the top edge (`hero` after Alma, `section` between
    /// Bots and Rooms, `none` when first in the card).
    enum DividerStyle { case none, hero, section }
    var dividerAbove: DividerStyle = .none
    let toggle: () -> Void
    var newRoom: (() -> Void)? = nil
    var manage: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: 6) {
            Button(action: toggle) {
                HStack(spacing: 5) {
                    Text(title)
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Theme.Text.secondary)
                        .lineLimit(1)
                    if count > 0 {
                        Text(count, format: .number)
                            .font(.caption.weight(.medium).monospacedDigit())
                            .foregroundStyle(Theme.Text.tertiary)
                    }
                    if badgeDot {
                        Circle()
                            .fill(Theme.Personal.ochre)
                            .frame(width: 6, height: 6)
                            .accessibilityHidden(true)
                    }
                    if let open {
                        Image(systemName: "chevron.right")
                            .font(.system(size: 9.5, weight: .bold))
                            .foregroundStyle(Theme.Text.tertiary)
                            .rotationEffect(.degrees(open ? 90 : 0))
                            .frame(width: 12)
                    }
                    Spacer(minLength: 4)
                }
                .frame(minHeight: 28)
                .contentShape(Rectangle())
            }
            .buttonStyle(.pressableRow)
            .allowsHitTesting(open != nil)
            .accessibilityLabel(Text(title))
            .accessibilityAddTraits(.isHeader)
            .accessibilityValue(open == true ? Text("Expanded") : open == false ? Text("Collapsed") : Text(verbatim: ""))

            if let newRoom {
                Button(action: newRoom) {
                    Image(systemName: "plus")
                        .font(.system(size: 12.5, weight: .semibold))
                        .frame(width: 24, height: 24)
                        .contentShape(Circle())
                }
                .buttonStyle(SoftPillActionStyle(circle: true))
                .accessibilityLabel("New Room")
            }
            if let manage {
                Button(action: manage) {
                    Text("Manage")
                        .font(.caption.weight(.medium))
                        .padding(.horizontal, 9)
                        .frame(height: 24)
                        .contentShape(Capsule())
                }
                .buttonStyle(SoftPillActionStyle(circle: false))
            }
        }
        .padding(.leading, BotsCardSurface.contentPadding)
        .padding(.trailing, 12)
        .padding(.top, dividerAbove == .none ? 9 : 8)
        .padding(.bottom, open == true ? 4 : 8)
        .overlay(alignment: .top) {
            if dividerAbove != .none {
                Rectangle()
                    .fill(dividerAbove == .hero ? BotsCardSurface.heroDivider : BotsCardSurface.sectionDivider)
                    .frame(height: 0.5)
                    .padding(.horizontal, BotsCardSurface.contentPadding)
            }
        }
    }
}

/// Borderless soft-tinted pill for card header actions (`+`, `Manage`):
/// immediately legible as an interactive control without double-border clutter.
private struct SoftPillActionStyle: ButtonStyle {
    let circle: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .foregroundStyle(configuration.isPressed ? Theme.Text.primary : Theme.Text.secondary)
            .background {
                if circle {
                    Circle().fill(configuration.isPressed ? Theme.Palette.pillHover : BotsCardSurface.actionFill)
                } else {
                    Capsule().fill(configuration.isPressed ? Theme.Palette.pillHover : BotsCardSurface.actionFill)
                }
            }
            .scaleEffect(configuration.isPressed ? 0.94 : 1)
            .animation(.easeOut(duration: configuration.isPressed ? 0.06 : 0.16), value: configuration.isPressed)
    }
}

/// One list row's slice of the unified top hub card on the Recents page:
/// rounded on top for the first slice, at the bottom for the last, seamless
/// straight sides between so each row keeps its own tap target and context
/// menu while reading as a single cohesive container.
struct BotsCardSegment: View {
    let top: Bool
    let bottom: Bool

    var body: some View {
        GeometryReader { g in
            let r = BotsCardSurface.cornerRadius
            let over: CGFloat = top ? 0 : r + 2
            let under: CGFloat = bottom ? 0 : r + 2
            let shape = RoundedRectangle(cornerRadius: r, style: .continuous)
            shape.fill(BotsCardSurface.fill)
                .overlay { shape.strokeBorder(BotsCardSurface.edge, lineWidth: 0.5) }
                .frame(width: g.size.width, height: g.size.height + over + under)
                .offset(y: -over)
        }
        .clipped()
        .accessibilityHidden(true)
    }
}

/// One selectable row inside the unified top hub card: concentric 14pt
/// inner pill on selection/press, 14pt aligned content column.
struct BotsSidebarCardRow<Label: View>: View {
    var picked = false
    let action: () -> Void
    @ViewBuilder let label: () -> Label

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) { label() }
                .padding(.horizontal, BotsCardSurface.contentPadding - BotsCardSurface.rowHorizontalInset)
                .padding(.vertical, 6)
                .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
                .contentShape(Rectangle())
        }
        .buttonStyle(BotsSidebarRowStyle(picked: picked))
        .padding(.horizontal, BotsCardSurface.rowHorizontalInset)
        .accessibilityAddTraits(picked ? .isSelected : [])
    }
}

private struct BotsSidebarRowStyle: ButtonStyle {
    let picked: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background {
                RoundedRectangle(cornerRadius: BotsCardSurface.innerCornerRadius, style: .continuous)
                    .fill(Theme.Palette.pillHover)
                    .opacity(picked ? 1 : configuration.isPressed ? 0.65 : 0)
            }
            .animation(.easeOut(duration: configuration.isPressed ? 0.06 : 0.18), value: configuration.isPressed)
    }
}

/// Soft 26×26 rounded square channel badge for rooms — matches the exact
/// footprint of `BotAvatarCircle(size: 26)` so bot and room rows align on
/// one crisp vertical grid without repeating bare `#` text.
struct RoomHashBadge: View {
    var body: some View {
        Image(systemName: "number")
            .font(.system(size: 12, weight: .semibold))
            .foregroundStyle(Theme.Text.secondary)
            .frame(width: 26, height: 26)
            .background(BotsCardSurface.roomBadgeFill, in: RoundedRectangle(cornerRadius: 7.5, style: .continuous))
            .accessibilityHidden(true)
    }
}

/// "main", set apart from the name as a quiet borderless micro-pill.
struct BotsSidebarTag: View {
    let text: LocalizedStringKey

    var body: some View {
        Text(text)
            .font(.caption2.weight(.medium))
            .foregroundStyle(Theme.Text.secondary)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(BotsCardSurface.roomBadgeFill, in: Capsule())
    }
}

/// Quiet teal pulse for an active bot, room, or working chat — unmistakably
/// alive, never mistaken for a stray grey punctuation dot.
struct BotActivityDot: View {
    var body: some View {
        BreathingDot(color: Theme.Personal.teal, size: 6.5, breathing: true)
    }
}

/// A room's members as compact overlapping faces, the first three shown,
/// then +n, with cutout rings matching the unified card surface.
struct BotsSidebarFaces: View {
    let members: [BotRoomMember]

    var body: some View {
        let shown = members.prefix(3)
        HStack(spacing: 4) {
            HStack(spacing: -5) {
                ForEach(shown) { m in
                    BotAvatarCircle(avatar: m.avatar, fallback: m.slug, colorHex: m.color, size: 18)
                        .padding(1.5)
                        .background(BotsCardSurface.fill, in: Circle())
                }
            }
            if members.count > shown.count {
                Text(verbatim: "+\(members.count - shown.count)")
                    .font(.caption2.weight(.medium).monospacedDigit())
                    .foregroundStyle(Theme.Text.tertiary)
            }
        }
        .accessibilityHidden(true)
    }
}

/// Smooth eased fade placed behind the floating bottom search capsule so
/// scrolling thread rows dissolve completely above the search bar instead
/// of ghosting behind the translucent search glass.
struct ListSearchBottomFade: View {
    let color: Color

    var body: some View {
        VStack(spacing: 0) {
            LinearGradient(
                stops: [
                    .init(color: color.opacity(0), location: 0),
                    .init(color: color.opacity(0.38), location: 0.35),
                    .init(color: color.opacity(0.82), location: 0.72),
                    .init(color: color, location: 1),
                ],
                startPoint: .top,
                endPoint: .bottom
            )
            .frame(height: 28)
            color
        }
        .padding(.top, -20)
        .padding(.bottom, -60)
        .ignoresSafeArea(edges: [.bottom, .horizontal])
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
