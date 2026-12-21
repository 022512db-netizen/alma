import SwiftUI

/// The tools row under a conversation's field, as on the desktop: +, More,
/// reasoning effort, the model, then the context ring beside send
/// (Discord: Alex). Each is a quiet glyph or a short label; only send is
/// filled.
enum ComposerTools {
    /// The row's buttons; send is a little larger.
    static let size: CGFloat = 32
    static let sendSize: CGFloat = 38
}

/// A tools-row button's face: a glyph or a short label, ink at rest.
private struct ToolFace<Content: View>: View {
    @ViewBuilder var content: Content

    var body: some View {
        HStack(spacing: 5) { content }
            .font(.footnote.weight(.medium))
            .foregroundStyle(Theme.Personal.ink.opacity(0.75))
            .lineLimit(1)
            .padding(.horizontal, 8)
            .frame(minWidth: ComposerTools.size, minHeight: ComposerTools.size)
            .contentShape(Capsule())
    }
}

/// More: what the conversation can do beyond a message, as the desktop's ⋯.
/// A UIKit menu over the face, like +: it hangs above the button, so a
/// second tap closes it (X: @iamforu_).
struct ComposerMoreButton: View {
    var items: () -> [AttachMenuItem]
    @Binding var open: Bool
    @State private var pressed = false

    var body: some View {
        ToolFace { Image(systemName: "ellipsis").font(.system(size: 16, weight: .semibold)) }
            .opacity(pressed ? 0.7 : 1)
            .accessibilityHidden(true)
            .overlay {
                AttachMenuButton(label: String(localized: "More"), identifier: "composerMore",
                                 items: items, open: $open, pressed: $pressed)
            }
    }
}

/// How hard the model thinks: the level in use, a menu of the model's levels.
struct ComposerEffortButton: View {
    let levels: [String]
    let selection: String
    @Binding var open: Bool
    let onSelect: (String) -> Void
    @State private var pressed = false

    var body: some View {
        ToolFace {
            Image(systemName: "brain").font(.system(size: 13, weight: .medium))
            Text(ModelPickerView.label(selection))
        }
        .opacity(pressed ? 0.7 : 1)
        .accessibilityHidden(true)
        .overlay {
            AttachMenuButton(label: String(localized: "Reasoning effort, \(ModelPickerView.label(selection))"),
                             identifier: "composerEffort",
                             items: { [levels, selection, onSelect] in
                                 levels.reversed().map { level in
                                     AttachMenuItem(title: ModelPickerView.label(level), image: nil, checked: level == selection) {
                                         Haptics.selection()
                                         onSelect(level)
                                     }
                                 }
                             },
                             open: $open, pressed: $pressed)
        }
    }
}

/// The model in use; a tap opens the picker. Its whole name, as the
/// picker's row says it: the name, and under it where it comes from or,
/// for a name its provider lists twice, its id (`ModelPickerView.rowText`).
/// A name too long for the row takes a line of its own above it
/// (`ComposerBarLayout.OwnLine`) rather than end in an ellipsis: a
/// router's long names read alike cut short (X: @iamforu_).
struct ComposerModelButton: View {
    let modelID: String?
    let title: String
    var detail: String? = nil
    let action: () -> Void

    var body: some View {
        Button {
            Haptics.selection()
            action()
        } label: {
            ToolFace {
                ModelMark(modelID: modelID)
                VStack(alignment: .leading, spacing: 0) {
                    Text(title).truncationMode(.middle)
                    if let detail {
                        Text(detail)
                            .font(.caption2)
                            .foregroundStyle(Theme.Personal.ink.opacity(0.45))
                            .truncationMode(.middle)
                    }
                }
                Image(systemName: "chevron.down")
                    .font(.system(size: 8, weight: .bold))
                    .foregroundStyle(Theme.Personal.ink.opacity(0.4))
            }
        }
        .buttonStyle(PressableStyle(scale: 0.97, dim: 0.7))
        .accessibilityLabel(String(localized: "Model, \([title, detail].compactMap { $0 }.joined(separator: ", "))"))
        .accessibilityIdentifier("composerModel")
    }
}

/// How full the context window is: a ring, and the figure beside it once
/// the window nears its end (as on the desktop). A tap says the numbers.
struct ComposerContextRing: View {
    let usage: ContextUsage
    @State private var showsDetail = false

    private var tint: Color {
        switch usage.percent {
        case 90...: .red
        case 70..<90: .orange
        default: Theme.Personal.ink.opacity(0.6)
        }
    }

    var body: some View {
        Button { showsDetail = true } label: {
            HStack(spacing: 4) {
                ZStack {
                    Circle().stroke(tint.opacity(0.2), lineWidth: 2)
                    Circle()
                        .trim(from: 0, to: min(max(usage.percent, 0), 100) / 100)
                        .stroke(tint, style: StrokeStyle(lineWidth: 2, lineCap: .round))
                        .rotationEffect(.degrees(-90))
                }
                .frame(width: 14, height: 14)
                if usage.shown >= 70 {
                    Text("\(usage.shown)%")
                        .font(.caption.weight(.medium))
                        .monospacedDigit()
                        .foregroundStyle(tint)
                }
            }
            .padding(.horizontal, 6)
            .frame(minWidth: ComposerTools.size, minHeight: ComposerTools.size)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .popover(isPresented: $showsDetail) {
            Text("Context: \(ContextUsage.tokens(usage.totalTokens)) / \(ContextUsage.tokens(usage.contextWindow)) tokens (\(usage.shown)%)")
                .font(.footnote)
                .monospacedDigit()
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .presentationCompactAdaptation(.popover)
        }
        .accessibilityLabel(String(localized: "Context \(usage.shown)% full"))
        .accessibilityIdentifier("composerContext")
    }
}
