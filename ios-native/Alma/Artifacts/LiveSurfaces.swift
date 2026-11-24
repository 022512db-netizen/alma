// The pieces a live Mac picture on the phone is made of, shared by the
// Browser tab (one page) and the Screen tab (the whole desktop): a Metal
// surface for the WebRTC track, and a touch surface that turns fingers
// into taps, scrolls and a local pinch zoom.

import SwiftUI
import UIKit
import CoreImage
import WebRTC

// MARK: - Video surface

/// A Metal-backed renderer for the Mac's video track. Reports the first
/// drawn frame so the JPEG underneath can be dropped without a black flash.
struct RTCVideoSurface: UIViewRepresentable {
    let track: RTCVideoTrack
    let onFirstFrame: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(onFirstFrame: onFirstFrame) }

    func makeUIView(context: Context) -> VideoHost {
        let host = VideoHost(delegate: context.coordinator)
        host.attach(track)
        context.coordinator.track = track
        return host
    }

    func updateUIView(_ host: VideoHost, context: Context) {
        guard context.coordinator.track !== track else { return }
        host.attach(track)
        context.coordinator.track = track
        context.coordinator.reported = false
    }

    static func dismantleUIView(_ host: VideoHost, coordinator: Coordinator) {
        host.detach()
        coordinator.track = nil
    }

    @MainActor final class Coordinator: NSObject, RTCVideoViewDelegate {
        var track: RTCVideoTrack?
        var reported = false
        let onFirstFrame: () -> Void

        init(onFirstFrame: @escaping () -> Void) { self.onFirstFrame = onFirstFrame }

        nonisolated func videoView(_ videoView: RTCVideoRenderer, didChangeVideoSize size: CGSize) {
            guard size.width > 0, size.height > 0 else { return }
            nonisolated(unsafe) let drew = videoView
            Task { @MainActor [weak self] in
                if let v = drew as? StillVideoView { v.host?.renewalDrew(v) }
                guard let self, !self.reported else { return }
                self.reported = true
                NSLog("[BrowserLive] video first frame %.0fx%.0f", size.width, size.height)
                Log.view.info("screen video: first frame \(Int(size.width))×\(Int(size.height))")
                self.onFirstFrame()
            }
        }
    }
}

/// Holds the Metal view and can put a new one in its place. A drawable
/// that went blank while frames stopped drew nothing new once they came
/// again (only a resize brought it back), so a picture that started moving
/// after a still went black on the phone and stayed black for as long as
/// it moved, with the Mac sending lit frames all along. When the still
/// hands the picture back, a new Metal view takes it, under the still,
/// which goes only once the new view has drawn.
final class VideoHost: UIView {
    private weak var delegate: RTCVideoViewDelegate?
    private(set) var video: StillVideoView
    private var track: RTCVideoTrack?
    /// The view being replaced, kept on top until the new one draws.
    private var leaving: StillVideoView?
    private var leaveTimer: Timer?

    init(delegate: RTCVideoViewDelegate) {
        self.delegate = delegate
        video = StillVideoView(frame: .zero)
        super.init(frame: .zero)
        backgroundColor = .clear
        setUp(video)
        addSubview(video)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    private func setUp(_ v: StillVideoView) {
        v.videoContentMode = .scaleAspectFit
        v.backgroundColor = .clear
        v.delegate = delegate
        v.host = self
        v.frame = bounds
    }

    func attach(_ track: RTCVideoTrack) {
        if let old = self.track {
            old.remove(video)
            old.remove(video.keeper)
            video.keeper.forget()
            video.dropStill()
        }
        finishLeaving()
        self.track = track
        track.add(video)
        track.add(video.keeper)
    }

    func detach() {
        finishLeaving()
        track?.remove(video)
        track?.remove(video.keeper)
        track = nil
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        video.frame = bounds
        leaving?.frame = bounds
    }

    /// The still over `old` is handing the picture back: give it to a new
    /// Metal view instead of the drawable that may have gone blank.
    func renew(from old: StillVideoView) {
        guard old === video, leaving == nil, let track else {
            old.dropStill()
            return
        }
        let fresh = StillVideoView(frame: bounds)
        setUp(fresh)
        insertSubview(fresh, belowSubview: old)
        old.stopWatching()
        track.add(fresh)
        track.add(fresh.keeper)
        track.remove(old)
        video = fresh
        leaving = old
        Log.view.info("screen video: frames flowing again, a new Metal view draws them")
        // A new view reports its first frame size once it draws; if that
        // never comes, the still goes anyway after a moment.
        leaveTimer = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: false) { [weak self] _ in
            MainActor.assumeIsolated { self?.finishLeaving() }
        }
    }

    /// `v` drew a frame: the view it replaces can go.
    func renewalDrew(_ v: StillVideoView) {
        guard leaving != nil, v === video else { return }
        finishLeaving()
    }

    private func finishLeaving() {
        leaveTimer?.invalidate()
        leaveTimer = nil
        guard let old = leaving else { return }
        leaving = nil
        track?.remove(old)
        track?.remove(old.keeper)
        old.removeFromSuperview()
    }
}

/// An RTCMTLVideoView that draws its last frame again when it is resized.
/// RTCMTLVideoView draws a frame once (it skips one whose timestamp it has
/// drawn), and a resize resets its drawable: a still desktop sends no new
/// frame, so the picture stayed black until something on the computer
/// changed. The keyboard coming up on an iPad moved the stage by a
/// fraction of a point, which resized it by half a point (Discord: Crispin).
final class StillVideoView: RTCMTLVideoView {
    /// Added to the track beside the view: keeps the frame it last got.
    let keeper = LastFrameKeeper()
    weak var host: VideoHost?
    private var drawnSize: CGSize = .zero

