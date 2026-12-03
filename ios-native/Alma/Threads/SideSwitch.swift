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
}

/// Alma | herdr | Remote Desktop. The side shown stays picked; picking
/// another hands it to `pick`, which goes there.
struct SideSwitch: View {
    let side: SidebarSide
    /// herdr is set up on the computer.
    var herdr = true
    let pick: (SidebarSide) -> Void

    var body: some View {
        Picker("Sidebar", selection: Binding(get: { side }, set: { new in
            guard new != side else { return }
            Haptics.selection()
            pick(new)
        })) {
            Text(verbatim: "Alma").tag(SidebarSide.alma)
            if herdr || side == .herdr { Text(verbatim: "herdr").tag(SidebarSide.herdr) }
            Text("Remote Desktop").tag(SidebarSide.screen)
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .accessibilityIdentifier("sidebarSideSwitch")
    }
}

/// Settings and the list's layout at the foot of a phone's list, on the
/// left, as the desktop sidebar's footer has them.
struct SidebarFootTools: View {
    @Binding var layout: ThreadsLayout
    let settings: () -> Void

    var body: some View {
        HStack(spacing: 4) {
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
