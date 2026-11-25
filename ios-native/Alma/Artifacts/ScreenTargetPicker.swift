// What the phone controls on the computer: the whole desktop (one of its
// displays), or a single app's window. The status line carries a small
// pill naming the current target; tapping it opens a sheet with the
// displays as rows and the Mac's windows as a grid of snapshots, front
// to back. Only for a Mac that offers window targets (`windows` in its
// status); an older one keeps the plain display menu.

import SwiftUI
import UIKit

// MARK: - Target pill

/// The current target in the status line: the app's icon and name while a
/// window fills the picture, a display and "Desktop" otherwise.
struct ScreenTargetButton: View {
    let live: ScreenLiveModel
    /// On the full-screen page's floating chrome rather than the status line.
    var floating = false
    let action: () -> Void

    var body: some View {
        Button {
            Haptics.selection()
            Log.view.info("screen: Control pressed (\(floating ? "full screen" : "page"))")
            action()
        } label: {
            HStack(spacing: 6) {
                glyph
                Text(label)
                    .lineLimit(1)
                    .truncationMode(.tail)
                Image(systemName: "chevron.down")
                    .font(.caption2.weight(.bold))
                    .foregroundStyle(Theme.Text.secondary)
            }
            .font(.footnote.weight(.medium))
            .foregroundStyle(Theme.Text.primary)
            .padding(.leading, 8)
            .padding(.trailing, 10)
            .frame(height: floating ? 30 : 26)
            .background {
                if !floating { Capsule().fill(Theme.Surface.composer) }
            }
            .contentShape(Capsule())
            .animation(Motion.snappy, value: label)
        }
        .buttonStyle(.pressable)
        .floatingChrome(Capsule(), interactive: false, when: floating)
        .accessibilityLabel("Control")
        .accessibilityValue(label)
        .accessibilityHint("Choose the whole desktop or one window")
    }

    private var label: String {
        live.targetWindowName?.app ?? String(localized: "Desktop")
    }

    @ViewBuilder private var glyph: some View {
        if let id = live.windowTarget {
            if let icon = live.icon(forWindow: id) {
                Image(uiImage: icon)
                    .resizable()
                    .interpolation(.high)
                    .frame(width: 16, height: 16)
                    .transition(.scale(scale: 0.6).combined(with: .opacity))
            } else {
                Image(systemName: "macwindow")
            }
        } else {
            Image(systemName: live.displays.count > 1 ? "display.2" : "display")
        }
    }
}

// MARK: - Picker sheet

struct ScreenTargetPicker: View {
    let live: ScreenLiveModel

