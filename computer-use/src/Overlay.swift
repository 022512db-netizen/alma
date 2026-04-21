import AppKit
import Foundation
import QuartzCore

/// A transparent, always-on-top, click-through overlay that renders a virtual
/// cursor wherever Alma is about to act. Purely visual feedback: it never
/// intercepts events, never moves the user's real pointer, never shows when
/// the target app is backgrounded (see AXBridge.isTargetForeground).
///
/// Why it looks like a cursor and not a ring: humans recognise a pointer
/// instantly, so the intent ("Alma is clicking this") reads in a glance.
/// We use SF Symbol `cursorarrow.rays` so it's obviously distinct from the
/// system cursor (the rays signal "AI / augmented" in Apple's iconography).
///
/// Thread model: all AppKit work runs on the main thread. Public methods hop
/// onto main and, for `showAt` / `clickPulse`, block briefly so the animation
/// is seen before the subsequent AX action fires.
final class LensOverlay {
    static let shared = LensOverlay()

    private var window: NSWindow?
    private var view: LensView?
    private var enabled = true
    private let lock = NSLock()

    // Track the user's real cursor so the lens can dim when it crosses into
    // view-space — we never want to occlude what the user is looking at.
    private var mouseMonitor: Any?

    // Observed once; updated on `accessibilityDisplayOptionsDidChange`.
    private var reduceMotion: Bool = {
        NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
    }()

    private init() {
        NotificationCenter.default.addObserver(
            forName: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification,
            object: NSWorkspace.shared, queue: .main
        ) { [weak self] _ in
            self?.reduceMotion = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        }
    }

    func setEnabled(_ v: Bool) {
        lock.lock(); defer { lock.unlock() }
        enabled = v
        if !v { hideImmediately() }
    }

    var isEnabled: Bool {
        lock.lock(); defer { lock.unlock() }
        return enabled
    }

    // MARK: - Public API

    /// Move the virtual cursor to a point given in AX screen coordinates
    /// (top-left origin). Blocks the caller for the animation duration so the
    /// subsequent AX action is visible rather than instantaneous.
    func showAt(axPoint point: CGPoint, slideMs: Int = 180) {
        guard isEnabled else { return }
        let (target, screen) = axPointToCocoa(point)
        let dur = runMainBlocking { [unowned self] in
            self.prepare(on: screen)
            return self.view?.moveCursor(
                to: target, preferredMs: slideMs,
                reduceMotion: reduceMotion
            ) ?? 0
        }
        if dur > 0 { Thread.sleep(forTimeInterval: dur + 0.02) }
    }

    /// Play the click indicator (ripple + cursor "tap"). Blocks briefly so the
    /// ripple is visible.
    func clickPulse() {
        guard isEnabled else { return }
        _ = runMainBlocking { [unowned self] in
            self.view?.triggerClick(reduceMotion: reduceMotion)
            return 0
        }
        Thread.sleep(forTimeInterval: reduceMotion ? 0.08 : 0.22)
    }

    /// Show a "typing" badge next to the cursor (keyboard glyph). Non-blocking.
    func typeBadge() {
        guard isEnabled else { return }
        DispatchQueue.main.async { self.view?.showBadge(symbol: "keyboard") }
    }

    /// Show a directional arrow badge indicating scroll direction.
    func scrollBadge(direction: String) {
        guard isEnabled else { return }
        let symbol: String
        switch direction.lowercased() {
        case "up": symbol = "arrow.up"
        case "down": symbol = "arrow.down"
        case "left": symbol = "arrow.left"
        case "right": symbol = "arrow.right"
        default: return
        }
        DispatchQueue.main.async { self.view?.showBadge(symbol: symbol) }
    }

    /// Fade out and hide. Returns immediately.
    func hide() {
        guard isEnabled else { return }
        DispatchQueue.main.async { self.fadeOutAndOrderOut() }
    }

    // MARK: - Window lifecycle

