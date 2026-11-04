// Under a notice the Mac's personal agent posted into the main
// conversation: open the run it is about, and, for a request that waits
// for the user's OK, Approve / Decline. Once decided, the Mac rewrites the
// notice's metadata and the buttons become a one-line status.

import SwiftUI

struct PersonalNoticeBar: View {
    @Environment(AppModel.self) private var app
    let notice: PersonalNotice
    @State private var busy = false
    @State private var failed: String?

    static func stripRunLink(_ text: String) -> String {
        text.replacing(try! Regex(#"\s*@\[[^\]\n]{1,200}\]\(alma://thread/[^\s()]+\)"#), with: "")
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                if notice.isPendingApproval {
                    pill("Approve", primary: true) { decide(true) }
                    pill("Decline", primary: false) { decide(false) }
                }
                if let id = notice.threadId {
                    pill(notice.type == "approval" ? "Open the run" : "Open", primary: false) {
                        Haptics.selection()
                        app.open(threadId: id, push: true)
                    }
                }
            }
            if let status = settled {
                Text(status).font(.footnote).foregroundStyle(Theme.Text.secondary)
            }
            if let failed {
                Text(failed).font(.footnote).foregroundStyle(Theme.Text.destructive)
            }
        }
    }

    private var settled: String? {
        guard notice.type == "approval", let s = notice.status, s != "pending" else { return nil }
        switch s {
        case "approved": return String(localized: "Approved. The run is continuing.")
        case "denied": return String(localized: "Declined.")
        default: return String(localized: "This request expired.")
        }
    }

    private func pill(_ title: LocalizedStringKey, primary: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(title)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(primary ? Theme.Personal.onPrimary : Theme.Text.primary)
                .padding(.horizontal, 14)
                .frame(height: 34)
                .background(primary ? AnyShapeStyle(Theme.Personal.primary) : AnyShapeStyle(Theme.Surface.code), in: Capsule())
        }
        .buttonStyle(.pressable)
        .disabled(busy || !app.status.isOnline)
    }

    private func decide(_ approve: Bool) {
        guard let id = notice.approvalId, let api = app.api else { return }
        Haptics.impact(.light)
        busy = true
        failed = nil
        Task {
            do { try await api.decidePersonal(id, approve: approve) } catch {
                failed = error.localizedDescription
                Haptics.notify(.error)
            }
            busy = false
        }
    }
}