    /// A resize resets the drawable: draw the last frame into it again.
    private func relayout() {
        guard bounds.size != drawnSize else { return }
        let first = drawnSize == .zero
        let was = drawnSize
        drawnSize = bounds.size
        guard !first, bounds.width > 0, bounds.height > 0 else {
            Log.view.info("screen video view: \(Self.text(bounds.size)) window=\(window != nil)")
            return
        }
        let age = keeper.age.map { String(format: "%.1fs", $0) } ?? "none"
        let again = keeper.again()
        Log.view.info("screen video view: \(Self.text(was)) → \(Self.text(bounds.size)), last frame \(age) ago, \(again == nil ? "nothing to redraw" : "redrawn")")
        if let again { renderFrame(again) }
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        Log.view.info("screen video view: \(window == nil ? "left the window" : "in a window") \(Self.text(bounds.size)) hidden=\(isHidden) alpha=\(alpha)")
        watch?.invalidate()
        watch = nil
        guard window != nil else { return }
        if still.superview == nil {
            still.contentMode = .scaleAspectFit
            still.isUserInteractionEnabled = false
            still.isHidden = true
            addSubview(still)
            keeper.onFrame = { [weak self] in
                DispatchQueue.main.async { MainActor.assumeIsolated { self?.frameCame() } }
            }
        }
        // The Metal drawable does not keep a picture that no new frame
        // replaces: on a phone it went black a couple of seconds after the
        // computer's screen stopped changing (a still Mac sends nothing),
        // and drawing the last frame into it again did not bring it back;
        // only a resize did (Discord: Been, a headless Mac). Once frames
        // stop, the last one is laid over it as a plain image instead,
        // which follows the frames until they keep coming (frameCame).
        watch = Timer.scheduledTimer(withTimeInterval: 0.5, repeats: true) { [weak self] _ in
            MainActor.assumeIsolated { self?.showStillIfQuiet() }
        }
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        still.frame = bounds
        relayout()
    }

    /// A frame quiet this long is a still screen: lay it over as an image.
    static let quietAfter: CFTimeInterval = 1
    private let still = UIImageView()
    private var watch: Timer?
    private var stillSerial: Int?
    private var making: Int?

    private func showStillIfQuiet() {
        #if DEBUG
        // ALMA_DEV_SCREEN_BLANK_DRAWABLE: the drawable goes blank once
        // frames stop, as it does on a phone (the simulator keeps it).
        if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN_BLANK_DRAWABLE"] == "1",
           let age = keeper.age, age >= Self.quietAfter * 1.5 {
            for v in subviews where v !== still { v.isHidden = true }
        }
        #endif
        guard window != nil, let (frame, serial, age) = keeper.latest(), age >= Self.quietAfter,
              stillSerial != serial, making != serial else { return }
        making = serial
        Self.imageQueue.async { [weak self] in
            let image = Self.image(frame)
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self, self.making == serial else { return }
                    self.making = nil
                    defer {
                        if self.followAgain {
                            self.followAgain = false
                            self.followFrames()
                        }
                    }
                    // A frame came while it was made: that one is drawn.
                    guard let image, self.keeper.latest()?.serial == serial else { return }
                    self.still.image = image
                    self.still.isHidden = false
                    self.stillSerial = serial
                    Log.view.info("screen video: still \(Int(image.size.width))×\(Int(image.size.height)) laid over")
                }
            }
        }
    }

    /// A new frame. While no still is up, the Metal view draws it. Once one
    /// is up, the drawable behind it can be the one that went blank or
    /// stale while frames stopped, and it drew nothing new until a resize:
    /// the picture a tap made never showed until a zoom (Discord: Been). So
    /// the still follows the frames instead, and hands the picture back to
    /// the Metal view only once they keep coming (the screen is moving).
    private func frameCame() {
        let now = CACurrentMediaTime()
        let gap = now - lastFrameAt
        lastFrameAt = now
        guard stillSerial != nil || !still.isHidden else {
            making = nil
            return
        }
        if flowStart == nil || gap > Self.flowGap { flowStart = now }
        if let start = flowStart, now - start >= Self.handBackAfter {
            if let host {
                host.renew(from: self)
            } else {
                Log.view.info("screen video: frames flowing again, the Metal view draws them")
                dropStill()
            }
            return
        }
        followFrames()
    }

    /// Frames this close together are the screen moving...
    static let flowGap: CFTimeInterval = 0.25
    /// ...and moving this long gives the picture back to the Metal view.
    static let handBackAfter: CFTimeInterval = 1.5
    private var lastFrameAt: CFTimeInterval = 0
    private var flowStart: CFTimeInterval?
    private var followAgain = false

    /// The still shows the latest frame, made one at a time (the newest
    /// wins).
    private func followFrames() {
        guard let (frame, serial, _) = keeper.latest(), stillSerial != serial else { return }
        if making != nil {
            followAgain = true
            return
        }
        making = serial
        Self.imageQueue.async { [weak self] in
            let image = Self.image(frame)
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self, self.making == serial else { return }
                    self.making = nil
                    if let image, self.stillSerial != nil || !self.still.isHidden {
                        self.still.image = image
                        self.still.isHidden = false
                        self.stillSerial = serial
                    }
                    if self.followAgain {
                        self.followAgain = false
                        self.followFrames()
                    }
                }
            }
        }
    }

    /// This view is being replaced: it keeps its still up, and stops
    /// following frames.
    func stopWatching() {
        watch?.invalidate()
        watch = nil
        keeper.onFrame = nil
        making = nil
        followAgain = false
    }

    /// The track changed: the old still is no picture of the new one.
    func dropStill() {
        making = nil
        stillSerial = nil
        flowStart = nil
        followAgain = false
        still.isHidden = true
        still.image = nil
    }

    private static let imageQueue = DispatchQueue(label: "alma.screen.still", qos: .userInitiated)
    nonisolated(unsafe) private static let ciContext = CIContext()

    /// The frame as an image the size it is streamed at.
    nonisolated static func image(_ frame: RTCVideoFrame) -> UIImage? {
        guard let cv = frame.buffer as? RTCCVPixelBuffer else { return nil }
        var ci = CIImage(cvPixelBuffer: cv.pixelBuffer)
        let full = ci.extent
        if cv.cropWidth > 0, cv.cropHeight > 0,
           Int(full.width) != Int(cv.cropWidth) || Int(full.height) != Int(cv.cropHeight) {
            // Core Image counts y from the bottom.
            let r = CGRect(x: CGFloat(cv.cropX), y: full.height - CGFloat(cv.cropY) - CGFloat(cv.cropHeight),
                           width: CGFloat(cv.cropWidth), height: CGFloat(cv.cropHeight))
            ci = ci.cropped(to: r)
        }
        guard let cg = ciContext.createCGImage(ci, from: ci.extent) else { return nil }
        let orientation: UIImage.Orientation
        switch frame.rotation {
        case ._90: orientation = .right
        case ._180: orientation = .down
        case ._270: orientation = .left
        default: orientation = .up
        }
        return UIImage(cgImage: cg, scale: 1, orientation: orientation)
    }

    nonisolated static func text(_ s: CGSize) -> String {
        String(format: "%.1f×%.1f", s.width, s.height)
    }

    /// The same picture as a frame not yet drawn.
    nonisolated static func again(_ frame: RTCVideoFrame) -> RTCVideoFrame {
        RTCVideoFrame(buffer: frame.buffer, rotation: frame.rotation, timeStampNs: frame.timeStampNs + 1)
    }
}