    private func prepare(on screen: NSScreen) {
        if window?.screen === screen { return }
        tearDownWindow()

        // A full-screen transparent window on the target's screen. This lets
        // the cursor (a CALayer inside) move freely and drop a motion trail
        // without worrying about window bounds.
        let w = NSWindow(contentRect: screen.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        w.isOpaque = false
        w.backgroundColor = .clear
        w.hasShadow = false
        w.level = .floating
        w.ignoresMouseEvents = true
        // The virtual cursor follows the USER, not the target app — so we
        // ALWAYS want it on the user's current Space. Using
        // `.canJoinAllSpaces` means the overlay is already present wherever
        // the user is, no matter which Space the target app lives on.
        // `.fullScreenAuxiliary` lets it show above full-screen apps.
        w.collectionBehavior = [.canJoinAllSpaces, .transient, .ignoresCycle, .fullScreenAuxiliary, .stationary]
        w.hidesOnDeactivate = false
        w.alphaValue = 0.0
        w.setFrame(screen.frame, display: false)

        let contentRect = NSRect(origin: .zero, size: screen.frame.size)
        let v = LensView(frame: contentRect)
        w.contentView = v

        window = w
        view = v

        startMouseMonitor()
    }

    private func tearDownWindow() {
        stopMouseMonitor()
        window?.orderOut(nil)
        window = nil
        view = nil
    }

    private func fadeOutAndOrderOut() {
        guard let w = window else { return }
        NSAnimationContext.runAnimationGroup({ ctx in
            ctx.duration = reduceMotion ? 0.08 : 0.16
            ctx.timingFunction = CAMediaTimingFunction(name: .easeIn)
            w.animator().alphaValue = 0
        }, completionHandler: { [weak self] in
            self?.tearDownWindow()
        })
    }

    private func hideImmediately() {
        DispatchQueue.main.async {
            self.window?.alphaValue = 0
            self.tearDownWindow()
        }
    }

    // MARK: - Proximity fade
    //
    // Watch the user's real mouse anywhere on screen. When it comes within
    // ~140pt of the lens, fade the overlay down proportionally (to min 0.15
    // alpha) so it never gets in the user's way.

    private func startMouseMonitor() {
        guard mouseMonitor == nil else { return }
        mouseMonitor = NSEvent.addGlobalMonitorForEvents(matching: [.mouseMoved, .leftMouseDragged, .rightMouseDragged]) { [weak self] _ in
            self?.updateProximity(NSEvent.mouseLocation)
        }
    }

    private func stopMouseMonitor() {
        if let m = mouseMonitor { NSEvent.removeMonitor(m) }
        mouseMonitor = nil
    }

    private func updateProximity(_ userCocoa: NSPoint) {
        guard let w = window, w.isVisible, let v = view else { return }
        // Current cursor position in view coords.
        let cursor = v.cursorPositionInView
        let local = w.convertPoint(fromScreen: userCocoa)
        let dx = local.x - cursor.x
        let dy = local.y - cursor.y
        let dist = sqrt(dx * dx + dy * dy)
        let far: CGFloat = 160
        let near: CGFloat = 40
        let alpha: CGFloat
        if dist >= far { alpha = 1.0 }
        else if dist <= near { alpha = 0.15 }
        else { alpha = 0.15 + (dist - near) / (far - near) * 0.85 }
        // Snap if the change is tiny; otherwise glide.
        DispatchQueue.main.async {
            NSAnimationContext.runAnimationGroup { ctx in
                ctx.duration = 0.12
                ctx.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
                w.animator().alphaValue = alpha
            }
        }
    }

    // MARK: - Coord conversion

    /// Convert an AX top-left-origin screen point to a point in the
    /// containing screen's Cocoa window-local coord system (bottom-left
    /// origin, y=0 at screen bottom). Returns the target screen too so the
    /// overlay window can be opened on the correct display.
    private func axPointToCocoa(_ p: CGPoint) -> (pointInWindow: NSPoint, screen: NSScreen) {
        let screens = NSScreen.screens
        // NSScreen.screens[0] is the primary screen (menu bar); AX y=0 is its
        // top. For points on other screens we find the screen whose frame
        // contains the point in Cocoa coords.
        let primary = screens.first ?? NSScreen.main ?? NSScreen()
        let cocoaY = primary.frame.maxY - p.y
        let cocoaPoint = NSPoint(x: p.x, y: cocoaY)

        let targetScreen = screens.first(where: { $0.frame.contains(cocoaPoint) }) ?? primary
        let windowLocal = NSPoint(
            x: cocoaPoint.x - targetScreen.frame.origin.x,
            y: cocoaPoint.y - targetScreen.frame.origin.y
        )
        return (windowLocal, targetScreen)
    }

    // MARK: - Utilities

    /// Run a closure on the main queue, waiting for its return value.
    @discardableResult
    private func runMainBlocking<T>(_ body: @escaping () -> T) -> T {
        if Thread.isMainThread { return body() }
        let sem = DispatchSemaphore(value: 0)
        var out: T!
        DispatchQueue.main.async {
            out = body()
            sem.signal()
        }
        sem.wait()
        return out
    }
}

// MARK: - LensView
//
// Draws the cursor + halo ring + trail + badge. Everything is Core Animation
// so movement is driven by CASpringAnimation for that subtle overshoot-and-
// settle that reads as "human hand".

private final class LensView: NSView {
    // Arrow-shaped virtual cursor. Classic macOS cursor silhouette (SF Symbol
    // `cursorarrow`, vector so it stays crisp at any size) drawn white with
    // black outline — like the real system cursor — plus a soft accent-blue
    // glow so users can tell at a glance that this one is AI-controlled,
    // not their own pointer. Tip at layer top-left = `position`.
    private let cursorLayer = CALayer()
    private let badgeLayer = CALayer()
    private let trailRoot = CALayer()

