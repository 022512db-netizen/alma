import SwiftUI
import UIKit

/// One row of a composer menu (+, More, the effort level).
struct AttachMenuItem {
    var title: String
    var image: String?
    var subtitle: String? = nil
    var disabled = false
    /// Starts a group of its own, under a line.
    var startsGroup = false
    /// Ticked: the level in use, a mode that is on.
    var checked = false
    /// A submenu of these rows instead of an action.
    var children: [AttachMenuItem]? = nil
    var action: () -> Void = {}
}

/// A composer menu (+, More, the effort level), on a UIKit button laid
/// over its label. UIKit says when the menu opens and closes, which
/// SwiftUI's Menu doesn't: while it is open the field's interactive glass,
/// under the menu's lowest row, has to stand still, or it takes the taps on
/// that row's words (Discord: Been).
///
/// The menu hangs from a hairline just above the button rather than from
/// the button itself. Grown from the button, it covered it (iOS 26 and
/// later), so a second tap there picked the menu's lowest row — + opened
/// the photo picker — where it should close the menu, as on the desktop
/// (X: @iamforu_). Clear of the button, the second tap closes it.
struct AttachMenuButton: UIViewRepresentable {
    var label: String
    var value: String? = nil
    var identifier: String? = nil
    /// Read as the menu opens, so the rows are the current ones.
    var items: () -> [AttachMenuItem]
    @Binding var open: Bool
    @Binding var pressed: Bool

    func makeUIView(context: Context) -> MenuHost { MenuHost() }

    func updateUIView(_ host: MenuHost, context: Context) {
        host.accessibilityLabel = label
        host.accessibilityValue = value
        host.accessibilityIdentifier = identifier
        host.anchor.items = items
        let open = $open, pressed = $pressed
        host.anchor.onOpen = { if open.wrappedValue != $0 { open.wrappedValue = $0 } }
        host.onPress = { if pressed.wrappedValue != $0 { pressed.wrappedValue = $0 } }
    }

    /// The button the finger meets. A tap opens the menu, from `anchor`;
    /// while it is open, or as it closes under this same tap, it does
    /// nothing more, so the tap that closes the menu never opens it again.
    final class MenuHost: UIButton {
        let anchor = MenuAnchor(type: .custom)
        var onPress: (Bool) -> Void = { _ in }
        /// How far above the button the menu's edge sits.
        static let gap: CGFloat = 6

        override init(frame: CGRect) {
            super.init(frame: frame)
            isAccessibilityElement = true
            accessibilityTraits = .button
            anchor.showsMenuAsPrimaryAction = true
            anchor.isAccessibilityElement = false
            anchor.menu = UIMenu(children: [UIDeferredMenuElement.uncached { [weak anchor] done in
                done(anchor?.rows() ?? [])
            }])
            addSubview(anchor)
            addAction(UIAction { [weak self] _ in self?.tapped() }, for: .primaryActionTriggered)
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

        override func layoutSubviews() {
            super.layoutSubviews()
            anchor.frame = CGRect(x: bounds.minX, y: bounds.minY - Self.gap - 1, width: bounds.width, height: 1)
        }

        private func tapped() {
            guard !anchor.isOpen, Date().timeIntervalSince(anchor.closedAt) > 0.35 else { return }
            if #available(iOS 17.4, *) {
                anchor.performPrimaryAction()
            }
        }

        override var isHighlighted: Bool {
            didSet { if isHighlighted != oldValue { onPress(isHighlighted) } }
        }

        // Before iOS 17.4 a menu cannot be opened by code: the button
        // carries it itself, as before.
        override func didMoveToWindow() {
            super.didMoveToWindow()
            if #unavailable(iOS 17.4), anchor.superview != nil {
                anchor.removeFromSuperview()
                menu = anchor.menu
                showsMenuAsPrimaryAction = true
            }
        }

        override func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                             willDisplayMenuFor configuration: UIContextMenuConfiguration,
                                             animator: (any UIContextMenuInteractionAnimating)?) {
            super.contextMenuInteraction(interaction, willDisplayMenuFor: configuration, animator: animator)
            anchor.onOpen(true)
        }

        override func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                             willEndFor configuration: UIContextMenuConfiguration,
                                             animator: (any UIContextMenuInteractionAnimating)?) {
            super.contextMenuInteraction(interaction, willEndFor: configuration, animator: animator)
            anchor.onOpen(false)
        }
    }

    /// Where the menu hangs from: a hairline above the button, never touched.
    final class MenuAnchor: UIButton {
        var items: () -> [AttachMenuItem] = { [] }
        var onOpen: (Bool) -> Void = { _ in }
        private(set) var isOpen = false
        private(set) var closedAt = Date.distantPast

        func rows() -> [UIMenuElement] { Self.elements(items()) }

        static func elements(_ items: [AttachMenuItem]) -> [UIMenuElement] {
            var groups: [[UIMenuElement]] = [[]]
            for item in items {
                if item.startsGroup, !(groups.last?.isEmpty ?? true) { groups.append([]) }
                groups[groups.count - 1].append(element(item))
            }
            if groups.count == 1 { return groups[0] }
            return groups.map { UIMenu(options: .displayInline, children: $0) }
        }

        private static func element(_ item: AttachMenuItem) -> UIMenuElement {
            let image = item.image.flatMap { UIImage(systemName: $0) }
            if var children = item.children {
                if item.disabled { children = children.map { var c = $0; c.disabled = true; return c } }
                let menu = UIMenu(title: item.title, image: image,
                                  options: children.contains { $0.checked } ? .singleSelection : [],
                                  children: elements(children))
                menu.subtitle = item.subtitle
                return menu
            }
            let action = UIAction(title: item.title, image: image,
                                  attributes: item.disabled ? .disabled : [],
                                  state: item.checked ? .on : .off) { _ in item.action() }
            action.subtitle = item.subtitle
            return action
        }

        override func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                             willDisplayMenuFor configuration: UIContextMenuConfiguration,
                                             animator: (any UIContextMenuInteractionAnimating)?) {
            super.contextMenuInteraction(interaction, willDisplayMenuFor: configuration, animator: animator)
            isOpen = true
            onOpen(true)
        }

        override func contextMenuInteraction(_ interaction: UIContextMenuInteraction,
                                             willEndFor configuration: UIContextMenuConfiguration,
                                             animator: (any UIContextMenuInteractionAnimating)?) {
            super.contextMenuInteraction(interaction, willEndFor: configuration, animator: animator)
            isOpen = false
            closedAt = Date()
            onOpen(false)
        }
    }
}
