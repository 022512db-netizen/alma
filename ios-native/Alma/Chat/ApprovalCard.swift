// A tool call waiting on the user's OK (a Bash command, say), answered
// from the phone: Deny, Always Allow, Allow. Shown under the step that
// asked, while the server still holds the request; afterwards the step's
// own row says what happened.

import SwiftUI

struct ApprovalCards: View {
    let parts: [Part]
    @AppEnvironment private var app

    var body: some View {
        if let a = app.pendingApproval(forToolCalls: parts.compactMap(\.toolCallId)) {
            ApprovalCard(request: a)
        }
    }
}

struct ApprovalCard: View {
    let request: PendingApproval
    @AppEnvironment private var app
    @State private var sending = false

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Image(systemName: "hand.raised.fill").foregroundStyle(request.danger ? Theme.Text.destructive : .orange)
                // The server words it in English; a known title reads in the app's language.
                Text(LocalizedStringKey(request.title.isEmpty ? "Allow Bash Command?" : request.title))
                    .font(.subheadline.weight(.semibold))
            }
            if let c = request.command, !c.isEmpty {
                Text(c)
                    .font(.system(.footnote, design: .monospaced))
                    .lineLimit(6)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(10)
                    .background(Theme.Text.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
            }
            if let d = request.description, !d.isEmpty {
                Text(d).font(.footnote).foregroundStyle(Theme.Text.secondary)
            }
            HStack(spacing: 8) {
                button("Deny", action: "deny", filled: false)
                button("Always Allow", action: "allow_always", filled: false)
                button("Allow", action: "allow_once", filled: true)
            }
            .disabled(sending)
            Button {
                guard !sending else { return }
                sending = true
                Haptics.impact(.light)
                Task {
                    await app.approveAllTools(request)
                    sending = false
                }
            } label: {
                Text("Run every tool without asking from now on")
                    .font(.footnote)
                    .foregroundStyle(Theme.Text.secondary)
                    .frame(maxWidth: .infinity, alignment: .trailing)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(sending)
        }
        .padding(14)
        .background(Theme.Surface.code, in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(Color.orange.opacity(0.35), lineWidth: 1))
    }

    private func button(_ title: LocalizedStringKey, action: String, filled: Bool) -> some View {
        Button {
            guard !sending else { return }
            sending = true
            Haptics.impact(.light)
            Task {
                await app.answerApproval(request, action: action)
                sending = false
            }
        } label: {
            Text(title)
                .lineLimit(1)
                .minimumScaleFactor(0.85)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(filled ? Theme.Surface.background : Theme.Text.primary)
                .frame(maxWidth: .infinity)
                .frame(height: 38)
                .background(filled ? AnyShapeStyle(Theme.Text.primary) : AnyShapeStyle(Theme.Text.primary.opacity(0.08)), in: Capsule())
                .contentShape(Capsule())
        }
        .buttonStyle(.pressable)
    }
}