    private var cursorPoint: CGPoint = .zero
    private var cursorSize: CGSize { CGSize(width: 28, height: 28) }
    // Tip of the Mac arrow cursor is at the top-LEFT of the image — same
    // hotspot convention every macOS app uses.
    private var tipAnchor: CGPoint { CGPoint(x: 0.0, y: 1.0) }

    var cursorPositionInView: CGPoint { cursorPoint }

    override init(frame frameRect: NSRect) {
        super.init(frame: frameRect)
        wantsLayer = true
        let root = CALayer()
        root.frame = bounds
        layer = root
        root.masksToBounds = false

        // Trail root at bottom so fading trail orbs sit behind the live cursor.
        trailRoot.frame = bounds
        root.addSublayer(trailRoot)

        // Cursor: simple white teardrop-triangle with a soft white glow.
        cursorLayer.bounds = CGRect(origin: .zero, size: cursorSize)
        cursorLayer.anchorPoint = tipAnchor
        cursorLayer.contentsGravity = .resizeAspect
        cursorLayer.contentsScale = NSScreen.main?.backingScaleFactor ?? 2.0
        cursorLayer.contents = Self.makeCursorImage(size: cursorSize)
        // Layer-level shadow is baked into the image; leave CALayer.shadow at
        // defaults so we don't double up.
        root.addSublayer(cursorLayer)

        // Badge: SF Symbol for type / scroll feedback.
        badgeLayer.bounds = CGRect(origin: .zero, size: CGSize(width: 22, height: 22))
        badgeLayer.anchorPoint = CGPoint(x: 0.5, y: 0.5)
        badgeLayer.contentsGravity = .resizeAspect
        badgeLayer.contentsScale = cursorLayer.contentsScale
        badgeLayer.opacity = 0
        root.addSublayer(badgeLayer)
    }

    required init?(coder: NSCoder) { fatalError() }

