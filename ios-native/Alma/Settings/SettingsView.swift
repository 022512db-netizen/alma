// Phone settings are deliberately small: everything else belongs to the Mac.

import SwiftUI

struct SettingsView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    @AppStorage("appearance") private var appearance = "system"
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

extension Bundle {
    var versionString: String {
        let v = infoDictionary?["CFBundleShortVersionString"] as? String ?? "?"
        let b = infoDictionary?["CFBundleVersion"] as? String ?? "?"
        return "\(v) (\(b))"
    }
}
