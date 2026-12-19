// Bots and Rooms on top of the chat list, each one card: the Alma card's
// on the Recents page (white, a hairline edge), the project cards' among
// them. A header that folds it, with + and Manage on Bots', then its rows,
// which start their text where a project card's chats do.

import SwiftUI

/// A card's title row: what folds it, and on Bots' + and Manage. A
/// hairline under it while its rows show.
struct BotsSidebarHeader: View {
    let symbol: String
    let title: String
    /// Bots or rooms in it, beside the title.
    let count: Int
    /// nil: nothing to fold (a header on its own).
    let open: Bool?
    let toggle: () -> Void
    var newRoom: (() -> Void)? = nil
    var manage: (() -> Void)? = nil

    var body: some View {
        HStack(spacing: 8) {
            Button(action: toggle) {
                HStack(spacing: GroupHeader.iconSpacing) {
                    Image(systemName: symbol)
                        .font(.body)
                        .foregroundStyle(Theme.Text.secondary)
                        .frame(width: GroupHeader.iconColumn)
                    HStack(spacing: 6) {
                        Text(title)
                            .font(.body.weight(.semibold))
                            .foregroundStyle(Theme.Text.primary)
                            .lineLimit(1)
                        if count > 0 {
                            Text(count, format: .number)
                                .font(.subheadline.monospacedDigit())
                                .foregroundStyle(Theme.Text.tertiary)
                        }
                        if let open {
                            Image(systemName: "chevron.right")
                                .font(.caption.weight(.semibold))
                                .foregroundStyle(Theme.Text.tertiary)
                                .rotationEffect(.degrees(open ? 90 : 0))
                                .frame(width: 14)
                        }
                    }
                    Spacer(minLength: 4)
                }
                .padding(.vertical, 12)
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
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Theme.Text.primary)
                        .frame(width: 30, height: 30)
                        .background(Theme.Personal.well, in: Circle())
                        .overlay(Circle().strokeBorder(Theme.Personal.hairline, lineWidth: 0.5))
                        .contentShape(Circle())
                }
                .buttonStyle(.pressable)
                .accessibilityLabel("New Room")
            }
            if let manage {
                Button(action: manage) {
                    Text("Manage")
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(Theme.Text.primary)
                        .padding(.horizontal, 12)
                        .frame(height: 30)
                        .background(Theme.Personal.well, in: Capsule())
                        .overlay(Capsule().strokeBorder(Theme.Personal.hairline, lineWidth: 0.5))
                        .contentShape(Capsule())
                }
                .buttonStyle(.pressable)
            }
        }
        .padding(.leading, Theme.Spacing.gutter)
        .padding(.trailing, Theme.Spacing.gutter - 4)
        .overlay(alignment: .bottom) {
            if open == true {
                // From where the title starts, past the glyph column.
                Rectangle()
                    .fill(Theme.Personal.hairline)
                    .frame(height: 0.5)
                    .padding(.leading, Theme.Spacing.gutter + GroupHeader.iconColumn + GroupHeader.iconSpacing)
                    .padding(.trailing, Theme.Spacing.gutter)
            }
        }
    }
}

/// One list row's share of a card on the Recents page: Alma's card's
/// white and hairline edge, rounded on top for the first row, at the
/// bottom for the last, straight sides between. Each row stays a row of
/// its own (its own menu, its own tap), the rows together one card.
struct BotsCardSegment: View {
    let top: Bool
    let bottom: Bool

    var body: some View {
        GeometryReader { g in
            let r: CGFloat = 20
            let over: CGFloat = top ? 0 : r + 2
            let under: CGFloat = bottom ? 0 : r + 2
            let shape = RoundedRectangle(cornerRadius: r, style: .continuous)
            shape.fill(Theme.Personal.entryCard)
                .overlay { shape.strokeBorder(Theme.Personal.entryEdge, lineWidth: 0.5) }
                .frame(width: g.size.width, height: g.size.height + over + under)
                .offset(y: -over)
        }
        .clipped()
        .accessibilityHidden(true)
    }
}

/// One row in a card: a tap target the card's width, a soft wash while
/// pressed, the picked one set in the pill grey.
struct BotsSidebarCardRow<Label: View>: View {
    var picked = false
    let action: () -> Void
    @ViewBuilder let label: () -> Label

    var body: some View {
        Button(action: action) {
            HStack(spacing: GroupHeader.iconSpacing) { label() }
                .padding(.horizontal, Theme.Spacing.gutter - 6)
                .padding(.vertical, 9)
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .contentShape(Rectangle())
        }
        .buttonStyle(BotsSidebarRowStyle(picked: picked))
        .padding(.horizontal, 6)
        .accessibilityAddTraits(picked ? .isSelected : [])
    }
}

private struct BotsSidebarRowStyle: ButtonStyle {
    let picked: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .background {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .fill(Theme.Palette.pillHover)
                    .opacity(picked ? 1 : configuration.isPressed ? 0.6 : 0)
            }
            .animation(.easeOut(duration: configuration.isPressed ? 0.06 : 0.18), value: configuration.isPressed)
    }
}

/// "main", set apart from the name as a quiet tag.
struct BotsSidebarTag: View {
    let text: LocalizedStringKey

    var body: some View {
        Text(text)
            .font(.caption2.weight(.medium))
            .foregroundStyle(Theme.Text.secondary)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(Theme.Personal.well, in: Capsule())
            .overlay(Capsule().strokeBorder(Theme.Personal.hairline, lineWidth: 0.5))
    }
}

/// A room's members as faces, the first three overlapping, then +n.
struct BotsSidebarFaces: View {
    let members: [BotRoomMember]

    var body: some View {
        let shown = members.prefix(3)
        HStack(spacing: 4) {
            HStack(spacing: -6) {
                ForEach(shown) { m in
                    BotAvatarCircle(avatar: m.avatar, fallback: m.slug, colorHex: m.color, size: 20)
                        .padding(1.5)
                        .background(Theme.Personal.entryCard, in: Circle())
                }
            }
            if members.count > shown.count {
                Text(verbatim: "+\(members.count - shown.count)")
                    .font(.caption.monospacedDigit())
                    .foregroundStyle(Theme.Text.tertiary)
            }
        }
        .accessibilityHidden(true)
    }
}