    /// Move the cursor to a new point. Returns the total animation duration
    /// in seconds (caller uses this to block briefly so the motion is seen).
    @discardableResult
    func moveCursor(to point: CGPoint, preferredMs: Int, reduceMotion: Bool) -> TimeInterval {
        guard let win = window else { return 0 }
        let wasVisible = win.isVisible && win.alphaValue > 0
        if !wasVisible {
            // First appearance: place immediately, fade+scale-in for a
            // smoother entrance than an abrupt pop.
            placeImmediately(at: point)
            win.orderFrontRegardless()
            if !reduceMotion {
                cursorLayer.transform = CATransform3DMakeScale(0.55, 0.55, 1)
                CATransaction.begin()
                CATransaction.setAnimationDuration(0.18)
                CATransaction.setAnimationTimingFunction(CAMediaTimingFunction(name: .easeOut))
                cursorLayer.transform = CATransform3DIdentity
                CATransaction.commit()
            }
            NSAnimationContext.runAnimationGroup { ctx in
                ctx.duration = reduceMotion ? 0.10 : 0.18
                ctx.timingFunction = CAMediaTimingFunction(name: .easeOut)
                win.animator().alphaValue = 1.0
            }
            return reduceMotion ? 0.10 : 0.20
        }

        let from = cursorPoint
        let to = point
        let distance = hypot(to.x - from.x, to.y - from.y)

        if reduceMotion {
            placeImmediately(at: to)
            return 0.0
        }

        // Fitts-ish duration: human hand motion scales sub-linearly with
        // distance. Min 140ms for nearby hops, capped at 520ms for long
        // sweeps. Feels snappy on buttons, deliberate on cross-screen moves.
        let duration = max(0.14, min(0.52, 0.13 + sqrt(distance) / 95))

        // Emit the trail BEFORE we start moving — ghost dots mark the path.
        emitTrail(from: from, to: to, duration: duration)

        // Critically-damped-ish spring: minimal overshoot, gentle settle.
        // That "land cleanly and stop" feel is what separates elegant from
        // bouncy-toy.
        let spring = CASpringAnimation(keyPath: "position")
        spring.damping = 24
        spring.mass = 1
        spring.stiffness = 200
        spring.initialVelocity = 0
        spring.duration = duration
        spring.fromValue = from
        spring.toValue = to
        spring.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        spring.fillMode = .forwards
        spring.isRemovedOnCompletion = false

        CATransaction.begin()
        CATransaction.setDisableActions(true)
        cursorLayer.position = to
        CATransaction.commit()

        cursorLayer.add(spring, forKey: "move")

        cursorPoint = to
        return duration
    }

    /// Skip animation — used on first appearance and Reduce-Motion paths.
    private func placeImmediately(at point: CGPoint) {
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        cursorLayer.position = point
        // Tip at `point`; body extends DOWN-RIGHT (standard Mac cursor).
        // Put the badge below-right of the cursor body.
        badgeLayer.position = CGPoint(x: point.x + 30, y: point.y - 30)
        CATransaction.commit()
        cursorPoint = point
    }

    /// Drop a row of shrinking, fading mini-orbs along the motion path. They
    /// trail behind the main orb like a glowing comet tail.
    private func emitTrail(from: CGPoint, to: CGPoint, duration: TimeInterval) {
        let steps = 6
        for i in 0..<steps {
            let t = CGFloat(i + 1) / CGFloat(steps + 1)
            let p = CGPoint(
                x: from.x + (to.x - from.x) * t,
                y: from.y + (to.y - from.y) * t
            )
            // Mini-orb: solid blue dot with a glow. Size decays along the path.
            let size: CGFloat = 14 - CGFloat(i) * 1.3
            let mini = CALayer()
            mini.bounds = CGRect(x: 0, y: 0, width: size, height: size)
            mini.cornerRadius = size / 2
            mini.anchorPoint = CGPoint(x: 0.5, y: 0.5)
            mini.position = p
            mini.backgroundColor = accentColor.cgColor
            mini.shadowColor = accentColor.cgColor
            mini.shadowOpacity = 0.6
            mini.shadowRadius = 4
            mini.shadowOffset = .zero
            mini.opacity = 0
            trailRoot.addSublayer(mini)

            let delay = duration * Double(i) / Double(steps)
            let peak: Float = Float(0.65 - Double(i) * 0.08)

            let flash = CAKeyframeAnimation(keyPath: "opacity")
            flash.values = [0.0, peak, 0.0]
            flash.keyTimes = [0.0, 0.35, 1.0]
            flash.duration = duration * 1.1
            flash.beginTime = CACurrentMediaTime() + delay
            flash.fillMode = .forwards
            flash.isRemovedOnCompletion = false
            mini.add(flash, forKey: "flash")

            DispatchQueue.main.asyncAfter(deadline: .now() + delay + duration + 0.2) {
                mini.removeFromSuperlayer()
            }
        }
    }

