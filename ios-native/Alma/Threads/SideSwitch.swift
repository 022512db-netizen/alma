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

/// Alma | herdr | Remote Desktop, each with its icon as on the desktop's
/// switch (hds_toggle.go: the app icon, herdr's ram, a monitor; Discord:
/// Alex). The side shown stays picked; picking another hands it to
/// `pick`, which goes there.
struct SideSwitch: View {
    let side: SidebarSide
    /// herdr is set up on the computer.
    var herdr = true
    let pick: (SidebarSide) -> Void

    private var sides: [SidebarSide] {
        herdr || side == .herdr ? [.alma, .herdr, .screen] : [.alma, .screen]
    }

    var body: some View {
        HStack(spacing: 0) {
            ForEach(sides, id: \.self) { s in segment(s) }
        }
        .padding(2)
        .background(Color(.tertiarySystemFill), in: Capsule())
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("sidebarSideSwitch")
    }

    private func segment(_ s: SidebarSide) -> some View {
        let on = s == side
        return Button {
            guard !on else { return }
            Haptics.selection()
            pick(s)
        } label: {
            HStack(spacing: 5) {
                icon(s)
                Text(title(s)).lineLimit(1)
            }
            .font(.footnote.weight(on ? .semibold : .medium))
            .foregroundStyle(on ? AnyShapeStyle(.primary) : AnyShapeStyle(.secondary))
            .frame(maxWidth: .infinity)
            .frame(height: 28)
            .background {
                if on {
                    Capsule()
                        .fill(Color(UIColor { $0.userInterfaceStyle == .dark ? .systemGray2 : .white }))
                        .shadow(color: .black.opacity(0.08), radius: 2, y: 1)
                }
            }
            .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(title(s)))
        .accessibilityAddTraits(on ? .isSelected : [])
        .accessibilityIdentifier("side.\(s)")
    }

    private func title(_ s: SidebarSide) -> String {
        switch s {
        case .alma: "Alma"
        case .herdr: "herdr"
        case .screen: String(localized: "Remote Desktop")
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
