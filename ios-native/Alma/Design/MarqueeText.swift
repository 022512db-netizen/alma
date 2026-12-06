import SwiftUI

/// One line of text that, when it doesn't fit, runs from right to left
/// round and round, a pause at the start of each lap (Discord: Alex).
/// Constant motion: linear. With Reduce Motion it stays still and ends in
/// an ellipsis.
struct MarqueeText: View {
    let text: String
    let font: Font
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var textWidth: CGFloat = 0
    @State private var boxWidth: CGFloat = 0

    /// Between the end of the text and its next lap.
    static let gap: CGFloat = 36
    /// Points a second: slow enough to read.
    static let speed: CGFloat = 32
    static let pause: Double = 1.6

    private var runs: Bool { !reduceMotion && boxWidth > 0 && textWidth > boxWidth + 0.5 }

    var body: some View {
        // Sized as the plain line: as wide as the text, or the room there is.
        Text(text)
            .font(font)
            .lineLimit(1)
            .opacity(runs ? 0 : 1)
            .overlay(alignment: .leading) {
                if runs {
                    MarqueeRun(text: text, font: font, lap: textWidth + Self.gap)
                        .id("\(text)|\(textWidth)")
                }
            }
            .clipped()
            .mask {
                // Soft ends while it runs, so the words come and go.
                if runs {
                    HStack(spacing: 0) {
                        LinearGradient(colors: [.clear, .black], startPoint: .leading, endPoint: .trailing).frame(width: 8)
                        Rectangle()
                        LinearGradient(colors: [.black, .clear], startPoint: .leading, endPoint: .trailing).frame(width: 8)
                    }
                } else {
                    Rectangle()
                }
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { boxWidth = $0 }
            .background {
                Text(text)
                    .font(font)
                    .fixedSize()
                    .hidden()
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { textWidth = $0 }
            }
            .accessibilityElement()
            .accessibilityLabel(text)
    }
}

/// The running line: the text twice, a gap between, moved left by one lap
/// and back, over and over.
private struct MarqueeRun: View {
    let text: String
    let font: Font
    let lap: CGFloat
    @State private var moved = false

    var body: some View {
        HStack(spacing: MarqueeText.gap) {
            Text(text).font(font)
            Text(text).font(font)
        }
        .fixedSize()
        .offset(x: moved ? -lap : 0)
        .onAppear {
            withAnimation(.linear(duration: Double(lap / MarqueeText.speed))
                .delay(MarqueeText.pause)
                .repeatForever(autoreverses: false)) {
                moved = true
            }
        }
    }
}
