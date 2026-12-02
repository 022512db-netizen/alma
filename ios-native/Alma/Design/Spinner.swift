import SwiftUI

/// The system's spoked activity indicator, drawn by SwiftUI. A chat row is a
/// layer effect while a sent message's ripple passes (SendRipple.swift), and
/// a layer effect can't draw a UIKit view: a ProgressView in a row showed as
/// a yellow "no entry" sign (the user: "这个好诡异啊，这到底是什么东西？").
/// This one ripples with the row's text.
struct Spinner: View {
    enum Size { case mini, small }

    var size: Size = .mini
    var tint: Color? = nil

    /// One turn; a quick one makes waiting feel shorter.
    static let period = 0.8
    private static let spokes = 8

    var body: some View {
        let side: CGFloat = size == .mini ? 13 : 17
        TimelineView(.periodic(from: .now, by: Self.period / Double(Self.spokes))) { context in
            let head = Int(context.date.timeIntervalSinceReferenceDate / Self.period * Double(Self.spokes)) % Self.spokes
            // One drawing the size of its frame. Eight capsules, each offset
            // and then rotated, lost their right-hand spokes when the spinner
            // stood at a row's trailing edge (a running tool call): SwiftUI
            // took them to lie outside the transcript and skipped them (the
            // user: "裁边了").
            Canvas { gc, size in
                let shading = GraphicsContext.Shading.style(tint.map(AnyShapeStyle.init) ?? AnyShapeStyle(.secondary))
                let w = side * 0.1, h = side * 0.29
                let spoke = Path(roundedRect: CGRect(x: -w / 2, y: -side * 0.355 - h / 2, width: w, height: h), cornerRadius: w / 2)
                for i in 0..<Self.spokes {
                    var c = gc
                    c.translateBy(x: size.width / 2, y: size.height / 2)
                    c.rotate(by: .degrees(Double(i) * 360 / Double(Self.spokes)))
                    c.opacity = max(0.25, 1 - Double((head - i + Self.spokes) % Self.spokes) * 0.12)
                    c.fill(spoke, with: shading)
                }
            }
            .frame(width: side, height: side)
        }
        .accessibilityElement()
        .accessibilityLabel(Text("Loading…"))
        .accessibilityAddTraits(.updatesFrequently)
    }
}
