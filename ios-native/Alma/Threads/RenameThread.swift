import SwiftUI

/// The chat being renamed and the name being typed. Set both at once
/// (see `begin`) so the field opens already holding the current name.
struct RenameDraft {
    var threadId: String?
    var text = ""

    mutating func begin(_ id: String, title: String) {
        let t = title.trimmingCharacters(in: .whitespaces)
        text = t == ChatThread.untitled ? "" : t
        threadId = id
    }
}

/// Rename a chat: the one alert the list (long-press a row) and the chat
/// (long-press its title) both open. An empty name changes nothing.
private struct RenameThreadAlert: ViewModifier {
    @Environment(AppModel.self) private var app
    @Binding var draft: RenameDraft

    func body(content: Content) -> some View {
        content.alert(
            "Rename Chat",
            isPresented: Binding(get: { draft.threadId != nil }, set: { if !$0 { draft.threadId = nil } })
        ) {
            TextField("Title", text: $draft.text)
                .submitLabel(.done)
            Button("Cancel", role: .cancel) { draft.threadId = nil }
            Button("Rename") {
                guard let id = draft.threadId else { return }
                let name = draft.text
                draft.threadId = nil
                Haptics.selection()
                Task { await app.renameThread(id, to: name) }
            }
        }
    }
}

extension View {
    func renameThreadAlert(_ draft: Binding<RenameDraft>) -> some View {
        modifier(RenameThreadAlert(draft: draft))
    }
}
