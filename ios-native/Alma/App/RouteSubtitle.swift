// Which road the phone takes to the Mac, under a root screen's title: the
// local network or the relay. Quiet and always there, so a glance answers it.

import SwiftUI

private struct RouteSubtitle: ViewModifier {
    @Environment(AppModel.self) private var app

    func body(content: Content) -> some View {
        // Availability never changes while running, so the view keeps its identity.
        if #available(iOS 26, *) {
            content.navigationSubtitle(text)
        } else {
            content
        }
    }

    private var route: TunnelRoute? {
        #if DEBUG
        // Screenshot runs talk to the Mac directly: ALMA_DEV_ROUTE=direct | relay.
        if let dev = ProcessInfo.processInfo.environment["ALMA_DEV_ROUTE"] { return TunnelRoute(rawValue: dev) }
        #endif
        return app.status.isOnline ? app.route : nil
    }

    /// Empty rather than absent, so a change of road only swaps the words.
    private var text: Text {
        switch route {
        case .direct?: Text("\(Image(systemName: "wifi")) Local network")
        case .relay?: Text("\(Image(systemName: "globe")) Via relay")
        case nil: Text(verbatim: "")
        }
    }
}

extension View {
    /// Shows under the navigation title whether the Mac is reached on the
    /// local network or through the relay.
    func routeSubtitle() -> some View { modifier(RouteSubtitle()) }
}
