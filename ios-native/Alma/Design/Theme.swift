// Design tokens. Flat, restrained: no gradients, no shadows beyond what
// UIKit draws itself. Colours mirror the desktop app's palette
// (src/index.css `:root` / `.dark`) so the phone reads as the same product,
// while type and spacing stay system so Dynamic Type still applies.

import SwiftUI
import UIKit

enum Theme {
    /// Desktop `--primary`: teal in light mode, One Dark blue in dark mode.
    static let accent = Color("AccentColor")

    /// Raw desktop tokens. Prefer the semantic groups below at call sites.
    enum Palette {
        static let background = dyn(0xffffff, 0x282c34)
        static let foreground = dyn(0x1a1a1a, 0xdcdfe4)
        static let card = dyn(0xf8fafc, 0x21252b)
        static let popover = dyn(0xeef2f6, 0x21252b)
        static let primary = dyn(0x7299a0, 0x61afef)
        static let primaryForeground = dyn(0xf8fafc, 0x0c111a)
        static let secondary = dyn(0xe8ecf1, 0x3e4451)
        static let muted = dyn(0xf1f5f9, 0x3b404c)
        static let mutedForeground = dyn(0x64748b, 0x8b92a4)
        static let border = dyn(0xe2e8f0, 0x3e4451)
        static let input = dyn(0xe2e8f0, 0x4b5263)
        static let destructive = dyn(0xc45c5c, 0xb56b6f)
        static let chatUser = dyn(0x7299a0, 0x2f3643)
        static let chatUserForeground = dyn(0xf8fafc, 0xf6f8fb)
    }

    enum Bubble {
        static let user = Palette.chatUser
        static let userText = Palette.chatUserForeground
    }

    enum Text {
        static let primary = Palette.foreground
        static let secondary = Palette.mutedForeground
        static let tertiary = Palette.mutedForeground.opacity(0.7)
        static let destructive = Palette.destructive
    }

    enum Surface {
        static let background = Palette.background
        /// Grouped lists (settings, pickers): the desktop sidebar tone.
        static let grouped = Palette.card
        static let cell = Palette.background
        /// A card on the page background (the Projects list's groups): one
        /// step up from the page, quieter than the composer.
        static let card = dyn(0xf2f4f7, 0x30353f)
        static let composer = Palette.muted
        static let code = Palette.muted
        static let separator = Palette.border
    }

    enum Radius {
        static let bubble: CGFloat = 20
        static let composer: CGFloat = 22
        static let code: CGFloat = 12
        static let chip: CGFloat = 14
    }

    enum Spacing {
        static let gutter: CGFloat = 16
        static let messageGap: CGFloat = 18
        /// The widest a conversation runs: on an iPad's full width a
        /// line of text would cross the whole screen.
        static let readable: CGFloat = 780
    }

    /// A colour that resolves per trait collection, like a CSS custom property
    /// that flips under `.dark`.
    static func dyn(_ light: UInt32, _ dark: UInt32) -> Color {
        Color(uiColor: UIColor { traits in
            UIColor(hex: traits.userInterfaceStyle == .dark ? dark : light)
        })
    }
}

extension UIColor {
    convenience init(hex: UInt32) {
        self.init(
            red: CGFloat((hex >> 16) & 0xff) / 255,
            green: CGFloat((hex >> 8) & 0xff) / 255,
            blue: CGFloat(hex & 0xff) / 255,
            alpha: 1
        )
    }
}

extension Font {
    /// Message body: the system text style so Dynamic Type applies.
    static let message = Font.body
    static let code = Font.system(.callout, design: .monospaced)
}

extension View {
    /// A reading column: at most `Theme.Spacing.readable` wide, centred.
    /// Narrower than that (every iPhone) it changes nothing.
    func readableColumn() -> some View {
        frame(maxWidth: Theme.Spacing.readable).frame(maxWidth: .infinity)
    }
}
