// Home: one long-lived conversation with Alma, opened first. Over it
// floats a small header: Alma herself in the middle (her face and name,
// the way a chat shows who you are talking to), search on the left
// (every other chat and project), and on the right her Routines and
// "About you" (what Alma remembers).

import SwiftUI

enum PersonalRoute {
    /// The full chat list, pushed from the search circle.
    static let threads = "alma-route:threads"
    static let memory = "alma-route:memory"
    /// The conversation as a page beside the list (an iPad, a Duo), where
    /// the list rather than the conversation is home.
    static let home = "alma-route:home"

    static func isPersonalPage(_ id: String) -> Bool { id == threads || id == memory || id == home }
}

enum PersonalTab: Hashable { case chat, routines }

/// Which thread is "the" conversation, per paired Mac.
enum PersonalThread {
    private static func key(_ pairingId: String?) -> String { "personal.thread.\(pairingId ?? "none")" }
    static func stored(for pairingId: String?) -> String? { UserDefaults.standard.string(forKey: key(pairingId)) }
    static func store(_ id: String, for pairingId: String?) { UserDefaults.standard.set(id, forKey: key(pairingId)) }

    /// One creation per Mac at a time, owned by no view: home can be rebuilt
    /// (pairing, size class) while the request is in flight, and a second
    /// view must join it rather than make a second conversation. It is not
    /// cancelled with the view either, so the id is always stored.
    @MainActor private static var inflight: [String: Task<String, Error>] = [:]

    @MainActor static func create(_ app: AppModel) async throws -> String {
        let pairing = app.pairing?.id
        let k = key(pairing)
        if let running = inflight[k] { return try await running.value }
        let task = Task { @MainActor in
            defer { inflight[k] = nil }
            let t = try await app.createThread(title: "Alma")
            store(t.id, for: pairing)
            return t.id
        }
        inflight[k] = task
        return try await task.value
    }
}

struct PersonalColumnButton {
    let symbol: String
    let label: LocalizedStringKey
    let action: () -> Void
}

struct PersonalHomeView: View {
    @Environment(AppModel.self) private var app
    /// nil beside the list (an iPad, a Duo): the list is already on show.
    var onSearch: (() -> Void)?
    /// Where the chat list grows from when search opens it, and shrinks back to.
    var searchZoom: Namespace.ID?
    var onMemory: () -> Void
    /// Beside the list, the column's own button (show or hide the list, or
    /// back to it on a folded Duo) in search's place: the page has no
    /// navigation bar there either, so Alma floats over the conversation
    /// the same as on a phone.
    var columnButton: PersonalColumnButton?
    @State private var tab: PersonalTab = .chat
    /// iPhone Duo held sideways stands the navigation bar up along the
    /// right edge. There Chat | Routines go down that rail, like the list's
    /// buttons do, instead of floating under Alma.
    @State private var rail = false
    @State private var threadId: String?
    @State private var failed: String?

