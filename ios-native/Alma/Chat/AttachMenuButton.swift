import SwiftUI
import UIKit

/// One row of the composer's + menu.
struct AttachMenuItem {
    var title: String
    var image: String
    var subtitle: String? = nil
    var disabled = false
    /// Starts a group of its own, under a line.
    var startsGroup = false
    var action: () -> Void
}

/// The + menu, on a UIKit button laid over its label. UIKit says when the
/// menu opens and closes, which SwiftUI's Menu doesn't: while it is open the
/// field's interactive glass, under the menu's lowest row, has to stand
/// still, or it takes the taps on that row's words (Discord: Been).
struct AttachMenuButton: UIViewRepresentable {
    var label: String
    /// Read as the menu opens, so the rows are the current ones.
    var items: () -> [AttachMenuItem]
    @Binding var open: Bool
    @Binding var pressed: Bool

    func makeUIView(context: Context) -> MenuButton {
        let button = MenuButton(type: .custom)
        button.showsMenuAsPrimaryAction = true
        button.menu = UIMenu(children: [UIDeferredMenuElement.uncached { [weak button] done in
            done(button?.rows() ?? [])
        }])
        return button
    }

    func updateUIView(_ button: MenuButton, context: Context) {
        button.accessibilityLabel = label
        button.items = items
        let open = $open, pressed = $pressed
        button.onOpen = { if open.wrappedValue != $0 { open.wrappedValue = $0 } }
        button.onPress = { if pressed.wrappedValue != $0 { pressed.wrappedValue = $0 } }
    }

    final class MenuButton: UIButton {
        var items: () -> [AttachMenuItem] = { [] }
        var onOpen: (Bool) -> Void = { _ in }
        var onPress: (Bool) -> Void = { _ in }

        func rows() -> [UIMenuElement] {
            var groups: [[UIMenuElement]] = [[]]
            for item in items() {
                if item.startsGroup, !(groups.last?.isEmpty ?? true) { groups.append([]) }
                let action = UIAction(title: item.title, image: UIImage(systemName: item.image),
                                      attributes: item.disabled ? .disabled : []) { _ in item.action() }
                action.subtitle = item.subtitle
                groups[groups.count - 1].append(action)
            }
            if groups.count == 1 { return groups[0] }
            return groups.map { UIMenu(options: .displayInline, children: $0) }
        }

        override var isHighlighted: Bool {
            didSet { if isHighlighted != oldValue { onPress(isHighlighted) } }
        }

        override func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                             willDisplayMenuFor configuration: UIContextMenuConfiguration,
                                             animator: (any UIContextMenuInteractionAnimating)?) {
            super.contextMenuInteraction(interaction, willDisplayMenuFor: configuration, animator: animator)
            onOpen(true)
        }

        override func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                             willEndFor configuration: UIContextMenuConfiguration,
                                             animator: (any UIContextMenuInteractionAnimating)?) {
            super.contextMenuInteraction(interaction, willEndFor: configuration, animator: animator)
            onOpen(false)
        }
    }
}
