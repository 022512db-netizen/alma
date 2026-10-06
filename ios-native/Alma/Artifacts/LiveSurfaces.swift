// The pieces a live Mac picture on the phone is made of, shared by the
// Browser tab (one page) and the Screen tab (the whole desktop): a Metal
// surface for the WebRTC track, and a touch surface that turns fingers
// into taps, scrolls and a local pinch zoom.

import SwiftUI
import UIKit
import WebRTC

// MARK: - Video surface

/// A Metal-backed renderer for the Mac's video track. Reports the first
/// drawn frame so the JPEG underneath can be dropped without a black flash.
struct RTCVideoSurface: UIViewRepresentable {
    let track: RTCVideoTrack
    let onFirstFrame: () -> Void

    func makeCoordinator() -> Coordinator { Coordinator(onFirstFrame: onFirstFrame) }

    func makeUIView(context: Context) -> RTCMTLVideoView {
        let v = RTCMTLVideoView(frame: .zero)
        v.videoContentMode = .scaleAspectFit
        v.backgroundColor = .clear
        v.delegate = context.coordinator
        track.add(v)
        context.coordinator.track = track
        return v
    }

    func updateUIView(_ v: RTCMTLVideoView, context: Context) {
        guard context.coordinator.track !== track else { return }
        context.coordinator.track?.remove(v)
        track.add(v)
        context.coordinator.track = track
        context.coordinator.reported = false
    }

    static func dismantleUIView(_ v: RTCMTLVideoView, coordinator: Coordinator) {
        coordinator.track?.remove(v)
        coordinator.track = nil
    }

    @MainActor final class Coordinator: NSObject, RTCVideoViewDelegate {
        var track: RTCVideoTrack?
        var reported = false
        let onFirstFrame: () -> Void

        init(onFirstFrame: @escaping () -> Void) { self.onFirstFrame = onFirstFrame }

        nonisolated func videoView(_ videoView: RTCVideoRenderer, didChangeVideoSize size: CGSize) {
            guard size.width > 0, size.height > 0 else { return }
            Task { @MainActor [weak self] in
                guard let self, !self.reported else { return }
                self.reported = true
                NSLog("[BrowserLive] video first frame %.0fx%.0f", size.width, size.height)
                self.onFirstFrame()
            }
        }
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
struct PageTouchSurface: UIViewRepresentable {
    enum Event {
        case tap(CGPoint)
        /// A finger held still (the Mac screen's right-click).
        case longPress(CGPoint)
        case scroll(at: CGPoint, by: CGVector)
    }

    static let maxScale: CGFloat = 4

    let size: CGSize
    let pageSize: CGSize
    @Binding var zoom: PageZoom
    /// The box the zoomed page shows through, when it is allowed to grow
    /// past the 1× box (the Mac screen fills the room as it is zoomed);
    /// nil keeps it the size of the page at 1×.
    var viewport: CGSize? = nil
    /// Report a held finger as `.longPress` (off for the browser, whose
    /// pages have no right-click to speak of).
    var longPress = false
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
        var all: [UIGestureRecognizer] = [tap, pan, pinch]
        if longPress {
            let hold = UILongPressGestureRecognizer(target: c, action: #selector(Coordinator.hold(_:)))
            hold.minimumPressDuration = 0.45
            hold.allowableMovement = 8
            all.append(hold)
        }
        for g in all {
            g.delegate = c
            g.cancelsTouchesInView = false
            v.addGestureRecognizer(g)
        }
        return v
    }

    func updateUIView(_ v: UIView, context: Context) {
        let c = context.coordinator
        c.size = size
        c.viewport = viewport ?? size
        c.pageSize = pageSize
        c.zoom = _zoom
        c.onEvent = onEvent
    }

    @MainActor final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var size: CGSize = .zero
        var viewport: CGSize = .zero
        var pageSize: CGSize = .zero
        var zoom: Binding<PageZoom> = .constant(PageZoom())
        var onEvent: (Event) -> Void = { _ in }

        private var lastPan: CGPoint = .zero
        private var pinching = false
        /// A long press fired: the pan that follows is the finger lifting, not a scroll.
        private var holding = false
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
                   height: min(0, max(viewport.height - size.height * scale, offset.height)))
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

        @objc func tap(_ g: UITapGestureRecognizer) {
            guard g.state == .ended, !pinching, !holding else { return }
            onEvent(.tap(pagePoint(g.location(in: g.view))))
        }

        @objc func hold(_ g: UILongPressGestureRecognizer) {
            switch g.state {
            case .began:
                guard !pinching else { return }
                holding = true
                onEvent(.longPress(pagePoint(g.location(in: g.view))))
            case .ended, .cancelled, .failed:
                holding = false
            default:
                break
            }
        }

        @objc func pan(_ g: UIPanGestureRecognizer) {
            let t = g.translation(in: g.view)
            switch g.state {
            case .began:
                lastPan = t
            case .changed:
                // While two fingers are down the pinch owns the movement;
                // after a long press the finger is only lifting off.
                guard !pinching, !holding else { lastPan = t; return }
                let d = CGSize(width: t.x - lastPan.x, height: t.y - lastPan.y)
                lastPan = t
                slide(by: d, at: g.location(in: g.view))
            default:
                lastPan = .zero
            }
        }

        @objc func pinch(_ g: UIPinchGestureRecognizer) {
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

        /// Our own tap, pan and pinch run together. Anything above that
        /// wants these touches, the sheet's drag-to-dismiss above all,
        /// must wait for ours to fail: otherwise a finger scrolling the
        /// page dragged the whole sheet up and down along with it.
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldRecognizeSimultaneouslyWith other: UIGestureRecognizer) -> Bool { other.view === g.view }
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool { other.view !== g.view }
    }
}
