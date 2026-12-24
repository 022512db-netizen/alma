import SwiftUI
import UIKit

/// Alma | herdr | Remote Desktop as the system's own tab bar: a phone's
/// floating glass bar at the foot, a Duo's glass rail down the right edge
/// (as X has it, its buttons above the tabs). The press's liquid lens, the
/// tint following the finger and the labels a Duo's rail shows while held
/// are the system tab bar's; a drawn switch never had them.
/// Remote Desktop is an action, not a page: picking it opens the computer
/// and the tab picked before stays picked.
struct SideTabs<Alma: View, Herdr: View>: View {
    @Binding var side: SidebarSide
    var alma = true
    var herdr = true
    /// The computer has a screen to show (AppModel.hasScreen).
    var desktop = true
    let screen: () -> Void
    /// The pages as built by the caller, kept as values: the bar's pick
    /// changing runs this body only, not the caller's (Alma's whole chat
    /// list) nor the pages again (PM-393).
    let almaPage: Alma
    let herdrPage: Herdr
    /// The tab bar's own pick. Remote Desktop taken here and handed back
    /// the next turn: a binding that only refused it left the bar on it,
    /// over an empty page.
    @State private var shown: SidebarSide?

    init(side: Binding<SidebarSide>, alma: Bool = true, herdr: Bool = true, desktop: Bool = true, screen: @escaping () -> Void,
         @ViewBuilder almaPage: () -> Alma, @ViewBuilder herdrPage: () -> Herdr) {
        _side = side
        self.alma = alma
        self.herdr = herdr
        self.desktop = desktop
        self.screen = screen
        self.almaPage = almaPage()
        self.herdrPage = herdrPage()
    }

    var body: some View {
        // Read here, in this body: the side may live in an observable
        // object, and a read only inside the selection's getter (run by the
        // tab bar) is not this body's, so a switch would not redraw it.
        let current = shown ?? side
        TabView(selection: Binding(get: { current }, set: { pick in
            if pick == .screen {
                shown = .screen
                screen()
                Task { @MainActor in shown = nil }
            } else if pick != side {
                side = pick
            }
        })) {
            if alma {
                almaPage
                    .tabItem { Label { Text(verbatim: "Alma") } icon: { Image(systemName: "bubble.left.and.bubble.right") } }
                    .tag(SidebarSide.alma)
            }
            if herdr {
                herdrPage
                    .tabItem { Label { Text(verbatim: "herdr") } icon: { Image("HerdrMark") } }
                    .tag(SidebarSide.herdr)
            }
            if desktop {
                Color.clear
                    .tabItem { Label("Remote Desktop", systemImage: "display") }
                    .tag(SidebarSide.screen)
            }
        }
    }
}

/// A phone's tabs. Takes the object, not a binding to its side: making a
/// binding (`$tabs.side`, `Binding(get:set:)`) reads the value there and
/// then, so one made in ThreadsView's body ran that body, and with it every
/// chat row, on each switch (PM-394).
struct PhoneSideTabs<Alma: View, Herdr: View>: View {
    @Bindable var nav: PhoneTabsNav
    let alma: Bool
    let herdr: Bool
    /// The computer has yet to say whether it has herdr. A page asked for
    /// there meanwhile has its tab: without it the app stayed on Alma's
    /// home, and the page an agent's notification opens was lost (PM-423).
    let herdrUnknown: Bool
    let desktop: Bool
    let screen: () -> Void
    let almaPage: Alma
    let herdrPage: Herdr

    init(nav: PhoneTabsNav, alma: Bool, herdr: Bool, herdrUnknown: Bool, desktop: Bool, screen: @escaping () -> Void,
         @ViewBuilder almaPage: () -> Alma, @ViewBuilder herdrPage: () -> Herdr) {
        self.nav = nav
        self.alma = alma
        self.herdr = herdr
        self.herdrUnknown = herdrUnknown
        self.desktop = desktop
        self.screen = screen
        self.almaPage = almaPage()
        self.herdrPage = herdrPage()
    }