    var body: some View {
        ZStack {
            Theme.Personal.page.ignoresSafeArea()
            switch tab {
            case .chat:
                if let threadId {
                    let model = app.threadModel(for: threadId)
                    ChatView(model: model)
                        .environment(\.personalChat, true)
                        .id(threadId)
                        .transition(.opacity)
                } else {
                    starting
                }
            case .routines:
                RoutinesView { withAnimation(Motion.snappy) { tab = .chat } }
                    .transition(.opacity)
            }
        }
        .personalHeader { header }
        .toolbar(rail ? .visible : .hidden, for: .navigationBar)
        .toolbar {
            if rail {
                ToolbarItemGroup(placement: .topBarTrailing) {
                    railButton(.chat, "Chat", symbol: "bubble.left.and.bubble.right")
                    railButton(.routines, "Routines", symbol: "alarm")
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button(action: onMemory) { Image(systemName: "person") }
                        .accessibilityLabel("About you")
                }
            }
        }
        .background(RailProbe(rail: $rail))
        .task(id: ResolveKey(loaded: app.threadsLoaded, online: app.status.isOnline, pairing: app.pairing?.id)) { await resolve() }
        .task(id: SyncKey(threadId: threadId, online: app.status.isOnline)) { await syncMain() }
        .onChange(of: app.threads.map(\.id)) { _, ids in
            // Missing from a list is not proof it was deleted: a refresh
            // that started before it was created comes back without it.
            // resolve() asks the Mac about this one thread first.
            if let id = threadId, app.threadsLoaded, !ids.contains(id), !id.hasPrefix("draft-") {
                Task { await resolve() }
            }
        }
        #if DEBUG
        .task {
            switch ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] {
            case "routines", "routine", "rules": tab = .routines
            case "memory": onMemory()
            case "chats": onSearch?()
            default: break
            }
        }
        #endif
    }

    private struct ResolveKey: Equatable { let loaded: Bool; let online: Bool; let pairing: String? }
    private struct SyncKey: Equatable { let threadId: String?; let online: Bool }

    /// The Mac's personal agent reports background results into one main
    /// conversation; it should be this one. If the Mac already has a main
    /// conversation that still exists (set from another phone or the Mac
    /// itself), home follows it, so every device reads the same place.
    /// A Mac without the personal agent (404) is left alone.
    private func syncMain() async {
        guard let id = threadId, !id.hasPrefix("draft-"), app.status.isOnline, let api = app.api else { return }
        guard let overview = try? await api.personalOverview() else { return }
        let pairing = app.pairing?.id
        if let main = overview.threadId, main != id {
            var exists = app.threads.contains(where: { $0.id == main })
            if !exists { exists = (try? await api.thread(main)) != nil }
            if exists {
                PersonalThread.store(main, for: pairing)
                threadId = main
                return
            }
        }
        if overview.threadId != id { _ = try? await api.setPersonalMain(id) }
    }

    private var starting: some View {
        VStack(spacing: 10) {
            if let failed {
                Text("Couldn't start the conversation").font(.headline).foregroundStyle(Theme.Personal.ink)
                Text(failed).font(.subheadline).foregroundStyle(Theme.Personal.muted).multilineTextAlignment(.center)
                Button("Try Again") { Task { await resolve() } }
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(Theme.Personal.onPrimary)
                    .padding(.horizontal, 20)
                    .frame(height: 44)
                    .background(Theme.Personal.primary, in: Capsule())
                    .buttonStyle(.pressable)
                    .padding(.top, 6)
            } else {
                ProgressView().tint(Theme.Personal.muted)
            }
        }
        .padding(32)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    /// Open the stored conversation straight away; once the thread list is
    /// in, make sure it still exists, and create it the first time.
    private func resolve() async {
        let pairing = app.pairing?.id
        let stored = PersonalThread.stored(for: pairing)
        if threadId == nil, let stored { threadId = stored }
        guard app.threadsLoaded else { return }
        if let stored, app.threads.contains(where: { $0.id == stored }) {
            threadId = stored
            return
        }
        guard app.status.isOnline, let api = app.api else { return }
        if let stored {
            // Only the Mac saying "no such thread" means it is gone; any
            // other failure keeps the conversation we have.
            do {
                _ = try await api.thread(stored)
                threadId = stored
                return
            } catch let e as APIError where e.status == 404 {
            } catch {
                return
            }
            guard PersonalThread.stored(for: pairing) == stored else { return await resolve() }
            threadId = nil
        }
        // The Mac may already have a main conversation: use it rather than
        // starting a second one.
        if let main = try? await api.personalOverview()?.threadId, main != stored, (try? await api.thread(main)) != nil {
            PersonalThread.store(main, for: pairing)
            failed = nil
            threadId = main
            return
        }
        do {
            let id = try await PersonalThread.create(app)
            failed = nil
            threadId = id
        } catch is CancellationError {
            return
        } catch {
            if threadId == stored { threadId = nil }
            failed = error.localizedDescription
        }
    }

    /// The current page's button is filled, the other outlined.
    private func railButton(_ t: PersonalTab, _ label: LocalizedStringKey, symbol: String) -> some View {
        Button {
            Haptics.selection()
            withAnimation(Motion.snappy) { tab = t }
        } label: {
            Image(systemName: tab == t ? symbol + ".fill" : symbol)
        }
        .accessibilityLabel(label)
        .accessibilityAddTraits(tab == t ? .isSelected : [])
    }

    private var header: some View {
        ZStack(alignment: .top) {
            HStack(spacing: 8) {
                if let onSearch {
                    GlassCircleButton(symbol: "magnifyingglass", label: "Chats and search", badge: app.agents?.snapshot.anyBlocked == true, action: onSearch)
                        .zoomSource(PersonalRoute.threads, in: searchZoom)
                } else if let columnButton, !rail {
                    // On the rail the bar's own back button does this.
                    GlassCircleButton(symbol: columnButton.symbol, label: columnButton.label, action: columnButton.action)
                }
                Spacer(minLength: 0)
                if !rail { GlassCircleButton(symbol: "person", label: "About you", action: onMemory) }
            }
            // She is the top of the page; the switch hangs under her.
            VStack(spacing: 8) {
                MascotBadge(model: threadId.map { app.threadModel(for: $0) })
                if !rail { PersonalTabSwitch(tab: $tab) }
            }
            .padding(.top, -11)
        }
        .padding(.top, 11)
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.top, 2)
        .padding(.bottom, 6)
    }
}