    /// Click indicator: a quick shrink + release on the cursor. No ring,
    /// no ripple. Matches the "teardrop pressed a button" metaphor.
    func triggerClick(reduceMotion: Bool) {
        if reduceMotion {
            let flash = CAKeyframeAnimation(keyPath: "opacity")
            flash.values = [1.0, 0.55, 1.0]
            flash.keyTimes = [0.0, 0.3, 1.0]
            flash.duration = 0.14
            cursorLayer.add(flash, forKey: "rmflash")
            return
        }

        let press = CAKeyframeAnimation(keyPath: "transform.scale")
        press.values = [1.0, 0.82, 1.04, 1.0]
        press.keyTimes = [0.0, 0.28, 0.68, 1.0]
        press.duration = 0.28
        press.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        cursorLayer.add(press, forKey: "press")
    }

    /// Show a small SF Symbol badge next to the cursor (below-right of the
    /// tip, clear of the cursor body which extends down-left). Fades in,
    /// holds, fades out. Distinguishes type / scroll from plain clicks.
    func showBadge(symbol: String) {
        guard let img = Self.makeBadgeImage(symbol: symbol, size: badgeLayer.bounds.size) else { return }
        badgeLayer.contents = img
        // Tip at cursorPoint, body down-right → put badge below-right of body.
        let offset = CGPoint(x: cursorPoint.x + 30, y: cursorPoint.y - 30)
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        badgeLayer.position = offset
        CATransaction.commit()
        let fade = CAKeyframeAnimation(keyPath: "opacity")
        fade.values = [0.0, 1.0, 1.0, 0.0]
        fade.keyTimes = [0.0, 0.15, 0.85, 1.0]
        fade.duration = 0.6
        fade.isRemovedOnCompletion = true
        badgeLayer.add(fade, forKey: "badgeFade")
    }

    // MARK: - Image factories

    private var accentColor: NSColor {
        NSColor.controlAccentColor.usingColorSpace(.sRGB)
            ?? NSColor(calibratedRed: 0.039, green: 0.518, blue: 1.0, alpha: 1.0)
    }

