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

    /// The title goes in the screen's own heading instead of the bar.
    var inHeading = false
    /// An image asset before the title, naming whose screen it is.
    var mark: String?
    /// The heading has scrolled out of sight: the bar carries the title
    /// again, small, so the screen never goes untitled.
    var headingGone = false

    func body(content: Content) -> some View {
        content
            .navigationTitle(title)
            .toolbar {
                ToolbarItem(placement: .principal) {
                    if inHeading {
                        ZStack {
                            // Holds the place, or the bar draws the title itself.
                            Color.clear.frame(width: 1, height: 1).accessibilityHidden(true)
                            if headingGone {
                                compact.transition(.opacity.combined(with: .offset(y: 4)))
                            }
                        }
                        .animation(Motion.snappy, value: headingGone)
                    } else if menuShown {
                        Menu { menu() } label: { RouteTitleLabel(title: title, chevron: true, route: route, mark: mark) }
                            .buttonStyle(.plain)
                    } else {
                        RouteTitleLabel(title: title, chevron: false, route: route, mark: mark)
                    }
                }
            }
    }

    private var route: TunnelRoute? { app.shownRoute }

    /// The title as the bar's own text, the way a phone shows it. No road
    /// glyph: the heading keeps that.
    @ViewBuilder private var compact: some View {
        if menuShown {
            Menu { menu() } label: { RouteTitleLabel(title: title, chevron: true, route: nil, mark: mark) }
                .buttonStyle(.plain)
        } else {
            RouteTitleLabel(title: title, chevron: false, route: nil, mark: mark)
        }
    }
}

private struct RouteTitleLabel: View {
    let title: String
    let chevron: Bool
    let route: TunnelRoute?
    var large = false
    var mark: String?

    var body: some View {
        HStack(spacing: large ? 7 : 5) {
            if let mark {
                Image(mark)
                    .resizable()
                    .scaledToFit()
                    .frame(width: large ? 26 : 20, height: large ? 26 : 20)
                    .padding(.trailing, large ? 3 : 1)
                    .accessibilityHidden(true)
            }
            Text(title).font(large ? .title2.weight(.bold) : .headline).lineLimit(1)
            if chevron {
                Image(systemName: "chevron.down").font(.system(size: large ? 12 : 9, weight: .bold)).foregroundStyle(.secondary)
            }
            if let route {
                Image(systemName: route == .direct ? "wifi" : "globe")
                    .font(.system(size: large ? 13 : 11, weight: .semibold))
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
}

/// The road as a badge on the computer's own button, for a bar with no
/// room for a title: an iPad's sidebar, where a glyph alone between the
/// glass groups looked stranded.
struct RouteBadge: ViewModifier {
    @Environment(AppModel.self) private var app

    func body(content: Content) -> some View {
        content.overlay {
            if let route = app.shownRoute {
                // Shown on the computer's screen, centred in it: one glyph,
                // not a sticker pressed against the frame. The screen's
                // middle is 1.5pt above the "display" glyph's, its stand
                // taking the bottom.
                Image(systemName: route == .direct ? "wifi" : "globe")
                    .font(.system(size: 7, weight: .semibold))
                    .foregroundStyle(.secondary)
                    .offset(y: -1.5)
                    .transition(.opacity)
                    .accessibilityLabel(route == .direct ? "Local network" : "Via relay")
            }
        }
        .animation(Motion.snappy, value: app.shownRoute)
    }
}

/// The title as a screen's heading, for a narrow column whose bar has no
/// room for it beside its buttons: an iPad's sidebar.
struct RouteHeading<MenuContent: View>: View {
    @Environment(AppModel.self) private var app
    let title: String
    let menuShown: Bool
    var mark: String?
    @ViewBuilder let menu: () -> MenuContent

    var body: some View {
        Group {
            if menuShown {
                Menu { menu() } label: { RouteTitleLabel(title: title, chevron: true, route: app.shownRoute, large: true, mark: mark) }
                    .buttonStyle(.plain)
            } else {
                RouteTitleLabel(title: title, chevron: false, route: app.shownRoute, large: true, mark: mark)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityAddTraits(.isHeader)
    }
}

extension AppModel {
    /// The road to the Mac while there is one.
    var shownRoute: TunnelRoute? {
        #if DEBUG
        // Screenshot runs talk to the Mac directly: ALMA_DEV_ROUTE=direct | relay.
        if let dev = ProcessInfo.processInfo.environment["ALMA_DEV_ROUTE"] { return TunnelRoute(rawValue: dev) }
        #endif
        return status.isOnline ? route : nil
    }
}

extension View {
    /// The screen's title, with a glyph for whether the Mac is reached on
    /// the local network or through the relay.
    func routeTitle(_ title: String) -> some View {
        modifier(RouteTitle(title: title, menuShown: false) { EmptyView() })
    }

    /// The same, the title opening `menu` while `menuShown`.
    /// `headingGone` puts it back in the bar, small, once the heading has
    /// scrolled away.
    func routeTitle<M: View>(_ title: String, menuShown: Bool, inHeading: Bool = false, headingGone: Bool = false, mark: String? = nil, @ViewBuilder menu: @escaping () -> M) -> some View {
        modifier(RouteTitle(title: title, menuShown: menuShown, menu: menu, inHeading: inHeading, mark: mark, headingGone: headingGone))
    }
}
