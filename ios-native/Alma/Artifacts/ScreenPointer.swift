// Mouse mode for the Mac screen: the phone as a trackpad. A fingertip
// covers a dozen of a shrunk desktop's buttons, so instead of clicking
// where it lands it moves a pointer drawn over the picture, and taps click
// wherever that pointer is (see PageTouchSurface's trackpad).

import SwiftUI

/// The pointer: a macOS arrow, its tip on the spot the next click hits.
/// It reads the model's position itself, so a moving pointer redraws only
/// this, not the stage and its video.
struct ScreenCursor: View {
    let live: ScreenLiveModel
    /// The picture at 1× and how it is zoomed, as the stage lays it out.
    let fit: CGSize
    let zoom: PageZoom

    var body: some View {
        let size = live.displaySize
        let k = size.width > 0 ? fit.width / size.width * zoom.scale : 0
        // A steady size on the phone, not the Mac's: it would be a speck at
        // 1× and a slab at 4×. It grows only a little as the picture does.
        let height = 18 + 4 * (zoom.scale - 1) / (PageTouchSurface.maxScale - 1)
        let x = live.cursor.x * k + zoom.offset.width, y = live.cursor.y * k + zoom.offset.height
        Group {
            if let shape = live.cursorShape {
                // The Mac's own cursor, its 17pt arrow as tall as the drawn one.
                let s = height / 17.3
                Image(uiImage: shape.image)
                    .resizable()
                    .interpolation(.high)
                    .frame(width: shape.size.width * s, height: shape.size.height * s)
                    .offset(x: x - shape.hotSpot.x * s, y: y - shape.hotSpot.y * s)
                    .accessibilityIdentifier("screen.cursorShape")
            } else {
                ArrowCursor(height: height)
                    .offset(x: x, y: y)
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(!Self.exposed)
    }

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
        ("arrow.up.and.down", "Scroll", "Slide two fingers"),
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