    @Environment(\.dismiss) private var dismiss
    @Environment(\.horizontalSizeClass) private var sizeClass

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 26) {
                    section("Entire Screen") { screens }
                    section("Windows", busy: live.windowsLoading && !live.windowChoices.isEmpty) { windows }
                }
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.top, 6)
                .padding(.bottom, 28)
                .readableColumn()
            }
            .refreshable { await live.refreshWindows() }
            .background(Theme.Surface.background)
            .navigationTitle("Control")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .presentationBackground(Theme.Surface.background)
        // The picker holds the session too: on iPad the view under the sheet
        // can disappear while it is up, and the socket must stay open for
        // the window list and for the choice.
        .onAppear {
            Log.view.info("screen: Control picker shown")
            live.retain(); live.requestWindows()
        }
        .onDisappear {
            Log.view.info("screen: Control picker gone")
            live.release()
        }
    }

    private func section<Content: View>(_ title: LocalizedStringKey, busy: Bool = false,
                                        @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Text(title)
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(Theme.Text.secondary)
                if busy {
                    ProgressView()
                        .controlSize(.mini)
                        .transition(.opacity)
                }
            }
            .padding(.leading, 4)
            .animation(Motion.snappy, value: busy)
            content()
        }
    }

    // MARK: Screens

    /// The displays, or the one desktop when the Mac has a single display
    /// (its status lists none then).
    private struct ScreenEntry: Identifiable {
        let id: Int?
        let name: String
        let size: CGSize
        let builtIn: Bool
        let selected: Bool
    }

    private var screenEntries: [ScreenEntry] {
        let onDesktop = live.windowTarget == nil
        if live.displays.isEmpty {
            return [ScreenEntry(id: nil, name: String(localized: "Desktop"), size: live.desktopSize, builtIn: false, selected: onDesktop)]
        }
        let shown = live.displayId ?? live.displays.first(where: \.primary)?.id
        return live.displays.map { d in
            ScreenEntry(id: d.id, name: d.name, size: CGSize(width: d.width, height: d.height),
                        builtIn: d.name.localizedCaseInsensitiveContains("built-in"), selected: onDesktop && d.id == shown)
        }
    }

    private var screens: some View {
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 240), spacing: 10)], spacing: 10) {
            ForEach(screenEntries) { e in
                Button {
                    pick { live.chooseDesktop(display: e.id) }
                } label: {
                    ScreenDisplayCard(name: e.name, size: e.size, builtIn: e.builtIn, selected: e.selected)
                }
                .buttonStyle(PressableStyle(scale: 0.97, dim: 0.9))
                .accessibilityAddTraits(e.selected ? .isSelected : [])
            }
        }
    }

    // MARK: Windows

    private var columns: [GridItem] {
        [GridItem(.adaptive(minimum: sizeClass == .regular ? 200 : 150), spacing: 12, alignment: .top)]
    }

    @ViewBuilder private var windows: some View {
        if live.windowChoices.isEmpty, live.windowsLoading {
            LazyVGrid(columns: columns, spacing: 18) {
                ForEach(0..<4, id: \.self) { _ in ScreenWindowSkeleton() }
            }
            .transition(.opacity)
            .accessibilityLabel("Loading windows")
        } else if live.windowChoices.isEmpty, let error = live.windowsError {
            ContentUnavailableView {
                Label("Couldn't List Windows", systemImage: "macwindow.badge.plus")
            } description: {
                Text(error)
            } actions: {
                Button("Try Again") { live.requestWindows() }
            }
            .frame(maxWidth: .infinity, minHeight: 200)
        } else if live.windowChoices.isEmpty {
            ContentUnavailableView {
                Label("No Windows", systemImage: "macwindow")
            } description: {
                Text("Open an app on the computer, then pull to refresh.")
            }
            .frame(maxWidth: .infinity, minHeight: 200)
        } else {
            LazyVGrid(columns: columns, spacing: 18) {
                ForEach(live.windowChoices) { w in
                    let selected = live.windowTarget == w.id
                    Button {
                        pick { live.choose(window: w) }
                    } label: {
                        ScreenWindowCard(window: w, selected: selected)
                    }
                    .buttonStyle(PressableStyle(scale: 0.97, dim: 0.9))
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(w.title.isEmpty ? w.app : "\(w.app), \(w.title)")
                    .accessibilityHint("Controls this window only")
                    .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
                }
            }
            .animation(Motion.settle, value: live.windowChoices.map(\.id))
            .transition(.opacity)
        }
    }

    /// Tap: a tick, the sheet goes, and the picture switches under it.
    private func pick(_ choose: () -> Void) {
        Haptics.selection()
        choose()
        dismiss()
    }
}

// MARK: - Cards

/// One display as a row: its kind, name and size; ringed when shown.
private struct ScreenDisplayCard: View {
    let name: String
    let size: CGSize
    let builtIn: Bool
    let selected: Bool

