import MarkdownUI
import SwiftUI
import UIKit

/// Settings → Appearance → Text Size: Alma's text a step smaller or larger
/// than the phone's own size (Discord: Sam, EC). Standard leaves the phone's
/// size, and Alma's own in Control Center's Text Size, as they are.
enum TextSize: String, CaseIterable, Identifiable {
    case small, standard, large, xlarge

    static let defaultsKey = "textSize"
    var id: String { rawValue }

    var title: LocalizedStringKey {
        switch self {
        case .small: "Small"
        case .standard: "Standard"
        case .large: "Large"
        case .xlarge: "Extra Large"
        }
    }

    static var current: TextSize {
        TextSize(rawValue: UserDefaults.standard.string(forKey: defaultsKey) ?? "") ?? .standard
    }

    /// UIKit's name for it: the windows carry it, so text views and
    /// measured text follow too.
    var contentSize: UIContentSizeCategory? {
        switch self {
        case .small: .small
        case .standard: nil
        case .large: .extraLarge
        case .xlarge: .extraExtraLarge
        }
    }

    /// The Dynamic Type step it stands for (body text 15, 19, 21 pt); nil, the phone's own.
    var dynamicType: DynamicTypeSize? {
        switch self {
        case .small: .small
        case .standard: nil
        case .large: .xLarge
        case .xlarge: .xxLarge
        }
    }
}

/// The chosen Text Size, on everything under it: the root, so sheets too.
struct TextSizeOverride: ViewModifier {
    @AppStorage(TextSize.defaultsKey) private var raw = TextSize.standard.rawValue
    @Environment(\.dynamicTypeSize) private var system

    func body(content: Content) -> some View {
        let size = TextSize(rawValue: raw) ?? .standard
        // Always the same modifier, so a change doesn't rebuild the app (and
        // close the Settings sheet it was made in).
        content.dynamicTypeSize(size.dynamicType ?? system)
            .onAppear { Self.applyToWindows(size) }
            .onChange(of: raw) { _, _ in Self.applyToWindows(TextSize.current) }
    }

    /// UIKit's half: text views (SelectableText) and their sheets.
    @MainActor static func applyToWindows(_ size: TextSize) {
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
            for window in scene.windows {
                if let category = size.contentSize {
                    window.traitOverrides.preferredContentSizeCategory = category
                } else {
                    window.traitOverrides.remove(UITraitPreferredContentSizeCategory.self)
                }
            }
        }
    }
}

extension UIFont {
    /// The body style at Settings → Text Size, for text measured or drawn
    /// in UIKit beside SwiftUI's.
    static var almaBody: UIFont {
        guard let category = TextSize.current.contentSize else { return .preferredFont(forTextStyle: .body) }
        return .preferredFont(forTextStyle: .body, compatibleWith: UITraitCollection(preferredContentSizeCategory: category))
    }
}

extension DynamicTypeSize {
    /// A reply's body text at this size: UIKit's body style, so a reply is
    /// the size of the message it answers. The accessibility sizes stop at
    /// 28 pt, where code and tables still fit a phone.
    var markdownBody: CGFloat {
        switch self {
        case .xSmall: 14
        case .small: 15
        case .medium: 16
        case .large: 17
        case .xLarge: 19
        case .xxLarge: 21
        case .xxxLarge: 23
        default: 28
        }
    }

    /// What MarkdownUI scales a theme's text size by at this size: its
    /// Markdown view runs the theme's size through `@ScaledMetric(relativeTo:
    /// .body)` once more, so the size it is handed is drawn this many times
    /// larger. 1 at .large.
    var markdownUIScale: CGFloat {
        let traits = UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(self))
        return UIFontMetrics(forTextStyle: .body).scaledValue(for: 1000, compatibleWith: traits) / 1000
    }

    /// The size to give a MarkdownUI theme for text to be drawn at `points`
    /// at this size, with MarkdownUI's own scaling taken back out: the
    /// Text Size is applied once, in `markdownBody`, not twice (a reply
    /// was drawn 26 pt beside a 21 pt bubble at Extra Large).
    func markdownThemePoints(_ points: CGFloat) -> CGFloat {
        points / markdownUIScale
    }
}
