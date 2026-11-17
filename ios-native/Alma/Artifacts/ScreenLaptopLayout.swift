// The iPhone Duo half-folded like a laptop: hinge across the middle, the
// top half standing up, the bottom half flat on the table. The full-screen
// computer page becomes one: the computer's screen fills the top half, the
// bottom half is its keyboard with a trackpad below, and nothing sits in
// the hinge.
//
// The posture comes from the system, not the screen's shape: SwiftUI's
// `onHingeChange` (DeviceHinge.Status .partiallyOpen, iOS 27.1) says the
// phone is half open, and the `.division` reserved region
// (GeometryProxy.reservedRegions, iOS 27.1) says where the hinge runs and
// how much room it takes. A hinge running across (wider than tall) is the
// laptop; one running down is the book, which stays as it is.

import SwiftUI

// MARK: - Posture

enum ScreenLaptopPosture {
    /// The hinge's status, as far as the layout cares.
    enum Hinge: Equatable { case unknown, closed, partiallyOpen, fullyOpen }

    /// Half open with the hinge across. The division region says which way
    /// the hinge runs; without one (a system that reports no region), a
    /// clamshell's hinge runs across a screen taller than wide.
    static func isLaptop(hinge: Hinge?, divisions: [CGRect], size: CGSize) -> Bool {
        guard hinge == .partiallyOpen else { return false }
        if let d = divisions.first(where: { $0.width > 0 && $0.height > 0 }) {
            return d.width > d.height
        }
        return size.height > size.width
    }

    /// The Screen tab in the sheet, as the phone folds: folding into the
    /// laptop opens the full page (which then takes the laptop layout);
    /// unfolding closes it again, but only when the fold opened it. Returns
    /// whether the full page shows, and whether the fold opened it.
    static func fullPage(folded: Bool, shown: Bool, byFold: Bool) -> (shown: Bool, byFold: Bool) {
        if folded { return shown ? (true, byFold) : (true, true) }
        return byFold ? (false, false) : (shown, false)
    }

    /// The hinge's division regions in the proxy's space (empty before iOS 27.1).
    static func divisions(in g: GeometryProxy) -> [CGRect] {
        #if compiler(>=6.4)
        if #available(iOS 27.1, *) {
            return g.reservedRegions(kind: .division).filter(\.isActive).map(\.frame)
        }
        #endif
        return []
    }
}

#if compiler(>=6.4)
@available(iOS 27.1, *)
extension ScreenLaptopPosture.Hinge {
    init?(_ hinge: DeviceHinge?) {
        guard let hinge else { return nil }
        switch hinge.status {
        case .closed: self = .closed
        case .partiallyOpen: self = .partiallyOpen
        case .fullyOpen: self = .fullyOpen
        default: self = .unknown
        }
    }
}
#endif

/// Reports whether the device is in the laptop posture, as it changes.
private struct ScreenLaptopPostureReader: ViewModifier {
    let onChange: (Bool) -> Void

    @State private var hinge: ScreenLaptopPosture.Hinge?
    @State private var geometry = Geometry()

    struct Geometry: Equatable {
        var size: CGSize = .zero
        var divisions: [CGRect] = []
    }

    private var laptop: Bool {
        ScreenLaptopPosture.isLaptop(hinge: hinge, divisions: geometry.divisions, size: geometry.size)
    }

    func body(content: Content) -> some View {
        observingHinge(content)
            .onGeometryChange(for: Geometry.self) { g in
                Geometry(size: g.size, divisions: ScreenLaptopPosture.divisions(in: g))
            } action: { geometry = $0 }
            .onChange(of: laptop, initial: true) { _, now in onChange(now) }
    }

    @ViewBuilder private func observingHinge(_ content: Content) -> some View {
        #if compiler(>=6.4)
        if #available(iOS 27.1, *) {
            content.onHingeChange { _, new in hinge = ScreenLaptopPosture.Hinge(new.hinge) }
        } else {
            content
        }
        #else
        content
        #endif
    }
}

extension View {
    /// Called with true when the device is half folded with its hinge
    /// across (the laptop posture), false when it leaves it.
    func onScreenLaptopPosture(_ action: @escaping (Bool) -> Void) -> some View {
        modifier(ScreenLaptopPostureReader(onChange: action))
    }
}

// MARK: - Split

/// The page cut at the hinge: the screen above, the keys below, the hinge
/// band between left empty.
struct ScreenLaptopSplit: Equatable {
    var top: CGFloat
    var gap: CGFloat
    var bottom: CGFloat

    /// The seam left between the halves when there is no hinge to avoid
    /// (the layout forced on by hand).
    static let seam: CGFloat = 10

