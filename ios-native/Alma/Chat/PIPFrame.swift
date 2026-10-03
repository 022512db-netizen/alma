// The floating-thumbnail chrome shared by the live pictures that shrink
// into a corner of the chat (the Mac's screen, the sidebar browser): a
// fixed-width card that drags to any corner, opens on a tap and closes
// for the turn with its × button. The picture inside is the caller's.

import SwiftUI

struct PIPFrame<Picture: View>: View {
    let label: LocalizedStringKey
    let closeLabel: LocalizedStringKey
    let onOpen: () -> Void
    let onClose: () -> Void
    @ViewBuilder let picture: () -> Picture

    @State private var corner: Corner = .bottomTrailing
    @State private var drag: CGSize = .zero

    enum Corner: CaseIterable {
        case topLeading, topTrailing, bottomLeading, bottomTrailing
        var alignment: Alignment {
            switch self {
            case .topLeading: .topLeading
            case .topTrailing: .topTrailing
            case .bottomLeading: .bottomLeading
            case .bottomTrailing: .bottomTrailing
            }
        }
    }

    static var width: CGFloat { 160 }
    private static var inset: CGFloat { 12 }

    var body: some View {
        GeometryReader { geo in
            card
                .frame(width: Self.width)
                .padding(Self.inset)
                .offset(drag)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: corner.alignment)
                .gesture(
                    DragGesture(minimumDistance: 4)
                        .onChanged { drag = $0.translation }
                        .onEnded { v in
                            settle(in: geo.size, predicted: v.predictedEndTranslation)
                        }
                )
        }
    }

    private var card: some View {
        ZStack(alignment: .topLeading) {
            picture()
                .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(Theme.Surface.separator, lineWidth: 1)
                }
                .shadow(color: .black.opacity(0.18), radius: 10, y: 4)
                .contentShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                .onTapGesture {
                    Haptics.selection()
                    onOpen()
                }

            Button {
                Haptics.selection()
                onClose()
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 9, weight: .bold))
                    .foregroundStyle(.white)
                    .frame(width: 20, height: 20)
                    .background(.black.opacity(0.55), in: Circle())
            }
            .buttonStyle(.plain)
            .offset(x: -6, y: -6)
            .accessibilityLabel(closeLabel)
        }
        .accessibilityLabel(label)
    }

    /// Let go: the thumbnail slides to the corner nearest where it was heading.
    private func settle(in size: CGSize, predicted: CGSize) {
        let x = (corner == .topTrailing || corner == .bottomTrailing ? size.width : 0) + predicted.width
        let y = (corner == .bottomLeading || corner == .bottomTrailing ? size.height : 0) + predicted.height
        let right = x > size.width / 2
        let bottom = y > size.height / 2
        let next: Corner = switch (right, bottom) {
        case (false, false): .topLeading
        case (true, false): .topTrailing
        case (false, true): .bottomLeading
        case (true, true): .bottomTrailing
        }
        withAnimation(Motion.settle) {
            corner = next
            drag = .zero
        }
        if next != corner { Haptics.selection() }
    }
}
