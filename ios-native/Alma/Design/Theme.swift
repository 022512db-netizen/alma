// Design tokens. Flat, restrained, system-native: no gradients, no
// shadows beyond what UIKit draws itself. Everything derives from the
// system palette so Dynamic Type, Increase Contrast and dark mode behave.

import SwiftUI

enum Theme {
    /// Teal accent shared with the desktop app's user bubble.
    static let accent = Color("AccentColor")

    enum Bubble {
        static let user = Color.accentColor
        static let userText = Color.white
    }

    enum Text {
        static let primary = Color.primary
        static let secondary = Color.secondary
        static let tertiary = Color(uiColor: .tertiaryLabel)
    }

    enum Surface {
        static let background = Color(uiColor: .systemBackground)
        static let grouped = Color(uiColor: .systemGroupedBackground)
        static let cell = Color(uiColor: .secondarySystemGroupedBackground)
        static let composer = Color(uiColor: .secondarySystemBackground)
        static let code = Color(uiColor: .secondarySystemBackground)
        static let separator = Color(uiColor: .separator)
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
    }
}

extension Font {
    /// Message body: the system text style so Dynamic Type applies.
    static let message = Font.body
    static let code = Font.system(.callout, design: .monospaced)
}