/// Chat | Routines: one frosted capsule, the current page a raised chip.
private struct PersonalTabSwitch: View {
    @Binding var tab: PersonalTab
    @Namespace private var chip

    var body: some View {
        HStack(spacing: 2) {
            item(.chat, "Chat")
            item(.routines, "Routines")
        }
        .padding(3)
        .personalGlass(Capsule())
    }

    private func item(_ t: PersonalTab, _ title: LocalizedStringKey) -> some View {
        Button {
            guard tab != t else { return }
            Haptics.selection()
            withAnimation(Motion.snappy) { tab = t }
        } label: {
            Text(title)
                .font(.system(size: 15, weight: tab == t ? .semibold : .medium))
                .foregroundStyle(tab == t ? Theme.Personal.ink : Theme.Personal.muted)
                .padding(.horizontal, 16)
                .frame(height: 38)
                .background {
                    if tab == t {
                        Capsule().fill(Theme.Personal.chip)
                            .shadow(color: Theme.Personal.shadowNear.opacity(2), radius: 1.5, y: 1)
                            .matchedGeometryEffect(id: "chip", in: chip)
                    }
                }
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(tab == t ? .isSelected : [])
    }
}

/// The controls float over the conversation with no bar under them, the
/// way Muse's do. Only a thin strip at the very top, about the status bar's
/// height, blurs what scrolls under it, fading out within a few points;
/// below that, rows pass under Alma and the switch in plain sight. The
/// inset keeps the first row from starting beneath them.
private struct PersonalHeaderBar<H: View>: ViewModifier {
    let header: H

    func body(content: Content) -> some View {
        GeometryReader { g in
            content
                // Under the header, so Alma and the buttons stay sharp.
                .overlay(alignment: .top) {
                    VStack(spacing: 0) {
                        PersonalTopFade().frame(height: max(g.safeAreaInsets.top, 20) + PersonalTopFade.tail)
                        Spacer(minLength: 0)
                    }
                    .ignoresSafeArea(edges: .top)
                }
                .safeAreaInset(edge: .top, spacing: 0) { header }
        }
    }
}

/// A blur strip: full at the top edge, gone a few points below the status bar.
private struct PersonalTopFade: View {
    static let tail: CGFloat = 22
    @Environment(\.accessibilityReduceTransparency) private var solid

    var body: some View {
        SwiftUI.Group {
            if solid {
                Theme.Personal.page
            } else {
                Rectangle().fill(.ultraThinMaterial)
            }
        }
        .mask {
            LinearGradient(stops: [
                .init(color: .black, location: 0),
                .init(color: .black, location: 0.45),
                .init(color: .clear, location: 1),
            ], startPoint: .top, endPoint: .bottom)
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

extension View {
    func personalHeader<H: View>(@ViewBuilder _ header: () -> H) -> some View {
        modifier(PersonalHeaderBar(header: header()))
    }
}

extension View {
    /// The view a pushed page zooms out of (iOS 18+; a plain push before).
    @ViewBuilder
    func zoomSource(_ id: String, in ns: Namespace.ID?) -> some View {
        if #available(iOS 18.0, *), let ns {
            matchedTransitionSource(id: id, in: ns)
        } else {
            self
        }
    }

    /// A pushed page that grows out of its `zoomSource` and shrinks back into it.
    @ViewBuilder
    func zoomedIn(from id: String, in ns: Namespace.ID?) -> some View {
        if #available(iOS 18.0, *), let ns {
            navigationTransition(.zoom(sourceID: id, in: ns))
        } else {
            self
        }
    }
}