    /// A virtual cursor visually DISTINCT from the system arrow — users
    /// must never mistake it for their own pointer. We draw an accent-blue
    /// filled circular orb with a subtle glow ring, anchored at top-left
    /// (same hotspot as the real cursor, so clicks and visuals align).
    ///
    /// Why not a tinted arrow: when the user glances at the screen and sees
    /// something that looks like their cursor at a spot they didn't move to,
    /// they inevitably read it as "my cursor got stolen" — which was the
    /// whole original complaint. A ring / orb glyph reads unambiguously as
    /// "something else, not the system cursor".
    static func makeCursorImage(size: CGSize) -> CGImage? {
        let scale: CGFloat = 2.0
        let pixelW = Int(size.width * scale)
        let pixelH = Int(size.height * scale)
        guard let rep = NSBitmapImageRep(
            bitmapDataPlanes: nil,
            pixelsWide: pixelW, pixelsHigh: pixelH,
            bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB,
            bitmapFormat: .alphaFirst,
            bytesPerRow: 0, bitsPerPixel: 32
        ) else { return nil }
        rep.size = size

        guard let ctx = NSGraphicsContext(bitmapImageRep: rep) else { return nil }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = ctx
        let cg = ctx.cgContext

        let w = size.width
        let h = size.height
        // Place the orb in the top-left quadrant so its visual centre lands
        // close to the `position` point (top-left anchor). A diameter of
        // ~60% of the layer gives room for the outer glow.
        let diameter = min(w, h) * 0.62
        let orbOrigin = CGPoint(x: 2, y: h - diameter - 2) // top-left quadrant (Cocoa y-flipped)
        let orbRect = CGRect(origin: orbOrigin, size: CGSize(width: diameter, height: diameter))
        let center = CGPoint(x: orbRect.midX, y: orbRect.midY)

        // Soft outer glow ring — widens the visual footprint without
        // claiming more click area.
        let accent = NSColor.controlAccentColor.usingColorSpace(.sRGB)
            ?? NSColor(calibratedRed: 0.039, green: 0.518, blue: 1.0, alpha: 1.0)
        let accentCG = CGColor(red: accent.redComponent, green: accent.greenComponent, blue: accent.blueComponent, alpha: 1.0)
        let glowColors: CFArray = [
            CGColor(red: accent.redComponent, green: accent.greenComponent, blue: accent.blueComponent, alpha: 0.55),
            CGColor(red: accent.redComponent, green: accent.greenComponent, blue: accent.blueComponent, alpha: 0.0),
        ] as CFArray
        if let cs = CGColorSpace(name: CGColorSpace.sRGB),
           let glow = CGGradient(colorsSpace: cs, colors: glowColors, locations: [0.0, 1.0])
        {
            cg.drawRadialGradient(
                glow,
                startCenter: center, startRadius: diameter * 0.45,
                endCenter: center, endRadius: diameter * 1.05,
                options: [.drawsAfterEndLocation]
            )
        }

        // Filled orb with a white specular highlight top-left.
        cg.setFillColor(accentCG)
        cg.fillEllipse(in: orbRect)

        let specularCenter = CGPoint(x: orbRect.minX + diameter * 0.32, y: orbRect.maxY - diameter * 0.32)
        if let cs = CGColorSpace(name: CGColorSpace.sRGB),
           let spec = CGGradient(
               colorsSpace: cs,
               colors: [
                   CGColor(red: 1, green: 1, blue: 1, alpha: 0.55),
                   CGColor(red: 1, green: 1, blue: 1, alpha: 0.0),
               ] as CFArray,
               locations: [0.0, 1.0]
           )
        {
            cg.saveGState()
            cg.addEllipse(in: orbRect); cg.clip()
            cg.drawRadialGradient(
                spec,
                startCenter: specularCenter, startRadius: 0,
                endCenter: specularCenter, endRadius: diameter * 0.55,
                options: []
            )
            cg.restoreGState()
        }

        // Thin white rim so the orb reads cleanly against dark/light BGs.
        cg.setLineWidth(1.25)
        cg.setStrokeColor(CGColor(red: 1, green: 1, blue: 1, alpha: 0.9))
        cg.strokeEllipse(in: orbRect.insetBy(dx: 0.6, dy: 0.6))

        NSGraphicsContext.restoreGraphicsState()
        return rep.cgImage
    }

