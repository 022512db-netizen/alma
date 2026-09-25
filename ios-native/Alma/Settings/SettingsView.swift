// Phone settings are deliberately small: everything else belongs to the Mac.

import SwiftUI

struct SettingsView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    @AppStorage("appearance") private var appearance = "system"
    @AppStorage(TerminalFont.defaultsKey) private var terminalFontRaw = TerminalFont.jetbrains.rawValue
    @AppStorage(TerminalScheme.defaultsKey) private var terminalSchemeRaw = "mac"
    @State private var confirmUnpair = false

    /// One sentence that says when the phone will hear from the Mac, and
    /// the one thing standing in the way when something does.
    private var notificationsFooter: String {
        switch app.notificationStatus {
        case .denied:
            "Alma can't tell you when a reply finishes or it has a question while you're away from your Mac."
        case .authorized, .provisional, .ephemeral:
            // A `where` clause would bind to the last pattern only, so branch inside.
            app.pushCapable == false
                ? "Notifications travel through Remote Access. Turn it on in Alma on your Mac (Settings → Remote Access) and pair again."
                : "Alma tells you when a reply finishes or it has a question, while you're away from your Mac."
        default:
            "Alma tells you when a reply finishes or it has a question, while you're away from your Mac."
        }
    }

    var body: some View {
        NavigationStack {
            List {
                Section("Your Mac") {
                    if let p = app.pairing {
                        LabeledContent("Host", value: p.link.host)
                        LabeledContent("Encryption", value: p.link.e2e ? "End-to-end" : "Transport only")
                        LabeledContent("Status") {
                            switch app.status {
                            case .online: Text("Connected").foregroundStyle(Theme.accent)
                            case .connecting: Text("Connecting…").foregroundStyle(.secondary)
                            case .offline(let m): Text(m).foregroundStyle(.orange).lineLimit(1)
                            case .unpaired: Text("Not paired")
                            }
                        }
                        LabeledContent("Paired", value: p.pairedAt.formatted(date: .abbreviated, time: .shortened))
                    }
                    Button("Forget this Mac", role: .destructive) { confirmUnpair = true }
                }
                Section {
                    switch app.notificationStatus {
                    case .authorized, .provisional, .ephemeral:
                        LabeledContent("Notifications", value: "On")
                        if app.pushCapable == false {
                            LabeledContent("Delivery") {
                                Text("Needs Remote Access").foregroundStyle(.orange)
                            }
                        }
                    case .denied:
                        LabeledContent("Notifications", value: "Off")
                        Button("Turn on in iOS Settings") { PushCenter.shared.openSystemSettings() }
                    default:
                        Button("Enable notifications") { Task { await app.requestNotifications() } }
                    }
                } header: {
                    Text("Notifications")
                } footer: {
                    Text(notificationsFooter)
                }
                Section("Appearance") {
                    Picker("Theme", selection: $appearance) {
                        Text("System").tag("system")
                        Text("Light").tag("light")
                        Text("Dark").tag("dark")
                    }
                    .pickerStyle(.segmented)
                }
                Section("Terminal") {
                    NavigationLink {
                        TerminalFontPicker()
                    } label: {
                        LabeledContent("Font", value: (TerminalFont(rawValue: terminalFontRaw) ?? .jetbrains).title)
                    }
                    NavigationLink {
                        TerminalSchemePicker()
                    } label: {
                        LabeledContent("Color scheme", value: TerminalScheme.title(of: .init(rawValue: terminalSchemeRaw)))
                    }
                }
                Section("About") {
                    LabeledContent("Version", value: Bundle.main.versionString)
                    LabeledContent("Models available", value: "\(app.models.count)")
                    NavigationLink("Connection log") { ConnectionLogView() }
                }
            }
            .scrollContentBackground(.hidden)
            .background(Theme.Surface.grouped)
            .listRowBackground(Theme.Surface.cell)
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
            .confirmationDialog("Forget this Mac?", isPresented: $confirmUnpair, titleVisibility: .visible) {
                Button("Forget", role: .destructive) { app.unpair(); dismiss() }
            } message: {
                Text("You'll need to scan the QR code again to reconnect.")
            }
        }
        .presentationDetents([.large])
        .task { await app.refreshNotificationStatus() }
        // The sheet is its own presentation: it has to state the scheme
        // itself to follow the switch it hosts.
        .preferredColorScheme(Appearance.scheme(appearance))
    }
}

/// The faces the Terminal tab can use, each previewed as a prompt line so
/// the Nerd Font glyphs are the thing being chosen.
private struct TerminalFontPicker: View {
    @AppStorage(TerminalFont.defaultsKey) private var raw = TerminalFont.jetbrains.rawValue
    private var selected: TerminalFont { TerminalFont(rawValue: raw) ?? .jetbrains }