    var body: some View {
        SideTabs(side: $nav.side, alma: alma, herdr: herdr || herdrUnknown && nav.side == .herdr, desktop: desktop, screen: screen) { almaPage } herdrPage: { herdrPage }
    }
}

/// A phone's tab on show and herdr's stack, outside ThreadsView's state:
/// written there (a notification, a menu), read by PhoneSideTabs and
/// PhoneHerdrStack only, so switching tabs or pushing an agent's page runs
/// neither ThreadsView's body nor Alma's chat list (PM-393).
@MainActor @Observable
final class PhoneTabsNav {
    var side: SidebarSide
    var herdrPath: [String] = []
    init(side: SidebarSide) { self.side = side }
}

/// A phone's herdr tab: its own stack over herdr's list.
struct PhoneHerdrStack<Other: View>: View {
    let nav: PhoneTabsNav
    let headerInPage: Bool
    /// Where the agent page open last is kept, for a launch onto it.
    let lastPageKey: String
    let onBack: (() -> Void)?
    let settings: SidebarAction
    let addMac: SidebarAction
    /// A page that isn't an agent's (Settings and the like), as Alma's stack builds it.
    let other: (String) -> Other

    init(nav: PhoneTabsNav, headerInPage: Bool, lastPageKey: String, onBack: (() -> Void)?,
         settings: @escaping () -> Void, addMac: @escaping () -> Void, @ViewBuilder other: @escaping (String) -> Other) {
        self.nav = nav
        self.headerInPage = headerInPage
        self.lastPageKey = lastPageKey
        self.onBack = onBack
        self.settings = SidebarAction(settings)
        self.addMac = SidebarAction(addMac)
        self.other = other
    }

    var body: some View {
        @Bindable var nav = nav
        let covered = !nav.herdrPath.isEmpty
        NavigationStack(path: $nav.herdrPath) {
            AgentsHomeView(isActive: nav.side == .herdr, inTabs: true, onBack: onBack)
                .environment(\.sidebarSettings, settings)
                .environment(\.sidebarAddMac, addMac)
                .environment(\.chatHeaderInPage, headerInPage)
                .environment(\.agentsListCovered, covered)
                .navigationDestination(for: String.self) { id in page(id) }
        }
        .toolbar(covered ? .hidden : .visible, for: .tabBar)
        .onChange(of: nav.herdrPath) { _, now in
            let page = now.last { $0.hasPrefix(AgentRoute.panePrefix) || $0.hasPrefix(AgentRoute.tabPrefix) } ?? ""
            LastAgentPage.note(page, key: lastPageKey)
        }
    }

    @ViewBuilder
    private func page(_ id: String) -> some View {
        if AgentRoute.isAgentPage(id) {
            AgentRoute.page(for: id)
                .environment(\.agentsListCovered, nav.herdrPath.last != id)
                .environment(\.chatHeaderInPage, headerInPage)
        } else {
            other(id)
        }
    }
}

/// The agent page open last on a phone, for a launch straight onto it.
/// Written when the app goes to the background, not on each push: every
/// UserDefaults write tells each @AppStorage in the app, and opening an
/// agent's page built Alma's chat list and herdr's list again (PM-393).
@MainActor
enum LastAgentPage {
    private static var pending: (key: String, value: String)?
    private static var observer: NSObjectProtocol?

    static func note(_ value: String, key: String) {
        if let p = pending, p.key != key { flush() }
        pending = (key, value)
        guard observer == nil else { return }
        observer = NotificationCenter.default.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { flush() }
        }
    }

    static func flush() {
        guard let p = pending else { return }
        pending = nil
        let d = UserDefaults.standard
        if (d.string(forKey: p.key) ?? "") != p.value { d.set(p.value, forKey: p.key) }
    }
}