    /// `divisions` in the same space as `height`; `middle` is where the
    /// physical screen's middle falls, for when there is no region.
    static func make(height: CGFloat, divisions: [CGRect], middle: CGFloat?) -> ScreenLaptopSplit {
        guard height > 0 else { return ScreenLaptopSplit(top: 0, gap: 0, bottom: 0) }
        if let d = divisions.first(where: { $0.width > $0.height && $0.minY > 0 && $0.maxY < height }) {
            return ScreenLaptopSplit(top: d.minY, gap: d.height, bottom: height - d.maxY)
        }
        let mid = min(max(middle ?? height / 2, height * 0.3), height * 0.7)
        let top = (mid - seam / 2).rounded()
        return ScreenLaptopSplit(top: top, gap: seam, bottom: height - top - seam)
    }
}

// MARK: - Layout

/// The laptop: `screen` (the picture, or what stands in for it) above the
/// hinge, the keyboard and trackpad below.
struct ScreenLaptopLayout<Screen: View>: View {
    let live: ScreenLiveModel
    @ViewBuilder let screen: () -> Screen

    /// Holds the phone's keyboard claim, so no bar under this page raises
    /// the software keyboard over these keys.
    @State private var owner = UUID()

    var body: some View {
        GeometryReader { g in
            let global = g.frame(in: .global)
            let split = ScreenLaptopSplit.make(height: g.size.height,
                                               divisions: ScreenLaptopPosture.divisions(in: g),
                                               middle: global.maxY / 2 - global.minY)
            let picture = ScreenStage.fit(aspect, in: CGSize(width: g.size.width, height: split.top))
            VStack(spacing: 0) {
                screen()
                    .frame(width: g.size.width, height: split.top)
                    .clipped()
                Color.black.frame(height: split.gap)
                ScreenLaptopDeck(live: live, picture: picture, bottomInset: g.safeAreaInsets.bottom)
                    .frame(width: g.size.width, height: split.bottom)
            }
        }
        // The deck reaches the bottom edge and keeps its keys clear of the
        // home indicator itself; the screen's middle is the window's.
        .ignoresSafeArea(.container, edges: .bottom)
        .onAppear {
            live.claimKeyboard(owner)
            live.keyboardShown = false
        }
        .onDisappear { live.releaseKeyboard(owner) }
    }

    private var aspect: CGFloat {
        let s = live.displaySize
        return s.width > 0 && s.height > 0 ? s.width / s.height : 16 / 9
    }
}

/// The bottom half: the keyboard, and the trackpad below it when there is
/// room (a short half keeps only the keys; the picture is a trackpad too).
private struct ScreenLaptopDeck: View {
    let live: ScreenLiveModel
    let picture: CGSize
    let bottomInset: CGFloat

    var body: some View {
        GeometryReader { g in
            let m = ScreenLaptopMetrics(size: CGSize(width: g.size.width, height: max(0, g.size.height - bottomInset)))
            VStack(spacing: m.gap) {
                ScreenLaptopKeyboard(live: live, metrics: m)
                if let pad = m.trackpad {
                    ScreenLaptopTrackpad(live: live, picture: picture)
                        .frame(width: pad.width, height: pad.height)
                }
            }
            .padding(.top, m.top)
            .frame(width: g.size.width, alignment: .top)
        }
        .background(Color.black)
    }
}

// MARK: - Trackpad

/// The palm rest's trackpad: the picture's mouse mode, on its own strip.
/// One finger moves the pointer, a tap clicks, two fingers tap a
/// right-click and slide to scroll, hold then slide drags.
struct ScreenLaptopTrackpad: View {
    let live: ScreenLiveModel
    /// The picture as laid out above: the strip moves the pointer as far
    /// as the same stroke on the picture would.
    let picture: CGSize

    var body: some View {
        RoundedRectangle(cornerRadius: 12, style: .continuous)
            .fill(Theme.Surface.composer.opacity(0.55))
            .overlay {
                RoundedRectangle(cornerRadius: 12, style: .continuous)
                    .strokeBorder(Theme.Surface.separator.opacity(0.6), lineWidth: 1)
            }
            .overlay {
                GeometryReader { g in
                    PageTouchSurface(size: picture, pageSize: live.displaySize, zoom: .constant(PageZoom()),
                                     viewport: g.size, longPress: true, pointer: { live.cursor }) { event in
                        Self.handle(event, live: live)
                    }
                }
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel("Trackpad")
            .accessibilityIdentifier("screen.trackpad")
    }

    @MainActor static func handle(_ event: PageTouchSurface.Event, live: ScreenLiveModel) {
        switch event {
        case .tap(let p):
            Haptics.impact(.light)
            live.click(at: p)
        case .longPress(let p):
            live.rightClick(at: p)
        case .secondaryTap(let p):
            Haptics.impact(.medium)
            live.rightClick(at: p)
        case .scroll(let at, let by):
            live.scroll(at: at, by: by)
        case .move(let p):
            live.move(to: p)
        case .holdArmed:
            Haptics.impact(.medium)
        case .press(let p):
            live.pointerDown(at: p)
        case .release(let p):
            live.pointerUp(at: p)
        }
    }
}