    /// Draw the orb base (unused; kept for future alternative style).
    static func makeOrbImage(size: CGSize) -> CGImage? {
        let scale: CGFloat = 2.0
        let pixelW = Int(size.width * scale)
        let pixelH = Int(size.height * scale)
        guard let rep = NSBitmapImageRep(
            bitmapDataPlanes: nil,
            pixelsWide: pixelW, pixelsHigh: pixelH,
            bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB,
            bitmapFormat: .alphaFirst,
            bytesPerRow: 0, bitsPerPixel: 32
        ) else { return nil }
        rep.size = size

        guard let ctx = NSGraphicsContext(bitmapImageRep: rep) else { return nil }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = ctx
        let cg = ctx.cgContext

        let w = size.width, h = size.height
        let rect = CGRect(x: 0, y: 0, width: w, height: h)
        let center = CGPoint(x: w * 0.5, y: h * 0.5)
        let radius = min(w, h) * 0.5

        // Radial gradient colours. The specular is placed a touch up-left of
        // centre for an implied "light source", matching the way Codex's
        // frames look lit. Alpha eases out so the orb blends into its shadow
        // halo without a hard edge.
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        let colors: CFArray = [
            CGColor(red: 0.92, green: 0.97, blue: 1.00, alpha: 0.96), // bright specular
            CGColor(red: 0.46, green: 0.78, blue: 1.00, alpha: 0.98), // soft cyan
            CGColor(red: 0.10, green: 0.54, blue: 1.00, alpha: 0.97), // brand blue
            CGColor(red: 0.04, green: 0.34, blue: 0.92, alpha: 0.65), // deep blue
            CGColor(red: 0.04, green: 0.34, blue: 0.92, alpha: 0.00), // transparent edge
        ] as CFArray
        let locations: [CGFloat] = [0.0, 0.25, 0.55, 0.80, 1.0]
        guard let gradient = CGGradient(colorsSpace: colorSpace, colors: colors, locations: locations) else {
            NSGraphicsContext.restoreGraphicsState()
            return nil
        }

        // Main radial — specular slightly up-left, fall-off radial to edge.
        let highlight = CGPoint(x: center.x - w * 0.08, y: center.y + h * 0.08)
        cg.drawRadialGradient(
            gradient,
            startCenter: highlight, startRadius: 0,
            endCenter: center, endRadius: radius,
            options: [.drawsAfterEndLocation]
        )

        // Second, subtler pass to deepen the rim — small ring of deeper blue.
        let rimColors: CFArray = [
            CGColor(red: 0.04, green: 0.34, blue: 0.92, alpha: 0.0),
            CGColor(red: 0.02, green: 0.28, blue: 0.80, alpha: 0.45),
            CGColor(red: 0.02, green: 0.28, blue: 0.80, alpha: 0.0),
        ] as CFArray
        let rimLocations: [CGFloat] = [0.76, 0.90, 1.0]
        if let rim = CGGradient(colorsSpace: colorSpace, colors: rimColors, locations: rimLocations) {
            cg.drawRadialGradient(
                rim,
                startCenter: center, startRadius: 0,
                endCenter: center, endRadius: radius,
                options: []
            )
        }

        // Mask hard edge with a circular clip so stray pixels at (w/2, 0) etc.
        // don't show as a square. (Not strictly required since alpha eases
        // to 0 at the edge, but cheap insurance.)
        _ = rect

        NSGraphicsContext.restoreGraphicsState()
        return rep.cgImage
    }