    var body: some View {
        List {
            Section {
                ForEach(TerminalFont.allCases) { face in
                    Button {
                        Haptics.selection()
                        TerminalFont.current = face
                    } label: {
                        HStack(spacing: 12) {
                            VStack(alignment: .leading, spacing: 5) {
                                Text(face.title)
                                    .font(.body)
                                    .foregroundStyle(Theme.Text.primary)
                                Text(TerminalFont.sample)
                                    .font(Font(face.uiFont(size: 13)))
                                    .foregroundStyle(Theme.Text.secondary)
                                    .lineLimit(1)
                            }
                            Spacer(minLength: 8)
                            Image(systemName: "checkmark")
                                .font(.body.weight(.semibold))
                                .foregroundStyle(Theme.accent)
                                .opacity(face == selected ? 1 : 0)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            } footer: {
                Text("Every face has the Nerd Font symbols, so a prompt that draws icons on your Mac draws them here too.")
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.grouped)
        .listRowBackground(Theme.Surface.cell)
        .navigationTitle("Terminal Font")
        .navigationBarTitleDisplayMode(.inline)
    }
}

/// The palettes the Terminal tab can paint with: the Mac's own theme, Alma's
/// stock look, or any of the desktop's base46 themes.
private struct TerminalSchemePicker: View {
    @AppStorage(TerminalScheme.defaultsKey) private var raw = "mac"
    @Environment(\.colorScheme) private var colorScheme
    private var choice: TerminalScheme.Choice { TerminalScheme.Choice(rawValue: raw) }
    private var dark: Bool { colorScheme == .dark }

    var body: some View {
        List {
            Section {
                row(.mac, title: "Same as Mac", subtitle: macSubtitle,
                    preview: TerminalScheme.base46(named: dark ? TerminalScheme.macDarkTheme : TerminalScheme.macLightTheme) ?? .alma(dark: dark))
                row(.alma, title: "Alma", subtitle: "Follows the phone's appearance", preview: .alma(dark: dark))
            } footer: {
                Text("Same as Mac paints the theme the Mac has chosen for this appearance, so both terminals look alike.")
            }
            Section("Dark") {
                ForEach(TerminalScheme.darkSchemes) { scheme in
                    row(.scheme(scheme.id), title: scheme.title, subtitle: nil, preview: scheme)
                }
            }
            Section("Light") {
                ForEach(TerminalScheme.lightSchemes) { scheme in
                    row(.scheme(scheme.id), title: scheme.title, subtitle: nil, preview: scheme)
                }
            }
        }
        .scrollContentBackground(.hidden)
        .background(Theme.Surface.grouped)
        .listRowBackground(Theme.Surface.cell)
        .navigationTitle("Color Scheme")
        .navigationBarTitleDisplayMode(.inline)
    }

    private var macSubtitle: String {
        let name = dark ? TerminalScheme.macDarkTheme : TerminalScheme.macLightTheme
        guard let name else { return "The Mac uses Alma's stock look" }
        return TerminalScheme.base46(named: name)?.title ?? "The Mac's theme is not on the phone yet"
    }

    private func row(_ value: TerminalScheme.Choice, title: String, subtitle: String?, preview: TerminalScheme) -> some View {
        Button {
            Haptics.selection()
            TerminalScheme.choice = value
        } label: {
            HStack(spacing: 12) {
                SchemeSwatch(scheme: preview)
                VStack(alignment: .leading, spacing: 3) {
                    Text(title)
                        .font(.body)
                        .foregroundStyle(Theme.Text.primary)
                    if let subtitle {
                        Text(subtitle)
                            .font(.caption)
                            .foregroundStyle(Theme.Text.secondary)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 8)
                Image(systemName: "checkmark")
                    .font(.body.weight(.semibold))
                    .foregroundStyle(Theme.accent)
                    .opacity(choice == value ? 1 : 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// A scheme at a glance: its page with a prompt line and the six accents.
private struct SchemeSwatch: View {
    let scheme: TerminalScheme

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            Text("\u{276F} ls")
                .font(.system(size: 9, weight: .medium, design: .monospaced))
                .foregroundStyle(Color(uiColor: scheme.foregroundColor))
            HStack(spacing: 3) {
                ForEach(Array(scheme.accents.enumerated()), id: \.offset) { _, color in
                    Circle().fill(Color(uiColor: color)).frame(width: 6, height: 6)
                }
            }
        }
        .padding(.horizontal, 8)
        .frame(width: 66, height: 38, alignment: .leading)
        .background(Color(uiColor: scheme.backgroundColor), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.Surface.separator, lineWidth: 0.5))
    }
}

extension Bundle {
    var versionString: String {
        let v = infoDictionary?["CFBundleShortVersionString"] as? String ?? "?"
        let b = infoDictionary?["CFBundleVersion"] as? String ?? "?"
        return "\(v) (\(b))"
    }
}
