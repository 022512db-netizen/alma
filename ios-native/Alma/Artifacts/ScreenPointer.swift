// Mouse mode for the Mac screen: the phone as a trackpad. A fingertip
// covers a dozen of a shrunk desktop's buttons, so instead of clicking
// where it lands it moves a pointer drawn over the picture, and taps click
// wherever that pointer is (see PageTouchSurface's trackpad).

import SwiftUI

/// The pointer: a macOS arrow, its tip on the spot the next click hits.
/// It reads the model's position itself, so a moving pointer redraws only
/// this, not the stage and its video.
///
/// It is the only pointer on the picture: while the phone draws it, the
/// Mac leaves its own out of the video (showsCursor), so the two never
/// trail each other. It is drawn as big as the Mac draws its cursor, in the
/// picture's scale, so it grows and shrinks with the zoom like the picture.
struct ScreenCursor: View {
    let live: ScreenLiveModel
    /// The picture at 1× and how it is zoomed, as the stage lays it out.
    let fit: CGSize
    let zoom: PageZoom

    var body: some View {
        let size = live.displaySize
        let k = size.width > 0 ? fit.width / size.width * zoom.scale : 0
        let x = live.cursor.x * k + zoom.offset.width, y = live.cursor.y * k + zoom.offset.height
        Group {
            if let shape = live.cursorShape {
                // The Mac's own cursor at the Mac's size, in the picture's scale.
                let s = Self.size(k: k, zoom: zoom.scale, scale: shape.scale, height: shape.size.height)
                Image(uiImage: shape.image)
                    .resizable()
                    .interpolation(.high)
                    .frame(width: shape.size.width * s, height: shape.size.height * s)
                    .offset(x: x - shape.hotSpot.x * s, y: y - shape.hotSpot.y * s)
                    .accessibilityIdentifier("screen.cursorShape")
            } else {
                // Before the Mac says, its standard arrow.
                ArrowCursor(height: ArrowShape.height * Self.size(k: k, zoom: zoom.scale, scale: 1, height: ArrowShape.height))
                    .offset(x: x, y: y)
                    .accessibilityIdentifier("screen.cursorArrow")
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(!Self.exposed)
    }

    /// Phone points per Mac point of the cursor: the picture's (`k`, its
    /// fit times the zoom) times Accessibility's pointer size on the Mac.
    ///
    /// A whole Mac shrunk onto a phone would leave its cursor a few points
    /// tall, too small to find, so at 1× it is never shorter than
    /// `minHeight`; zoomed, it grows with the picture from there.
    static func size(k: CGFloat, zoom: CGFloat, scale: CGFloat, height: CGFloat) -> CGFloat {
        let z = max(zoom, 1)
        let fit = max(k, 0) / z * max(scale, 1)
        let floor = height > 0 ? minHeight / height : 0
        return max(fit, floor) * z
    }

    /// The pointer's least height on the picture at 1×, in phone points.
    static let minHeight: CGFloat = 18

    /// UI tests find the drawn pointer (ALMA_DEV_SCREEN_CURSOR_SHAPE).
    #if DEBUG
    private static let exposed = ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN_CURSOR_SHAPE"] == "1"
    #else
    private static let exposed = false
    #endif
}

/// The Mac's cursor as it is now, sent whenever it changes: the image at
/// 2×, with its size and hotspot in the Mac's points.
struct ScreenCursorShape {
    let id: String
    let image: UIImage
    let size: CGSize
    let hotSpot: CGPoint
    /// Accessibility's pointer size: the Mac draws it this many times its
    /// points (1 from a Mac that does not say).
    let scale: CGFloat

    init?(_ json: JSONValue) {
        guard let id = json["id"]?.string,
              let b64 = json["png"]?.string, let data = Data(base64Encoded: b64),
              let image = UIImage(data: data, scale: 2),
              let w = json["width"]?.double, let h = json["height"]?.double, w > 0, h > 0
        else { return nil }
        self.id = id
        self.image = image
        size = CGSize(width: w, height: h)
        hotSpot = CGPoint(x: json["hot_x"]?.double ?? 0, y: json["hot_y"]?.double ?? 0)
        scale = max(1, json["scale"]?.double ?? 1)
    }
}

/// Black with a white rim and a soft shadow, as the Mac draws it: it reads
/// on light and dark windows alike. The frame's origin is the hotspot.
private struct ArrowCursor: View {
    let height: CGFloat

    var body: some View {
        let shape = ArrowShape()
        ZStack(alignment: .topLeading) {
            shape.stroke(Color.white, style: StrokeStyle(lineWidth: 2.4, lineJoin: .round))
            shape.fill(Color.black)
        }
        .frame(width: height * ArrowShape.aspect, height: height, alignment: .topLeading)
        .shadow(color: .black.opacity(0.35), radius: 1.6, x: 0, y: 1)
    }
}

/// The arrow's outline, tip at the top-left corner.
private struct ArrowShape: Shape {
    /// Width over height.
    static let aspect: CGFloat = 10.8 / 17.3
    /// The Mac's arrow is this many points tall.
    static let height: CGFloat = 17.3

    func path(in rect: CGRect) -> Path {
        let s = rect.height / 17.3
        let points: [(CGFloat, CGFloat)] = [
            (0, 0), (0, 15.4), (3.7, 12.0), (6.0, 17.3), (8.3, 16.3), (6.0, 11.1), (10.8, 11.1),
        ]
        var p = Path()
        p.move(to: CGPoint(x: rect.minX, y: rect.minY))
        for (x, y) in points.dropFirst() {
            p.addLine(to: CGPoint(x: rect.minX + x * s, y: rect.minY + y * s))
        }
        p.closeSubpath()
        return p
    }
}

/// Mouse mode's scroll strip: a rail along the picture's right edge that
/// one finger slides on to scroll at the pointer, as a laptop trackpad's
/// edge does. Two fingers anywhere still scroll; the strip is there to be
/// seen, and for a hand that holds the phone with the other.
struct ScreenScrollStrip: View {
    let live: ScreenLiveModel
    /// Mac points per point of finger travel at the picture's scale.
    let k: CGFloat
    @State private var last: CGFloat?
    @State private var active = false

    static let width: CGFloat = 30
    /// A short rail covers a long page: each point of travel goes this far.
    static let gain: CGFloat = 2.5

    var body: some View {
        Capsule()
            .fill(Color.white.opacity(active ? 0.7 : 0.35))
            .frame(width: 4)
            .padding(.vertical, 14)
            .frame(width: 14)
            .background(Capsule().fill(Color.black.opacity(active ? 0.4 : 0.22)))
            .padding(.vertical, 12)
            .frame(width: Self.width)
            .frame(maxHeight: .infinity)
            .contentShape(Rectangle())
            .gesture(
                DragGesture(minimumDistance: 0)
                    .onChanged { v in
                        if !active {
                            active = true
                            Haptics.selection()
                        }
                        let y = v.location.y
                        if let last, y != last {
                            live.scroll(at: live.cursor, by: CGVector(dx: 0, dy: -(y - last) * k * Self.gain))
                        }
                        last = y
                    }
                    .onEnded { _ in
                        last = nil
                        active = false
                    }
            )
            .animation(.timingCurve(0.25, 0.1, 0.25, 1, duration: 0.15), value: active)
            .accessibilityElement()
            .accessibilityLabel("Scroll")
            .accessibilityAdjustableAction { direction in
                // A notch of a wheel, as the content moving under the fingers.
                let notch: CGFloat = 120
                switch direction {
                case .increment: live.scroll(at: live.cursor, by: CGVector(dx: 0, dy: notch))
                case .decrement: live.scroll(at: live.cursor, by: CGVector(dx: 0, dy: -notch))
                @unknown default: break
                }
            }
            .accessibilityIdentifier("screen.scrollStrip")
    }
}

/// Touch or mouse: shows the mode in use, lit while it is the mouse.
struct ScreenMouseModeButton: View {
    let live: ScreenLiveModel
    /// On the full-screen page's floating chrome rather than the status line.
    var floating = false

    var body: some View {
        Button {
            Haptics.selection()
            withAnimation(Motion.snappy) { live.mouseMode.toggle() }
        } label: {
            Image(systemName: live.mouseMode ? "cursorarrow" : "hand.point.up.left")
                .font(.footnote.weight(floating ? .semibold : .medium))
                .foregroundStyle(live.mouseMode ? Theme.accent : Theme.Text.primary)
                .frame(width: floating ? 30 : 28, height: floating ? 30 : 28)
                .contentShape(Rectangle())
                .contentTransition(.symbolEffect(.replace))
        }
        .buttonStyle(.plain)
        .floatingChrome(Circle(), when: floating)
        .accessibilityLabel("Mouse mode")
        .accessibilityValue(live.mouseMode ? "On" : "Off")
        .accessibilityHint("Move a pointer with your finger, like a trackpad, instead of tapping where you touch")
    }
}

/// The gestures, once, the first time mouse mode comes on.
struct ScreenMouseHint: View {
    let live: ScreenLiveModel

    private static let rows: [(symbol: String, action: LocalizedStringKey, gesture: LocalizedStringKey)] = [
        ("cursorarrow.motionlines", "Move", "Slide one finger"),
        ("cursorarrow.click", "Click", "Tap"),
        ("contextualmenu.and.cursorarrow", "Right-click", "Tap with two fingers"),
        ("hand.draw", "Drag", "Hold, then slide"),
        ("arrow.up.and.down", "Scroll", "Slide two fingers, or along the right edge"),
        ("plus.magnifyingglass", "Zoom", "Pinch"),
    ]

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: "cursorarrow")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Theme.accent)
                    .frame(width: 20, height: 20)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Mouse mode")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(Theme.Text.primary)
                    Text("The screen is a trackpad: taps click at the pointer.")
                        .font(.footnote)
                        .foregroundStyle(Theme.Text.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
                Button {
                    Haptics.selection()
                    live.dismissMouseHint()
                } label: {
                    Image(systemName: "xmark")
                        .font(.caption.weight(.bold))
                        .foregroundStyle(Theme.Text.secondary)
                        .frame(width: 24, height: 24)
                        .background(Theme.Surface.composer, in: Circle())
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Dismiss")
            }
            Grid(alignment: .leading, horizontalSpacing: 10, verticalSpacing: 7) {
                ForEach(Self.rows, id: \.symbol) { row in
                    GridRow {
                        Image(systemName: row.symbol)
                            .font(.footnote.weight(.medium))
                            .foregroundStyle(Theme.Text.secondary)
                            .frame(width: 20)
                        Text(row.action)
                            .font(.footnote.weight(.medium))
                            .foregroundStyle(Theme.Text.primary)
                        Text(row.gesture)
                            .font(.footnote)
                            .foregroundStyle(Theme.Text.secondary)
                    }
                }
            }
        }
        .padding(16)
        // Nearly opaque: clear glass over a desktop split light and dark
        // reads as two cards.
        .floatingChrome(RoundedRectangle(cornerRadius: 18, style: .continuous),
                        tint: Theme.Surface.background.opacity(0.88), interactive: false)
        .frame(maxWidth: 440)
        .padding(.horizontal, Theme.Spacing.gutter)
        .padding(.bottom, 12)
        .accessibilityElement(children: .contain)
    }
}
