// A small live picture of the Mac's screen floating over the chat while
// the agent is working the desktop, the way a video call shrinks to a
// corner: drag it to any corner, tap it to open the Screen tab and take
// over, or close it for this turn.

import SwiftUI

struct ScreenPIP: View {
    let live: ScreenLiveModel
    let onOpen: () -> Void
    let onClose: () -> Void

    @State private var corner: Corner = .bottomTrailing
    @State private var drag: CGSize = .zero
    @State private var zoom = PageZoom()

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

    private static let width: CGFloat = 160
    private static let inset: CGFloat = 12

    var body: some View {
        GeometryReader { geo in
            picture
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
        .onAppear { live.retain() }
        .onDisappear { live.release() }
    }

    private var picture: some View {
        ZStack(alignment: .topLeading) {
            Group {
                if live.hasPicture {
                    ScreenStage(live: live, zoom: $zoom, interactive: false)
                } else {
                    Color.black
                        .aspectRatio(16 / 9, contentMode: .fit)
                        .overlay {
                            if live.connected || live.lastError == nil {
                                ProgressView().tint(.white)
                            } else {
                                Image(systemName: "wifi.exclamationmark").foregroundStyle(.white.opacity(0.7))
                            }
                        }
                }
            }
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
            .accessibilityLabel("Hide screen")
        }
        .accessibilityLabel("Mac screen")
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
