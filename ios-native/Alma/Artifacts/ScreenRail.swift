import SwiftUI

// A folded iPhone Duo's outer display stands the system's status in a
// column down its right edge, and the picture keeps everything left of it.
// Yosei puts its controls down that column, under the status (recording,
// 2026-12-07 05:39): a glass capsule of dictation, pointer and keyboard;
// the app in front, which opens into a column of the computer's apps; and
// a capsule of the clipboard, the display and more. The rail is that: the
// full page's controls where the screen has room for them and nothing else.

/// The rail's measures.
enum ScreenRailMetrics {
    /// The narrowest side column the rail goes in.
    nonisolated static let minColumn: CGFloat = 44
    nonisolated static let width: CGFloat = 50
    nonisolated static let button: CGFloat = 46
    nonisolated static let gap: CGFloat = 12
}

/// The rail down the right column. The page hands in what is its own (the
/// keys and keyboard, the More menu); the rest it takes from the model.
struct ScreenRail<More: View>: View {
    let live: ScreenLiveModel
    /// The keys and the keyboard are up.
    let keysUp: Bool
    let onKeyboard: () -> Void
    @ViewBuilder let more: () -> More

    @State private var appsOpen = false

    var body: some View {
        VStack(spacing: ScreenRailMetrics.gap) {
            VStack(spacing: 0) {
                ScreenMicButton(live: live, prominent: true)
                    .frame(width: ScreenRailMetrics.width, height: ScreenRailMetrics.button)
                if live.bound {
                    Button {
                        Haptics.selection()
                        withAnimation(Motion.snappy) { live.mouseMode.toggle() }
                    } label: {
                        Image(systemName: live.mouseMode ? "cursorarrow" : "hand.point.up.left")
                            .contentTransition(.symbolEffect(.replace))
                    }
                    .buttonStyle(ScreenRailStyle())
                    .accessibilityLabel(live.mouseMode ? "Mouse mode" : "Touch mode")
                    .accessibilityIdentifier("screen.rail.mode")
                }
                Button {
                    Haptics.selection()
                    onKeyboard()
                } label: {
                    Image(systemName: keysUp ? "keyboard.chevron.compact.down" : "keyboard")
                        .contentTransition(.symbolEffect(.replace))
                }
                .buttonStyle(ScreenRailStyle())
                .disabled(!live.bound)
                .accessibilityLabel(keysUp ? "Hide keys" : "Show keys")
                .accessibilityIdentifier("screen.rail.keyboard")
            }
            .quickGlass(Capsule())

            apps

            VStack(spacing: 0) {
                Button {
                    Haptics.impact(.light)
                    live.pastePhoneClipboard()
                } label: {
                    Image(systemName: "doc.on.clipboard")
                }
                .buttonStyle(ScreenRailStyle())
                .disabled(!live.bound)
                .accessibilityLabel("Paste this device's clipboard on the computer")
                if live.windowsSupported {
                    Button {
                        Haptics.selection()
                        live.openTargetPicker(on: .fullScreen)
                    } label: {
                        Image(systemName: "rectangle.on.rectangle")
                    }
                    .buttonStyle(ScreenRailStyle())
                    .accessibilityLabel("Control")
                    .accessibilityIdentifier("screen.rail.display")
                } else if live.displays.count > 1 {
                    ScreenDisplayMenu(live: live, side: ScreenRailMetrics.button)
                }
                more()
            }
            .quickGlass(Capsule())
        }
        .frame(width: ScreenRailMetrics.width)
        .animation(.spring(duration: 0.3, bounce: 0.12), value: appsOpen)
        .task {
            // The apps follow the computer while the rail is up, as the
            // row's do: a light list every two seconds.
            while !Task.isCancelled {
                live.requestOrbWindows()
                try? await Task.sleep(for: .seconds(2))
            }
        }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("screen.rail")
    }

    private var appList: [ScreenWindowChoice] {
        ScreenLaptopDeck.apps(live.windowChoices, count: 12)
    }

    /// The app in front; open, the computer's apps down a column of their
    /// own and a button for every window (the wall).
    @ViewBuilder private var apps: some View {
        let list = appList
        if let front = list.first {
            VStack(spacing: 6) {
                if appsOpen {
                    ForEach(list) { c in
                        Button {
                            Haptics.selection()
                            live.open(dockApp: c)
                            appsOpen = false
                        } label: {
                            ScreenAppIcon(choice: c, side: 34)
                        }
                        .buttonStyle(ScreenRailStyle(height: 40))
                        .accessibilityLabel(c.app)
                        .transition(.opacity.combined(with: .scale(scale: 0.9)))
                    }
                    if live.windowOrbSupported {
                        Button {
                            Haptics.selection()
                            appsOpen = false
                            live.openWindowWall()
                        } label: {
                            Image(systemName: "square.grid.3x3")
                        }
                        .buttonStyle(ScreenRailStyle())
                        .accessibilityLabel("All Windows")
                    }
                    Button {
                        Haptics.selection()
                        appsOpen = false
                    } label: {
                        Image(systemName: "xmark")
                    }
                    .buttonStyle(ScreenRailStyle())
                    .accessibilityLabel("Close")
                } else {
                    Button {
                        Haptics.selection()
                        appsOpen = true
                        live.requestOrbWindows()
                    } label: {
                        ScreenAppIcon(choice: front, side: 34)
                    }
                    .buttonStyle(ScreenRailStyle(height: 50))
                    .accessibilityLabel(String(localized: "Apps, \(front.app) in front"))
                }
            }
            .padding(.vertical, appsOpen ? 6 : 0)
            .quickGlass(RoundedRectangle(cornerRadius: 25, style: .continuous))
            .accessibilityIdentifier("screen.rail.apps")
        }
    }
}

/// A rail button: its glyph on the capsule's glass, a press dims it and
/// lights the glass under it.
struct ScreenRailStyle: ButtonStyle {
    var height: CGFloat = ScreenRailMetrics.button
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.body.weight(.semibold))
            .foregroundStyle(enabled ? Theme.Text.primary : Theme.Text.tertiary)
            .frame(width: ScreenRailMetrics.width, height: height)
            .contentShape(Rectangle())
            .background {
                Circle()
                    .fill(Color.white.opacity(configuration.isPressed ? 0.22 : 0))
                    .padding(4)
            }
            .scaleEffect(configuration.isPressed ? 0.94 : 1)
            .animation(configuration.isPressed ? nil : .timingCurve(0.23, 1, 0.32, 1, duration: 0.16), value: configuration.isPressed)
    }
}