    /// Draw the swirl: three soft diagonal stripes clipped to the orb's
    /// disc. The outer layer rotates this image continuously, producing the
    /// morphing-refraction look of Codex's lens animation.
    static func makeSwirlImage(size: CGSize) -> CGImage? {
        let scale: CGFloat = 2.0
        let pixelW = Int(size.width * scale)
        let pixelH = Int(size.height * scale)
        guard let rep = NSBitmapImageRep(
            bitmapDataPlanes: nil,
            pixelsWide: pixelW, pixelsHigh: pixelH,
            bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB,
            bitmapFormat: .alphaFirst,
            bytesPerRow: 0, bitsPerPixel: 32
        ) else { return nil }
        rep.size = size

        guard let ctx = NSGraphicsContext(bitmapImageRep: rep) else { return nil }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = ctx
        let cg = ctx.cgContext

        let w = size.width, h = size.height
        let center = CGPoint(x: w * 0.5, y: h * 0.5)
        let radius = min(w, h) * 0.5

        // Clip to a circle slightly smaller than the orb so stripes don't
        // bleed past the rim.
        cg.saveGState()
        cg.addEllipse(in: CGRect(x: center.x - radius * 0.94, y: center.y - radius * 0.94,
                                 width: radius * 1.88, height: radius * 1.88))
        cg.clip()

        // Rotate the stripe band by -28° from vertical — same slant as
        // Codex's frames. Stripes are drawn vertically in the rotated frame.
        cg.translateBy(x: center.x, y: center.y)
        cg.rotate(by: -28 * .pi / 180)

        // Three stripes: thin, evenly spaced, with soft feathered edges via
        // horizontal gradient. The middle stripe is brightest.
        let stripeW: CGFloat = w * 0.22
        let spacing: CGFloat = w * 0.36
        let colors: CFArray = [
            CGColor(red: 1, green: 1, blue: 1, alpha: 0.0),
            CGColor(red: 1, green: 1, blue: 1, alpha: 0.55),
            CGColor(red: 1, green: 1, blue: 1, alpha: 0.0),
        ] as CFArray
        let locs: [CGFloat] = [0, 0.5, 1]
        guard let colorSpace = CGColorSpace(name: CGColorSpace.sRGB),
              let grad = CGGradient(colorsSpace: colorSpace, colors: colors, locations: locs)
        else {
            cg.restoreGState()
            NSGraphicsContext.restoreGraphicsState()
            return nil
        }

        for offset in [-spacing, 0, spacing] {
            cg.saveGState()
            cg.translateBy(x: offset, y: 0)
            cg.clip(to: CGRect(x: -stripeW, y: -h, width: stripeW * 2, height: h * 2))
            cg.drawLinearGradient(
                grad,
                start: CGPoint(x: -stripeW, y: 0),
                end: CGPoint(x: stripeW, y: 0),
                options: []
            )
            cg.restoreGState()
        }

        cg.restoreGState()
        NSGraphicsContext.restoreGraphicsState()
        return rep.cgImage
    }

    static func makeBadgeImage(symbol: String, size: CGSize) -> CGImage? {
        let cfg = NSImage.SymbolConfiguration(pointSize: size.width * 0.7, weight: .bold, scale: .medium)
        guard let base = NSImage(systemSymbolName: symbol, accessibilityDescription: nil)?
                .withSymbolConfiguration(cfg) else { return nil }

        let scale: CGFloat = 2.0
        guard let rep = NSBitmapImageRep(
            bitmapDataPlanes: nil,
            pixelsWide: Int(size.width * scale), pixelsHigh: Int(size.height * scale),
            bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false,
            colorSpaceName: .deviceRGB,
            bitmapFormat: .alphaFirst,
            bytesPerRow: 0, bitsPerPixel: 32
        ) else { return nil }
        rep.size = size
        guard let ctx = NSGraphicsContext(bitmapImageRep: rep) else { return nil }
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = ctx

        // Rounded accent-color pill behind glyph, white symbol on top.
        let pill = NSBezierPath(roundedRect: NSRect(origin: .zero, size: size), xRadius: 5, yRadius: 5)
        NSColor.controlAccentColor.setFill()
        pill.fill()

        let white = tint(image: base, with: .white)
        let target = NSRect(origin: CGPoint(x: (size.width - base.size.width) / 2,
                                            y: (size.height - base.size.height) / 2),
                            size: base.size)
        white.draw(in: target, from: .zero, operation: .sourceOver, fraction: 1.0)

        NSGraphicsContext.restoreGraphicsState()
        return rep.cgImage
    }

    /// Produce a tinted copy of a template SF Symbol image.
    private static func tint(image: NSImage, with color: NSColor) -> NSImage {
        let tinted = NSImage(size: image.size)
        tinted.lockFocus()
        color.set()
        let rect = NSRect(origin: .zero, size: image.size)
        image.draw(in: rect, from: .zero, operation: .sourceOver, fraction: 1.0)
        rect.fill(using: .sourceIn)
        tinted.unlockFocus()
        return tinted
    }
}

private var accentColor: NSColor {
    NSColor.controlAccentColor.usingColorSpace(.sRGB)
        ?? NSColor(calibratedRed: 0.039, green: 0.518, blue: 1.0, alpha: 1.0)
}
