// Which road the phone takes to the Mac, as a small glyph beside a root
// screen's title: Wi-Fi for the local network, a globe for the relay.
// Quiet and always there, so a glance answers it. The system's navigation
// subtitle drops symbols, so the title is drawn here.

import SwiftUI

private struct RouteTitle<MenuContent: View>: ViewModifier {
    @Environment(AppModel.self) private var app
    let title: String
    /// Whether the title opens `menu`.
    let menuShown: Bool
    @ViewBuilder let menu: () -> MenuContent

    func body(content: Content) -> some View {
        content
            .navigationTitle(title)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    if menuShown {
                        Menu { menu() } label: { label(chevron: true) }
                            .buttonStyle(.plain)
                    } else {
                        label(chevron: false)
                    }
                }
            }
    }

    private func label(chevron: Bool) -> some View {
        HStack(spacing: 5) {
            Text(title).font(.headline).lineLimit(1)
            if chevron {
                Image(systemName: "chevron.down").font(.system(size: 9, weight: .bold)).foregroundStyle(.secondary)
            }
            if let route {
                Image(systemName: route == .direct ? "wifi" : "globe")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(.secondary)
                    .padding(.leading, 2)
                    .transition(.opacity)
                    .accessibilityLabel(route == .direct ? "Local network" : "Via relay")
            }
        }
        .foregroundStyle(Theme.Text.primary)
        .animation(Motion.snappy, value: route)
        .contentShape(Rectangle())
    }

    private var route: TunnelRoute? {
        #if DEBUG
        // Screenshot runs talk to the Mac directly: ALMA_DEV_ROUTE=direct | relay.
        if let dev = ProcessInfo.processInfo.environment["ALMA_DEV_ROUTE"] { return TunnelRoute(rawValue: dev) }
        #endif
        return app.status.isOnline ? app.route : nil
    }
}

extension View {
    /// The screen's title, with a glyph for whether the Mac is reached on
    /// the local network or through the relay.
    func routeTitle(_ title: String) -> some View {
        modifier(RouteTitle(title: title, menuShown: false) { EmptyView() })
    }

    /// The same, the title opening `menu` while `menuShown`.
    func routeTitle<M: View>(_ title: String, menuShown: Bool, @ViewBuilder menu: @escaping () -> M) -> some View {
        modifier(RouteTitle(title: title, menuShown: menuShown, menu: menu))
    }
}