/// The track's latest frame, for StillVideoView to draw again.
nonisolated final class LastFrameKeeper: NSObject, RTCVideoRenderer, @unchecked Sendable {
    private let lock = NSLock()
    private var last: RTCVideoFrame?
    private var lastAt: CFTimeInterval = 0
    /// A gap this long between frames is worth a line when they resume
    /// (a still desktop sends none: that alone is no fault).
    static let stall: CFTimeInterval = 5

    func setSize(_ size: CGSize) {}

    /// Called on WebRTC's thread for every frame the track sends.
    var onFrame: (@Sendable () -> Void)? {
        get { lock.lock(); defer { lock.unlock() }; return frameHook }
        set { lock.lock(); frameHook = newValue; lock.unlock() }
    }
    private var frameHook: (@Sendable () -> Void)?
    private var serial = 0

    func renderFrame(_ frame: RTCVideoFrame?) {
        guard let frame else { return }
        let now = CACurrentMediaTime()
        lock.lock()
        let gap = lastAt > 0 ? now - lastAt : 0
        last = frame
        lastAt = now
        serial += 1
        let hook = frameHook
        lock.unlock()
        hook?()
        if gap >= Self.stall {
            Log.view.info("screen video: frames again after \(String(format: "%.1f", gap))s still, \(frame.width)×\(frame.height)")
        }
    }

    /// How long ago the last frame came (nil before the first).
    var age: CFTimeInterval? {
        lock.lock(); defer { lock.unlock() }
        return lastAt > 0 ? CACurrentMediaTime() - lastAt : nil
    }

    func forget() {
        lock.lock()
        last = nil
        lastAt = 0
        lock.unlock()
    }

    /// The last frame the track sent, which one it was, and how long ago.
    func latest() -> (frame: RTCVideoFrame, serial: Int, age: CFTimeInterval)? {
        lock.lock(); defer { lock.unlock() }
        guard let last, lastAt > 0 else { return nil }
        return (last, serial, CACurrentMediaTime() - lastAt)
    }

    /// The last frame, newer than any drawn (nil before the first).
    func again() -> RTCVideoFrame? {
        lock.lock()
        defer { lock.unlock() }
        guard let last else { return nil }
        let again = StillVideoView.again(last)
        self.last = again
        return again
    }
}

// MARK: - Touch surface

/// How far the streamed page is magnified on the phone, and where its
/// top-left corner sits inside the box that shows it (points, never
/// positive: the page always covers the box). Scale 1 with a zero offset
/// is the page as the Mac shows it.
struct PageZoom: Equatable {
    var scale: CGFloat = 1
    var offset: CGSize = .zero
}

/// Turns finger gestures over the streamed page into page-coordinate
/// events, and pinches into a local zoom. A tap clicks where it landed. A
/// one-finger drag scrolls the page under the finger; once the page is
/// zoomed in, it slides the zoomed view first and scrolls the page only
/// when the view has reached an edge. Two fingers pinch to zoom about
/// their midpoint, and moving them together slides the zoomed view the
/// same way (at 1× they scroll the page). UIKit recognizers, because
/// SwiftUI's magnification gesture reports no midpoint while it moves.
///
/// Given a `pointer`, the surface is a trackpad instead (the Mac screen's
/// mouse mode): fingers move that pointer rather than touching the page,
/// and every click, drag and scroll happens where it is.
struct PageTouchSurface: UIViewRepresentable {
    enum Event {
        /// A click: where the finger landed, or at the pointer.
        case tap(CGPoint)
        /// A finger held still, then lifted without moving (the Mac
        /// screen's right-click). Held and then moved, it scrolls.
        case longPress(CGPoint)
        case scroll(at: CGPoint, by: CGVector)
        // Trackpad only:
        /// The pointer moved here.
        case move(CGPoint)
        /// Two fingers tapped: a right-click at the pointer.
        case secondaryTap(CGPoint)
        /// A finger held still long enough: on the trackpad, moving it now
        /// drags; in touch, lifting it now right-clicks.
        case holdArmed
        /// The held finger moved: the button goes down here…
        case press(CGPoint)
        /// …and comes up here as it lifts.
        case release(CGPoint)
        /// Touch: a tap, then the same finger back down and dragging — the
        /// button goes down here as a fresh single click (not the second
        /// of a double), so the drag selects by character…
        case selectStart(CGPoint)
        /// …follows the finger (a `.move`), and lets go with `.release`.
    }

