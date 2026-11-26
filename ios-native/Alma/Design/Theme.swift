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
        /// An inline `code` span: a wash of the text colour, so it shows on
        /// the white thread and on the grey personal page alike (the muted
        /// fill was the page's own grey there, and CJK code looked like prose).
        static let inlineCode = dynA(0x1D1D1F, 0.075, 0xFFFFFF, 0.11)
        static let separator = Palette.border
    }

    /// The personal-agent look (home, chat, routines, memory): one solid
    /// cool-grey page, frosted cards on it, ink as the only accent. No
    /// gradients; depth comes from the glass and a soft shadow.
    enum Personal {
        static let page = dyn(0xE4E7EC, 0x111317)
        static let ink = dyn(0x1D1D1F, 0xF2F3F5)
        /// Secondary text on a card.
        static let muted = dyn(0x4C525B, 0xA3A9B2)
        /// Secondary text straight on the page (a touch darker: no card under it).
        static let mutedOnPage = dyn(0x3B424D, 0xB4BAC3)
        /// The flat light-gray disc the mascot sits in.
        static let mascotDisc = dyn(0xD5D8DD, 0x2C3038)
        /// Card glass, and the lighter glass of the reader's own bubble.
        static let glass = dynA(0xFFFFFF, 0.66, 0x262A31, 0.78)
        static let glassLight = dynA(0xFFFFFF, 0.42, 0x262A31, 0.48)
        static let glassEdge = dynA(0xFFFFFF, 0.75, 0xFFFFFF, 0.07)
        static let shadow = dynA(0x1F2D46, 0.08, 0x000000, 0.35)
        static let shadowNear = dynA(0x1F2D46, 0.05, 0x000000, 0.25)
        /// A white well inside a card (numbers, short lists), and the
        /// raised chip / selected segment.
        static let well = dynA(0xFFFFFF, 0.86, 0xFFFFFF, 0.06)
        static let chip = dynA(0xFFFFFF, 1, 0x3A3F48, 1)
        static let hairline = dynA(0x3C465A, 0.15, 0xFFFFFF, 0.08)
        /// Alma's card on top of the chat list: white on the white list,
        /// a lighter step on the dark one; its edge and its lift.
        static let entryCard = dynA(0xFFFFFF, 1, 0xFFFFFF, 0.06)
        static let entryEdge = dynA(0x1F2D46, 0.09, 0xFFFFFF, 0.09)
        static let entryShadowNear = dynA(0x1F2D46, 0.06, 0x000000, 0)
        static let entryShadow = dynA(0x1F2D46, 0.07, 0x000000, 0.25)
        /// The primary button: an ink capsule.
        static let primary = dyn(0x1D1D1F, 0xF2F3F5)
        static let onPrimary = dyn(0xFFFFFF, 0x111317)

        static let blue = Color(uiColor: UIColor(hex: 0x2F7BF6))
        static let amber = Color(uiColor: UIColor(hex: 0xF0A531))
        static let violet = Color(uiColor: UIColor(hex: 0x7A68DE))
        static let graphite = dyn(0x24292F, 0x4A525C)
        static let coral = Color(uiColor: UIColor(hex: 0xE3654A))
        static let teal = Color(uiColor: UIColor(hex: 0x3FA796))
        static let navy = Color(uiColor: UIColor(hex: 0x1D3E8A))
        static let red = Color(uiColor: UIColor(hex: 0xE5534B))
        /// Something went wrong, said quietly: a warm brown-red, not an alarm.
        static let rust = dyn(0xA65A45, 0xCF8B74)
        /// Waiting on the user: amber taken down a step.
        static let ochre = dyn(0xB07A22, 0xD6A458)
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

    /// `dyn` with an alpha per appearance, for glass and hairlines.
    static func dynA(_ light: UInt32, _ lightAlpha: CGFloat, _ dark: UInt32, _ darkAlpha: CGFloat) -> Color {
        Color(uiColor: UIColor { traits in
            traits.userInterfaceStyle == .dark
                ? UIColor(hex: dark).withAlphaComponent(darkAlpha)
                : UIColor(hex: light).withAlphaComponent(lightAlpha)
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