    var body: some View {
        HStack(spacing: 12) {
            Image(systemName: builtIn ? "laptopcomputer" : "display")
                .font(.title3.weight(.regular))
                .foregroundStyle(selected ? Theme.accent : Theme.Text.secondary)
                .frame(width: 40, height: 40)
                .background(selected ? Theme.accent.opacity(0.14) : Theme.Surface.background,
                            in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            VStack(alignment: .leading, spacing: 2) {
                Text(name)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Theme.Text.primary)
                    .lineLimit(1)
                Text(size.width > 0 ? "\(Int(size.width)) × \(Int(size.height))" : String(localized: "Whole desktop"))
                    .font(.footnote)
                    .monospacedDigit()
                    .foregroundStyle(Theme.Text.secondary)
                    .lineLimit(1)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            ScreenCheckBadge()
                .opacity(selected ? 1 : 0)
                .scaleEffect(selected ? 1 : 0.5)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .background(Theme.Surface.card, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay {
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .strokeBorder(Theme.accent, lineWidth: 2)
                .opacity(selected ? 1 : 0)
        }
        .contentShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
        .animation(Motion.snappy, value: selected)
    }
}

/// One window: its snapshot on a quiet plate, then the app and the title.
private struct ScreenWindowCard: View {
    let window: ScreenWindowChoice
    let selected: Bool

    private static let plate = RoundedRectangle(cornerRadius: 12, style: .continuous)

    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            Self.plate
                .fill(Theme.Surface.card)
                .aspectRatio(4 / 3, contentMode: .fit)
                .overlay { snapshot.padding(10) }
                .overlay {
                    Self.plate
                        .strokeBorder(Theme.accent, lineWidth: 2)
                        .opacity(selected ? 1 : 0)
                }
                .overlay(alignment: .topTrailing) {
                    ScreenCheckBadge()
                        .padding(7)
                        .opacity(selected ? 1 : 0)
                        .scaleEffect(selected ? 1 : 0.5, anchor: .topTrailing)
                }
            HStack(spacing: 7) {
                appIcon
                VStack(alignment: .leading, spacing: 1) {
                    Text(window.app)
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(Theme.Text.primary)
                        .lineLimit(1)
                    Text(subtitle)
                        .font(.caption)
                        .foregroundStyle(window.title.isEmpty ? Theme.Text.tertiary : Theme.Text.secondary)
                        .lineLimit(1)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 2)
        }
        .contentShape(Rectangle())
        .animation(Motion.snappy, value: selected)
    }

    private var subtitle: String {
        if !window.title.isEmpty { return window.title }
        return window.width > 0 ? "\(window.width) × \(window.height)" : window.app
    }

    @ViewBuilder private var snapshot: some View {
        if let thumb = window.thumb {
            Image(uiImage: thumb)
                .resizable()
                .interpolation(.high)
                .scaledToFit()
                .clipShape(RoundedRectangle(cornerRadius: 5, style: .continuous))
                .overlay {
                    RoundedRectangle(cornerRadius: 5, style: .continuous)
                        .strokeBorder(Theme.Surface.separator.opacity(0.8), lineWidth: 0.5)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        } else if let icon = window.icon {
            Image(uiImage: icon)
                .resizable()
                .frame(width: 40, height: 40)
                .opacity(0.9)
        } else {
            Image(systemName: "macwindow")
                .font(.title2)
                .foregroundStyle(Theme.Text.tertiary)
        }
    }

    @ViewBuilder private var appIcon: some View {
        if let icon = window.icon {
            Image(uiImage: icon)
                .resizable()
                .interpolation(.high)
                .frame(width: 20, height: 20)
        } else {
            Image(systemName: "app.dashed")
                .font(.footnote)
                .foregroundStyle(Theme.Text.tertiary)
                .frame(width: 20, height: 20)
        }
    }
}

/// The selected card's tick: a small accent disc, cut out from what it sits on.
private struct ScreenCheckBadge: View {
    var body: some View {
        Image(systemName: "checkmark")
            .font(.system(size: 10, weight: .heavy))
            .foregroundStyle(Theme.Palette.primaryForeground)
            .frame(width: 20, height: 20)
            .background(Theme.accent, in: Circle())
            .overlay(Circle().strokeBorder(Theme.Surface.background, lineWidth: 2).padding(-2))
            .accessibilityHidden(true)
    }
}

/// A window card's shape with nothing in it yet, breathing softly while
/// the Mac gathers its windows.
private struct ScreenWindowSkeleton: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var dim = false

    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(Theme.Surface.card)
                .aspectRatio(4 / 3, contentMode: .fit)
            HStack(spacing: 7) {
                RoundedRectangle(cornerRadius: 5, style: .continuous)
                    .fill(Theme.Surface.composer)
                    .frame(width: 20, height: 20)
                VStack(alignment: .leading, spacing: 5) {
                    Capsule().fill(Theme.Surface.composer).frame(width: 64, height: 8)
                    Capsule().fill(Theme.Surface.composer.opacity(0.7)).frame(width: 96, height: 7)
                }
            }
            .padding(.horizontal, 2)
        }
        .opacity(dim ? 0.5 : 1)
        .onAppear {
            guard !reduceMotion else { return }
            withAnimation(.easeInOut(duration: 0.9).repeatForever(autoreverses: true)) { dim = true }
        }
        .accessibilityHidden(true)
    }
}