    static let maxScale: CGFloat = 4

    let size: CGSize
    let pageSize: CGSize
    @Binding var zoom: PageZoom
    /// The box the zoomed page shows through, when it is allowed to grow
    /// past the 1× box (the Mac screen fills the room as it is zoomed);
    /// nil keeps it the size of the page at 1×.
    var viewport: CGSize? = nil
    /// How much of the box's bottom is out of sight (under the keyboard):
    /// the view may slide that much further up, to bring it into sight.
    var covered: CGFloat = 0
    /// Report a held finger as `.longPress` (off for the browser, whose
    /// pages have no right-click to speak of).
    var longPress = false
    /// The pointer (page points) when the surface is a trackpad; nil is
    /// touch, fingers acting where they land. Read as gestures need it.
    var pointer: (() -> CGPoint)? = nil
    /// Touch: tap, then drag, holds the left button (the Mac screen's
    /// text selection); off, that drag scrolls like any other.
    var tapDrag = false
    /// A mouse or trackpad on the iPad is the computer's: its pointer
    /// moves the Mac's as it hovers, its buttons press and drag, its wheel
    /// scrolls. Off, a click is a tap and a click-drag a finger's drag.
    var mouse = false
    /// Touch: a flick keeps scrolling after the finger lifts (a web page;
    /// off for the Mac's screen, whose apps scroll with their own).
    var momentum = false
    let onEvent: (Event) -> Void

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> UIView {
        let v = UIView(frame: .zero)
        v.backgroundColor = .clear
        v.isMultipleTouchEnabled = true
        let c = context.coordinator
        let tap = UITapGestureRecognizer(target: c, action: #selector(Coordinator.tap(_:)))
        let pan = UIPanGestureRecognizer(target: c, action: #selector(Coordinator.pan(_:)))
        pan.maximumNumberOfTouches = 1
        let pinch = UIPinchGestureRecognizer(target: c, action: #selector(Coordinator.pinch(_:)))
        let hold = UILongPressGestureRecognizer(target: c, action: #selector(Coordinator.hold(_:)))
        // Trackpad only (enabled in `configure`):
        let twoTap = UITapGestureRecognizer(target: c, action: #selector(Coordinator.twoTap(_:)))
        twoTap.numberOfTouchesRequired = 2
        let twoPan = UIPanGestureRecognizer(target: c, action: #selector(Coordinator.twoPan(_:)))
        twoPan.minimumNumberOfTouches = 2
        twoPan.maximumNumberOfTouches = 2
        for g in [tap, pan, pinch, hold, twoTap, twoPan] {
            g.delegate = c
            g.cancelsTouchesInView = false
            v.addGestureRecognizer(g)
        }
        c.tapRecognizer = tap
        c.holdRecognizer = hold
        c.twoTapRecognizer = twoTap
        c.twoPanRecognizer = twoPan
        c.fingerRecognizers = [tap, pan, hold, twoTap, twoPan]
        // Mouse (enabled in `configure`):
        let button = MouseButtonRecognizer(target: c, action: #selector(Coordinator.mouseButton(_:)))
        let rightButton = MouseButtonRecognizer(target: c, action: #selector(Coordinator.mouseButton(_:)))
        rightButton.secondary = true
        let hover = UIHoverGestureRecognizer(target: c, action: #selector(Coordinator.hover(_:)))
        let wheel = UIPanGestureRecognizer(target: c, action: #selector(Coordinator.wheel(_:)))
        wheel.allowedScrollTypesMask = .all
        wheel.allowedTouchTypes = []
        for g in [button, rightButton, hover, wheel] {
            g.delegate = c
            g.cancelsTouchesInView = false
            v.addGestureRecognizer(g)
        }
        c.mouseRecognizers = [button, rightButton, hover, wheel]
        v.addInteraction(UIPointerInteraction(delegate: c))
        return v
    }

    func updateUIView(_ v: UIView, context: Context) {
        let c = context.coordinator
        c.size = size
        c.viewport = viewport ?? size
        c.covered = covered
        c.pageSize = pageSize
        c.zoom = _zoom
        c.onEvent = onEvent
        c.pointer = pointer
        c.tapDrag = tapDrag
        c.mouse = mouse
        c.momentum = momentum
        c.configure(longPress: longPress)
    }

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var size: CGSize = .zero
        var viewport: CGSize = .zero
        var covered: CGFloat = 0
        var pageSize: CGSize = .zero
        var zoom: Binding<PageZoom> = .constant(PageZoom())
        var onEvent: (Event) -> Void = { _ in }
        var pointer: (() -> CGPoint)?
        var tapDrag = false
        var mouse = false
        var momentum = false
        var fingerRecognizers: [UIGestureRecognizer] = []
        var mouseRecognizers: [UIGestureRecognizer] = []
        /// Where the iPad's own pointer last was over the page.
        private var mouseAt: CGPoint?
        private var trackpad: Bool { pointer != nil }

        weak var tapRecognizer: UITapGestureRecognizer?
        weak var holdRecognizer: UILongPressGestureRecognizer?
        weak var twoTapRecognizer: UITapGestureRecognizer?
        weak var twoPanRecognizer: UIPanGestureRecognizer?

        /// What a two-finger gesture on the trackpad turned out to be: it
        /// either zooms the picture or scrolls the page, never both, so a
        /// scroll does not wobble the zoom and a pinch does not scroll.
        private enum TwoFinger { case undecided, zoom, scroll }
        private var twoFinger = TwoFinger.undecided
        private var twoPanning = false
        private var lastTwoPan: CGPoint = .zero
        /// A two-finger scroll let go mid-flick keeps going and slows (a
        /// trackpad's momentum): the velocity left, page points a second.
        private var glide: CGVector = .zero
        private var glideLink: CADisplayLink?
        /// The pinch's own scale when it was found to be a zoom: the zoom
        /// is measured from there, so it starts without a jump.
        private var pinchBase: CGFloat = 1
        /// The held finger has moved: the button is down on the Mac.
        private var dragging = false

        private var lastPan: CGPoint = .zero
        private var pinching = false
        /// The finger was held still past the long-press time.
        private var holding = false
        /// Touch: where the hold armed, and whether the finger has scrolled
        /// since (then lifting it is the end of a scroll, not a right-click).
        private var holdAt: CGPoint = .zero
        private var holdScrolled = false
        /// Touch: when the last hold ended, so the tap recognizer seeing
        /// the same lift does not click as well.
        private var holdEndedAt: CFTimeInterval = 0
        /// Touch: the last tap — when, where in the box, and the page point
        /// it clicked. A tap close behind it clicks the same point (a
        /// finger lands a few points off each time, and the Mac only
        /// counts a double-click within a few of its own), and a drag
        /// starting there selects.
        private var lastTapAt: CFTimeInterval = 0
        private var lastTapBox: CGPoint = .zero
        private var lastTapPage: CGPoint = .zero
        /// Touch: this finger came down right after a tap, where it landed.
        private var selectArmed = false
        /// Touch: the tap-and-drag is down on the Mac.
        private var selecting = false
        private var pinchStartScale: CGFloat = 1
        /// The page-fraction point (0…1 of the box at 1×) under the pinch
        /// midpoint when it began: it stays under the fingers.
        private var pinchAnchor: CGPoint = .zero
        private var pinchLeftover: CGSize = .zero

        /// Box points per page pixel, the other way round.
        private var pageScale: CGFloat {
            guard size.width > 0, pageSize.width > 0 else { return 1 }
            return pageSize.width / size.width
        }

        /// The page pixel under a box point, through the zoom.
        private func pagePoint(_ p: CGPoint) -> CGPoint {
            let z = zoom.wrappedValue
            let x = (min(max(p.x, 0), viewport.width) - z.offset.width) / z.scale
            let y = (min(max(p.y, 0), viewport.height) - z.offset.height) / z.scale
            return CGPoint(x: min(max(x, 0), size.width) * pageScale, y: min(max(y, 0), size.height) * pageScale)
        }

        /// The page always covers the viewport: its corner never comes
        /// inside the box, and its far edge never leaves it.
        private func clamp(_ offset: CGSize, scale: CGFloat) -> CGSize {
            CGSize(width: min(0, max(viewport.width - size.width * scale, offset.width)),
                   height: min(0, max(viewport.height - covered - size.height * scale, offset.height)))
        }

        /// Slide the zoomed view by `d`; whatever it cannot take (the view
        /// is at an edge, or not zoomed) scrolls the page instead.
        private func slide(by d: CGSize, at p: CGPoint) {
            var z = zoom.wrappedValue
            let wanted = CGSize(width: z.offset.width + d.width, height: z.offset.height + d.height)
            let taken = clamp(wanted, scale: z.scale)
            let left = CGSize(width: wanted.width - taken.width, height: wanted.height - taken.height)
            if taken != z.offset {
                z.offset = taken
                zoom.wrappedValue = z
            }
            if abs(left.width) > 0.01 || abs(left.height) > 0.01 {
                // Dragging the page down means scrolling up; a box point is
                // 1/scale of a page point when zoomed.
                onEvent(.scroll(at: pagePoint(p), by: CGVector(dx: -left.width / z.scale * pageScale, dy: -left.height / z.scale * pageScale)))
            }
        }

        /// Touch keeps the long press of old (browser: none); the trackpad
        /// holds a little sooner, as the start of a drag.
        func configure(longPress: Bool) {
            holdRecognizer?.isEnabled = longPress || trackpad
            holdRecognizer?.minimumPressDuration = trackpad ? 0.35 : 0.45
            holdRecognizer?.allowableMovement = trackpad ? 10 : 8
            twoTapRecognizer?.isEnabled = trackpad
            twoPanRecognizer?.isEnabled = trackpad
            if !trackpad, dragging {
                dragging = false
                holding = false
            }
            if trackpad {
                selectArmed = false
                lastTapAt = 0
            }
            // With a mouse of its own, fingers get the fingers' gestures
            // and the pointer gets the mouse's.
            let fingers: [NSNumber] = mouse
                ? [UITouch.TouchType.direct, .pencil].map { NSNumber(value: $0.rawValue) }
                : [UITouch.TouchType.direct, .pencil, .indirectPointer].map { NSNumber(value: $0.rawValue) }
            for g in fingerRecognizers where g.allowedTouchTypes != fingers { g.allowedTouchTypes = fingers }
            for g in mouseRecognizers { g.isEnabled = mouse }
        }

        // MARK: Mouse

        @objc func mouseButton(_ g: MouseButtonRecognizer) {
            let p = pagePoint(g.location(in: g.view))
            switch g.state {
            case .began:
                mouseAt = p
                if g.secondary { onEvent(.secondaryTap(p)) } else { onEvent(.press(p)) }
            case .changed:
                guard !g.secondary else { return }
                edgeFollow(g.location(in: g.view))
                onEvent(.move(p))
            case .ended, .cancelled, .failed:
                if !g.secondary { onEvent(.release(p)) }
            default: break
            }
        }

        @objc func hover(_ g: UIHoverGestureRecognizer) {
            guard g.state == .began || g.state == .changed else { return }
            let p = pagePoint(g.location(in: g.view))
            mouseAt = p
            onEvent(.move(p))
        }

        private var lastWheel: CGPoint = .zero
        @objc func wheel(_ g: UIPanGestureRecognizer) {
            let t = g.translation(in: g.view)
            switch g.state {
            case .began:
                lastWheel = t
            case .changed:
                let d = CGSize(width: t.x - lastWheel.x, height: t.y - lastWheel.y)
                lastWheel = t
                let s = zoom.wrappedValue.scale
                let at = mouseAt ?? pagePoint(g.location(in: g.view))
                onEvent(.scroll(at: at, by: CGVector(dx: -d.width / s * pageScale, dy: -d.height / s * pageScale)))
            default:
                lastWheel = .zero
            }
        }

        /// Taps this close in time and place are one place to the Mac.
        static let tapAgainTime: CFTimeInterval = 0.45
        static let tapAgainDistance: CGFloat = 28

        /// Any finger down stops the glide, as on a trackpad.
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            if glideLink != nil { stopGlide() }
            if !trackpad, tapDrag, touch.phase == .began, !selecting {
                let at = touch.location(in: g.view)
                selectArmed = CACurrentMediaTime() - lastTapAt < Self.tapAgainTime
                    && hypot(at.x - lastTapBox.x, at.y - lastTapBox.y) < Self.tapAgainDistance
            }
            return true
        }

        @objc func tap(_ g: UITapGestureRecognizer) {
            guard g.state == .ended, !pinching, !holding else { return }
            if pointer == nil, CACurrentMediaTime() - holdEndedAt < 0.3 { return }
            if let pointer {
                guard twoFinger == .undecided else { return }
                onEvent(.tap(pointer()))
                return
            }
            let box = g.location(in: g.view)
            let now = CACurrentMediaTime()
            let again = now - lastTapAt < Self.tapAgainTime
                && hypot(box.x - lastTapBox.x, box.y - lastTapBox.y) < Self.tapAgainDistance
            let p = again ? lastTapPage : pagePoint(box)
            lastTapAt = now
            lastTapBox = again ? lastTapBox : box
            lastTapPage = p
            selectArmed = false
            onEvent(.tap(p))
        }

        @objc func twoTap(_ g: UITapGestureRecognizer) {
            guard g.state == .ended, let pointer, twoFinger == .undecided else { return }
            onEvent(.secondaryTap(pointer()))
        }

        @objc func hold(_ g: UILongPressGestureRecognizer) {
            if let pointer { return trackpadHold(g, pointer: pointer) }
            // People press and hold before they drag, as on a phone: a
            // right-click the moment the hold armed put a context menu up
            // under the scroll that followed (X: HiOrbsen). The hold only
            // arms (a buzz); lifting without moving right-clicks, moving
            // scrolls as any drag does.
            switch g.state {
            case .began:
                // Tapped, then back down to drag: a hold is not a right-click.
                guard !pinching, !selectArmed, !selecting else { return }
                holding = true
                holdScrolled = false
                holdAt = pagePoint(g.location(in: g.view))
                onEvent(.holdArmed)
            case .ended:
                if holding, !holdScrolled, !pinching { onEvent(.longPress(holdAt)) }
                holding = false
                holdEndedAt = CACurrentMediaTime()
            case .cancelled, .failed:
                holding = false
            default:
                break
            }
        }

        @objc func pan(_ g: UIPanGestureRecognizer) {
            if let pointer { return trackpadPan(g, pointer: pointer) }
            let t = g.translation(in: g.view)
            if selecting || (g.state == .began && selectArmed && !pinching && !holding) {
                return touchSelect(g)
            }
            switch g.state {
            case .began:
                lastPan = t
            case .changed:
                // While two fingers are down the pinch owns the movement.
                guard !pinching else { lastPan = t; return }
                let d = CGSize(width: t.x - lastPan.x, height: t.y - lastPan.y)
                lastPan = t
                if holding { holdScrolled = true }
                slide(by: d, at: g.location(in: g.view))
            default:
                // Let go mid-flick, the page keeps going and slows, as a
                // page under a finger does on the phone itself: without it
                // a long page took drag after drag to get anywhere.
                if g.state == .ended, momentum, !pinching, !holding {
                    let v = g.velocity(in: g.view)
                    startTouchGlide(CGVector(dx: v.x, dy: v.y), at: g.location(in: g.view))
                }
                lastPan = .zero
            }
        }

        /// Touch: the finger's velocity left (box points a second) slides
        /// the view and scrolls the page, as the drag itself did.
        private var touchGlideAt: CGPoint?
        private func startTouchGlide(_ v: CGVector, at p: CGPoint) {
            stopGlide()
            guard hypot(v.dx, v.dy) > 250 else { return }
            glide = v
            touchGlideAt = p
            let link = CADisplayLink(target: self, selector: #selector(glideStep))
            link.add(to: .main, forMode: .common)
            glideLink = link
        }

        /// Tap, then drag: the left button held from the tapped point to the
        /// finger, as a mouse selects text or drags a file. Zoomed in, the
        /// view follows the finger near its edges.
        private func touchSelect(_ g: UIPanGestureRecognizer) {
            let box = g.location(in: g.view)
            switch g.state {
            case .began:
                selecting = true
                selectArmed = false
                lastTapAt = 0
                Haptics.selection()
                onEvent(.selectStart(lastTapPage))
                onEvent(.move(pagePoint(box)))
            case .changed:
                guard !pinching else { return }
                edgeFollow(box)
                onEvent(.move(pagePoint(box)))
            default:
                selecting = false
                onEvent(.release(pagePoint(box)))
            }
        }

        /// Zoomed in, a finger within a margin of the box's edge slides
        /// the view that way, a little each step.
        private func edgeFollow(_ box: CGPoint) {
            var z = zoom.wrappedValue
            guard z.scale > 1 else { return }
            let seen = max(viewport.height - covered, 1)
            let m: CGFloat = 36, step: CGFloat = 8
            var o = z.offset
            if box.x < m { o.width += step } else if box.x > viewport.width - m { o.width -= step }
            if box.y < m { o.height += step } else if box.y > seen - m { o.height -= step }
            o = clamp(o, scale: z.scale)
            guard o != z.offset else { return }
            z.offset = o
            zoom.wrappedValue = z
        }

        @objc func pinch(_ g: UIPinchGestureRecognizer) {
            if let pointer { return trackpadPinch(g, pointer: pointer) }
            let mid = g.location(in: g.view)
            switch g.state {
            case .began:
                pinching = true
                let z = zoom.wrappedValue
                pinchStartScale = z.scale
                pinchAnchor = CGPoint(x: (mid.x - z.offset.width) / z.scale, y: (mid.y - z.offset.height) / z.scale)
                pinchLeftover = .zero
            case .changed:
                let scale = min(max(pinchStartScale * g.scale, 1), PageTouchSurface.maxScale)
                // Keep the anchor under the midpoint: offset = mid − anchor·scale.
                let wanted = CGSize(width: mid.x - pinchAnchor.x * scale, height: mid.y - pinchAnchor.y * scale)
                let taken = clamp(wanted, scale: scale)
                zoom.wrappedValue = PageZoom(scale: scale, offset: taken)
                // Movement the view could not take (at 1×, all of it)
                // scrolls the page, as a growing leftover measured since
                // the pinch began.
                let left = CGSize(width: wanted.width - taken.width, height: wanted.height - taken.height)
                let d = CGSize(width: left.width - pinchLeftover.width, height: left.height - pinchLeftover.height)
                pinchLeftover = left
                if abs(d.width) > 0.01 || abs(d.height) > 0.01 {
                    onEvent(.scroll(at: pagePoint(mid), by: CGVector(dx: -d.width / scale * pageScale, dy: -d.height / scale * pageScale)))
                }
            default:
                pinching = false
                var z = zoom.wrappedValue
                if z.scale < 1.03 {
                    z = PageZoom()
                    zoom.wrappedValue = z
                }
                if z.scale > 1 { Haptics.selection() }
            }
        }

        // MARK: Trackpad

        /// Finger speed (points/s) to pointer gain: precise when slow, far
        /// on a flick, easing between rather than stepping.
        static func gain(speed: CGFloat) -> CGFloat {
            let t = min(max((speed - 300) / 900, 0), 1)
            return 1 + 1.5 * t * t * (3 - 2 * t)
        }

        /// One finger slides the pointer by its own movement, not to where
        /// it is: 1:1 with the picture at 1×, finer when zoomed in.
        private func trackpadPan(_ g: UIPanGestureRecognizer, pointer: () -> CGPoint) {
            let t = g.translation(in: g.view)
            switch g.state {
            case .began, .changed:
                // A second finger down (pinch or scroll): it owns the movement.
                guard !pinching, !twoPanning else { lastPan = t; return }
                let d = CGPoint(x: t.x - lastPan.x, y: t.y - lastPan.y)
                lastPan = t
                if holding, !dragging {
                    dragging = true
                    onEvent(.press(pointer()))
                }
                let v = g.velocity(in: g.view)
                let k = Self.gain(speed: hypot(v.x, v.y)) * pageScale / zoom.wrappedValue.scale
                let c = pointer()
                onEvent(.move(CGPoint(x: c.x + d.x * k, y: c.y + d.y * k)))
                reveal(pointer())
            default:
                lastPan = .zero
            }
        }

        /// Held still, then moved: a drag (the button goes down on the first
        /// movement, up on lifting). Lifted without moving: a click.
        private func trackpadHold(_ g: UILongPressGestureRecognizer, pointer: () -> CGPoint) {
            switch g.state {
            case .began:
                guard !pinching, !twoPanning else { return }
                holding = true
                dragging = false
                onEvent(.holdArmed)
            case .ended:
                guard holding else { return }
                onEvent(dragging ? .release(pointer()) : .tap(pointer()))
                holding = false
                dragging = false
            case .cancelled, .failed:
                if dragging { onEvent(.release(pointer())) }
                holding = false
                dragging = false
            default:
                break
            }
        }

        /// Two fingers sliding together scroll at the pointer, the content
        /// following them as it does in touch mode.
        @objc func twoPan(_ g: UIPanGestureRecognizer) {
            guard let pointer else { return }
            let t = g.translation(in: g.view)
            switch g.state {
            case .began:
                stopGlide()
                twoPanning = true
                lastTwoPan = t
            case .changed:
                if twoFinger == .undecided, hypot(t.x, t.y) > 10 { twoFinger = .scroll }
                guard twoFinger == .scroll else { lastTwoPan = t; return }
                let d = CGPoint(x: t.x - lastTwoPan.x, y: t.y - lastTwoPan.y)
                lastTwoPan = t
                let k = pageScale / zoom.wrappedValue.scale
                onEvent(.scroll(at: pointer(), by: CGVector(dx: -d.x * k, dy: -d.y * k)))
            default:
                if g.state == .ended, twoFinger == .scroll, !pinching {
                    let v = g.velocity(in: g.view)
                    let k = pageScale / zoom.wrappedValue.scale
                    startGlide(CGVector(dx: -v.x * k, dy: -v.y * k))
                }
                twoPanning = false
                lastTwoPan = .zero
                if !pinching { twoFinger = .undecided }
            }
        }

        private func startGlide(_ v: CGVector) {
            stopGlide()
            guard hypot(v.dx, v.dy) > 300 else { return }
            glide = v
            let link = CADisplayLink(target: self, selector: #selector(glideStep))
            link.add(to: .main, forMode: .common)
            glideLink = link
        }

        func stopGlide() {
            glideLink?.invalidate()
            glideLink = nil
            glide = .zero
            touchGlideAt = nil
        }

        /// 0.93 a sixtieth of a second, whatever the display's rate (a
        /// finger's flick a little longer, 0.95, as UIScrollView's).
        @objc private func glideStep(_ link: CADisplayLink) {
            let dt = max(link.targetTimestamp - link.timestamp, 1.0 / 120)
            if let at = touchGlideAt {
                let decay = pow(0.95, dt * 60)
                glide = CGVector(dx: glide.dx * decay, dy: glide.dy * decay)
                guard hypot(glide.dx, glide.dy) > 20 else { return stopGlide() }
                return slide(by: CGSize(width: glide.dx * dt, height: glide.dy * dt), at: at)
            }
            guard let pointer else { return stopGlide() }
            let decay = pow(0.93, dt * 60)
            glide = CGVector(dx: glide.dx * decay, dy: glide.dy * decay)
            guard hypot(glide.dx, glide.dy) > 30 else { return stopGlide() }
            onEvent(.scroll(at: pointer(), by: CGVector(dx: glide.dx * dt, dy: glide.dy * dt)))
        }

        /// The pinch zooms about its midpoint as in touch mode, but never
        /// scrolls; afterwards the view moves to keep the pointer in sight.
        private func trackpadPinch(_ g: UIPinchGestureRecognizer, pointer: () -> CGPoint) {
            let mid = g.location(in: g.view)
            switch g.state {
            case .began:
                pinching = true
            case .changed:
                if twoFinger == .undecided, abs(g.scale - 1) > 0.08 {
                    twoFinger = .zoom
                    let z = zoom.wrappedValue
                    pinchStartScale = z.scale
                    pinchBase = g.scale
                    pinchAnchor = CGPoint(x: (mid.x - z.offset.width) / z.scale, y: (mid.y - z.offset.height) / z.scale)
                }
                guard twoFinger == .zoom else { return }
                let scale = min(max(pinchStartScale * g.scale / pinchBase, 1), PageTouchSurface.maxScale)
                let wanted = CGSize(width: mid.x - pinchAnchor.x * scale, height: mid.y - pinchAnchor.y * scale)
                zoom.wrappedValue = PageZoom(scale: scale, offset: clamp(wanted, scale: scale))
            default:
                pinching = false
                if !twoPanning { twoFinger = .undecided }
                if zoom.wrappedValue.scale < 1.03 {
                    zoom.wrappedValue = PageZoom()
                } else if zoom.wrappedValue.scale > 1 {
                    Haptics.selection()
                }
                reveal(pointer())
            }
        }

        /// Zoomed in, slide the view so the pointer stays a margin inside it.
        private func reveal(_ p: CGPoint) {
            var z = zoom.wrappedValue
            guard z.scale > 1, pageScale > 0 else { return }
            let box = CGPoint(x: p.x / pageScale * z.scale + z.offset.width, y: p.y / pageScale * z.scale + z.offset.height)
            let seen = max(viewport.height - covered, 1)
            let mx = min(48, viewport.width / 5), my = min(48, seen / 5)
            var o = z.offset
            if box.x < mx { o.width += mx - box.x } else if box.x > viewport.width - mx { o.width -= box.x - (viewport.width - mx) }
            if box.y < my { o.height += my - box.y } else if box.y > seen - my { o.height -= box.y - (seen - my) }
            o = clamp(o, scale: z.scale)
            guard o != z.offset else { return }
            z.offset = o
            zoom.wrappedValue = z
        }

        /// On the trackpad a tap that outlasted the hold is the hold's
        /// lift (a click it reports itself), not a second click.
        func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard trackpad, g === tapRecognizer, let hold = holdRecognizer, hold.isEnabled else { return true }
            return hold.state == .possible || hold.state == .failed
        }

        /// Our own tap, pan and pinch run together. Anything above that
        /// wants these touches, the sheet's drag-to-dismiss above all,
        /// must wait for ours to fail: otherwise a finger scrolling the
        /// page dragged the whole sheet up and down along with it.
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { other.view === g.view }
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool { other.view !== g.view }
    }
}

extension PageTouchSurface.Coordinator: UIPointerInteractionDelegate {
    /// Over the computer's screen the Mac's own pointer is the one in the
    /// picture; the iPad's is hidden so there is one, not two.
    func pointerInteraction(_ interaction: UIPointerInteraction, styleFor region: UIPointerRegion) -> UIPointerStyle? {
        mouse ? .hidden() : nil
    }
}

/// A mouse button held on the page (the primary one, or `secondary`):
/// began on the press, changed as the pointer drags, ended on the
/// release. Only a pointer's touches; fingers go to the finger gestures.
final class MouseButtonRecognizer: UIGestureRecognizer {
    var secondary = false
    private var touch: UITouch?

    override init(target: Any?, action: Selector?) {
        super.init(target: target, action: action)
        allowedTouchTypes = [NSNumber(value: UITouch.TouchType.indirectPointer.rawValue)]
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
        let mask = event.buttonMask
        let mine = secondary ? mask.contains(.secondary) : (mask.isEmpty || mask.contains(.primary))
        guard touch == nil, mine, let t = touches.first else {
            touches.forEach { ignore($0, for: event) }
            return
        }
        touch = t
        state = .began
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent) {
        guard let touch, touches.contains(touch) else { return }
        state = .changed
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) {
        guard let touch, touches.contains(touch) else { return }
        state = .ended
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent) {
        guard let touch, touches.contains(touch) else { return }
        state = .cancelled
    }

    override func reset() {
        super.reset()
        touch = nil
    }
}
