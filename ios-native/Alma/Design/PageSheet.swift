import SwiftUI

// A sheet that is a page of its own: on a phone the usual sheet, on an
// iPad the whole screen. A regular-width .sheet is a small form card in
// the middle, which shrinks a remote desktop to a postage stamp.

extension View {
    func pageSheet<Item: Identifiable, Content: View>(item: Binding<Item?>, @ViewBuilder content: @escaping (Item) -> Content) -> some View {
        modifier(PageSheetItem(item: item, page: content))
    }

    func pageSheet<Content: View>(isPresented: Binding<Bool>, onDismiss: (() -> Void)? = nil, @ViewBuilder content: @escaping () -> Content) -> some View {
        modifier(PageSheetFlag(isPresented: isPresented, onDismiss: onDismiss, page: content))
    }
}

// One tree whatever the width. Choosing the presentation with an if/else
// on the size class put the page under two different views: when the size
// class flipped (an iPhone Duo folding or unfolding, an iPad window
// resized) SwiftUI threw the whole page away and built it again, its
// state and scroll position with it. Both presentations stay attached; the
// width only decides which of them shows the page.
private struct PageSheetItem<Item: Identifiable, Page: View>: ViewModifier {
    @Binding var item: Item?
    let page: (Item) -> Page
    @Environment(\.horizontalSizeClass) private var sizeClass

    private func shown(_ wide: Bool) -> Binding<Item?> {
        Binding(get: { (sizeClass == .regular) == wide ? item : nil },
                set: { if (sizeClass == .regular) == wide { item = $0 } })
    }

    func body(content: Content) -> some View {
        content
            .fullScreenCover(item: shown(true), content: page)
            .sheet(item: shown(false), content: page)
    }
}

private struct PageSheetFlag<Page: View>: ViewModifier {
    @Binding var isPresented: Bool
    let onDismiss: (() -> Void)?
    let page: () -> Page
    @Environment(\.horizontalSizeClass) private var sizeClass

    private func shown(_ wide: Bool) -> Binding<Bool> {
        Binding(get: { (sizeClass == .regular) == wide && isPresented },
                set: { if (sizeClass == .regular) == wide { isPresented = $0 } })
    }

    func body(content: Content) -> some View {
        content
            .fullScreenCover(isPresented: shown(true), onDismiss: { if sizeClass == .regular { onDismiss?() } }, content: page)
            .sheet(isPresented: shown(false), onDismiss: { if sizeClass != .regular { onDismiss?() } }, content: page)
    }
}
