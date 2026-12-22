import SwiftUI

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
    let screen: () -> Void
    @ViewBuilder let almaPage: () -> Alma
    @ViewBuilder let herdrPage: () -> Herdr
    /// The tab bar's own pick. Remote Desktop taken here and handed back
    /// the next turn: a binding that only refused it left the bar on it,
    /// over an empty page.
    @State private var shown: SidebarSide?

    var body: some View {
        TabView(selection: Binding(get: { shown ?? side }, set: { pick in
            if pick == .screen {
                shown = .screen
                screen()
                Task { @MainActor in shown = nil }
            } else if pick != side {
                side = pick
            }
        })) {
            if alma {
                almaPage()
                    .tabItem { Label { Text(verbatim: "Alma") } icon: { Image(systemName: "bubble.left.and.bubble.right") } }
                    .tag(SidebarSide.alma)
            }
            if herdr {
                herdrPage()
                    .tabItem { Label { Text(verbatim: "herdr") } icon: { Image("HerdrMark") } }
                    .tag(SidebarSide.herdr)
            }
            Color.clear
                .tabItem { Label("Remote Desktop", systemImage: "display") }
                .tag(SidebarSide.screen)
        }
    }
}
