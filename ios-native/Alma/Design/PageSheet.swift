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

private struct PageSheetItem<Item: Identifiable, Page: View>: ViewModifier {
    @Binding var item: Item?
    let page: (Item) -> Page
    @Environment(\.horizontalSizeClass) private var sizeClass

    func body(content: Content) -> some View {
        if sizeClass == .regular {
            content.fullScreenCover(item: $item, content: page)
        } else {
            content.sheet(item: $item, content: page)
        }
    }
}

private struct PageSheetFlag<Page: View>: ViewModifier {
    @Binding var isPresented: Bool
    let onDismiss: (() -> Void)?
    let page: () -> Page
    @Environment(\.horizontalSizeClass) private var sizeClass

    func body(content: Content) -> some View {
        if sizeClass == .regular {
            content.fullScreenCover(isPresented: $isPresented, onDismiss: onDismiss, content: page)
        } else {
            content.sheet(isPresented: $isPresented, onDismiss: onDismiss, content: page)
        }
    }
}
