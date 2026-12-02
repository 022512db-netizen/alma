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
            ZStack {
                ForEach(0..<Self.spokes, id: \.self) { i in
                    Capsule()
                        .fill(tint.map(AnyShapeStyle.init) ?? AnyShapeStyle(.secondary))
                        .frame(width: side * 0.1, height: side * 0.29)
                        .offset(y: -side * 0.355)
                        .rotationEffect(.degrees(Double(i) * 360 / Double(Self.spokes)))
                        .opacity(max(0.25, 1 - Double((head - i + Self.spokes) % Self.spokes) * 0.12))
                }
            }
            .frame(width: side, height: side)
        }
        .accessibilityElement()
        .accessibilityLabel(Text("Loading…"))
        .accessibilityAddTraits(.updatesFrequently)
    }
}
