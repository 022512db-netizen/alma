// Today: what came of everything Alma did on the user's behalf — routines,
// work handed to her, routed messages, herdr chats — one row a run, not a
// message, so a day's output reads at a glance instead of by scrolling the
// conversation back. What waits for the user comes first; the runs that
// had nothing to say fold into one row at the end. A row opens the message
// it left in the conversation. The Mac's /api/personal/today answers it all
// in one request (server-go/internal/personal/today.go).

import SwiftUI

struct PersonalTodayRow: Identifiable, Equatable, Sendable {
    let id: String
    let kind: String
    let title: String
    let status: String
    let summary: String
    let at: Date?
    let messageId: String?
    /// The conversation the message is in (the main one), when the Mac found it there.
    let threadId: String?
    let runThreadId: String?
    let herdrPaneId: String?
    let files: [EndResource]

    init?(_ j: JSONValue) {
        guard let id = j["id"]?.string else { return nil }
        func text(_ k: String) -> String? { j[k]?.string.flatMap { $0.isEmpty ? nil : $0 } }
        self.id = id
        kind = text("kind") ?? "routine"
        title = text("title") ?? ""
        status = text("status") ?? "done"
        summary = text("summary") ?? ""
        at = text("at").flatMap(PersonalDates.parse)
        messageId = text("messageId")
        threadId = text("threadId")
        runThreadId = text("runThreadId")
        herdrPaneId = text("herdrPaneId")
        files = (j["files"]?.array ?? []).compactMap { f in
            var o = f.object ?? [:]
            o["type"] = "file"
            return EndResource(.object(o))
        }
    }

    var symbol: String {
        switch kind {
        case "dispatch": "paperplane"
        case "inbound": "envelope"
        case "approval": "hand.raised"
        case "herdr": "terminal"
        default: "alarm"
        }
    }

    var kindLabel: String {
        switch kind {
        case "dispatch": String(localized: "Dispatched")
        case "inbound": String(localized: "Message")
        case "approval": String(localized: "Needs your OK")
        case "herdr": String(localized: "Needs input")
        default: String(localized: "Routine")
        }
    }

    /// What waits on the user says so in its colour; a finished run is quiet.
    var statusLabel: String? {
        switch status {
        case "failed": String(localized: "Failed")
        case "pending": String(localized: "Needs your OK")
        case "blocked": String(localized: "Needs input")
        case "waiting": String(localized: "Waiting for you")
        default: nil
        }
    }

    var tint: Color {
        switch status {
        case "failed": Theme.Personal.red
        case "pending", "blocked", "waiting": Theme.Personal.amber
        default: Theme.Personal.muted
        }
    }
}

struct PersonalToday: Equatable, Sendable {
    var running = 0
    var attention: [PersonalTodayRow] = []
    var items: [PersonalTodayRow] = []
    var quiet: [PersonalTodayRow] = []

    init() {}

    init(_ j: JSONValue?) {
        running = j?["running"]?.int ?? 0
        attention = (j?["attention"]?.array ?? []).compactMap(PersonalTodayRow.init)
        items = (j?["items"]?.array ?? []).compactMap(PersonalTodayRow.init)
        quiet = (j?["quiet"]?.array ?? []).compactMap(PersonalTodayRow.init)
    }

    var isEmpty: Bool { attention.isEmpty && items.isEmpty }
}

extension AlmaAPI {
    /// `days` whole days ending with `date` (the phone's own day). nil when
    /// the Mac's Alma predates the page (404).
    func personalToday(date: Date, days: Int) async throws -> PersonalToday? {
        let tz = TimeZone.current.secondsFromGMT(for: date) / 60
        let r = try await backend.get("/api/personal/today" + Self.query([
            ("date", TodaySpan.day(date)), ("days", String(days)), ("tz", String(tz)),
        ]))
        if r.status == 404 { return nil }
        return PersonalToday(try check(r).json)
    }
}

enum TodaySpan: Hashable, CaseIterable {
    case today, yesterday, earlier

    /// The last day it covers, and how many days back from there.
    func window(now: Date = .now) -> (date: Date, days: Int) {
        let cal = Calendar.current
        switch self {
        case .today: return (now, 1)
        case .yesterday: return (cal.date(byAdding: .day, value: -1, to: now) ?? now, 1)
        case .earlier: return (cal.date(byAdding: .day, value: -2, to: now) ?? now, 7)
        }
    }

    var title: String {
        switch self {
        case .today: String(localized: "Today")
        case .yesterday: String(localized: "Yesterday")
        case .earlier: String(localized: "Earlier")
        }
    }

    var empty: LocalizedStringKey {
        switch self {
        case .today: "Nothing yet today"
        case .yesterday: "Nothing yesterday"
        case .earlier: "Nothing in these days"
        }
    }

    static func day(_ d: Date) -> String {
        let c = Calendar.current.dateComponents([.year, .month, .day], from: d)
        return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
    }
}

@MainActor @Observable
final class PersonalTodayModel {
    var span: TodaySpan = .today
    private(set) var pages: [TodaySpan: PersonalToday] = [:]
    var needsMacUpdate = false
    var error: String?

    var page: PersonalToday? { pages[span] }

    func load(_ api: AlmaAPI?) async {
        guard let api else { return }
        let span = self.span
        let w = span.window()
        do {
            if let page = try await api.personalToday(date: w.date, days: w.days) {
                pages[span] = page
                needsMacUpdate = false
            } else {
                needsMacUpdate = true
            }
            error = nil
        } catch {
            if pages[span] == nil { self.error = error.localizedDescription }
        }
    }

    #if DEBUG
    func devSeed(_ page: PersonalToday) {
        pages = [.today: page]
    }
    #endif
}

struct TodayView: View {
    @AppEnvironment private var app
    let model: PersonalTodayModel
    var open: (PersonalTodayRow) -> Void
    @State private var showQuiet = false
    @Namespace private var chip

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                spanSwitch
                content
            }
            .padding(.horizontal, Theme.Spacing.gutter)
            .padding(.top, 12)
            .padding(.bottom, 32)
            .frame(maxWidth: Theme.Spacing.readable)
            .frame(maxWidth: .infinity)
            .animation(Motion.snappy, value: model.page)
            .animation(Motion.snappy, value: showQuiet)
        }
        .scrollIndicators(.hidden)
        .refreshable { await model.load(app.api) }
        // A run starting, waiting or ending ticks personalTick: the page follows.
        .task(id: LoadKey(span: model.span, online: app.status.isOnline, tick: app.personalTick)) {
            #if DEBUG
            if ProcessInfo.processInfo.environment["ALMA_DEV_TODAY"] != nil { return }
            #endif
            guard app.status.isOnline else { return }
            await model.load(app.api)
        }
        .onChange(of: model.span) { _, _ in showQuiet = false }
    }

    private struct LoadKey: Equatable { let span: TodaySpan; let online: Bool; let tick: Int }

    /// Today | Yesterday | Earlier: the tab switch's capsule, the full width.
    private var spanSwitch: some View {
        HStack(spacing: 2) {
            ForEach(TodaySpan.allCases, id: \.self) { s in
                let on = model.span == s
                Button {
                    guard !on else { return }
                    Haptics.selection()
                    withAnimation(Motion.snappy) { model.span = s }
                } label: {
                    Text(s.title)
                        .font(.system(size: 14, weight: on ? .semibold : .medium))
                        .foregroundStyle(on ? Theme.Personal.ink : Theme.Personal.muted)
                        .frame(maxWidth: .infinity)
                        .frame(height: 30)
                        .background {
                            if on {
                                Capsule().fill(Theme.Personal.chip)
                                    .shadow(color: Theme.Personal.shadowNear.opacity(2), radius: 1.5, y: 1)
                                    .matchedGeometryEffect(id: "chip", in: chip)
                            }
                        }
                        .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(2)
        .personalGlass(Capsule())
    }

    @ViewBuilder
    private var content: some View {
        if model.needsMacUpdate {
            empty("arrow.down.circle", Text("Update Alma on your Mac"))
        } else if let page = model.page {
            if !page.attention.isEmpty {
                section(title: Text("Needs you"), rows: page.attention)
            }
            if page.isEmpty {
                empty("sun.max", Text(model.span.empty))
            } else if model.span == .earlier {
                ForEach(Self.byDay(page.items), id: \.day) { group in
                    section(title: Text(group.day.formatted(.dateTime.month().day().weekday())), rows: group.rows)
                }
            } else if !page.items.isEmpty {
                card(page.items)
            }
            if !page.quiet.isEmpty { quiet(page.quiet) }
        } else if let error = model.error {
            empty("wifi.exclamationmark", Text(verbatim: error))
        } else {
            ForEach(0..<3, id: \.self) { _ in
                RoundedRectangle(cornerRadius: 22, style: .continuous)
                    .fill(Theme.Personal.glassLight)
                    .frame(height: 64)
            }
        }
    }

    private static func byDay(_ rows: [PersonalTodayRow]) -> [(day: Date, rows: [PersonalTodayRow])] {
        var out: [(day: Date, rows: [PersonalTodayRow])] = []
        for r in rows {
            let day = Calendar.current.startOfDay(for: r.at ?? .distantPast)
            if let i = out.firstIndex(where: { $0.day == day }) { out[i].rows.append(r) } else { out.append((day, [r])) }
        }
        return out
    }

    private func empty(_ symbol: String, _ title: Text) -> some View {
        VStack(spacing: 10) {
            Image(systemName: symbol)
                .font(.system(size: 28, weight: .regular))
                .foregroundStyle(Theme.Personal.mutedOnPage.opacity(0.7))
            title
                .font(.system(size: 16, weight: .medium))
                .foregroundStyle(Theme.Personal.mutedOnPage)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(.top, 72)
        .padding(.bottom, 40)
    }

    private func section(title: Text, rows: [PersonalTodayRow]) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            title
                .font(.system(size: 13, weight: .medium))
                .foregroundStyle(Theme.Personal.mutedOnPage)
                .padding(.leading, 4)
            card(rows)
        }
    }

    private func card(_ rows: [PersonalTodayRow], dim: Bool = false) -> some View {
        VStack(spacing: 0) {
            ForEach(Array(rows.enumerated()), id: \.element.id) { i, row in
                TodayRowView(row: row, dim: dim) { open(row) }
                    .overlay(alignment: .bottom) {
                        if i < rows.count - 1 { Rectangle().fill(Theme.Personal.hairline).frame(height: 0.5).padding(.leading, 40) }
                    }
            }
        }
        .padding(.horizontal, 14)
        .personalGlass(RoundedRectangle(cornerRadius: 22, style: .continuous))
    }

    /// "3 more with nothing to report": the quiet runs, one tap away.
    private func quiet(_ rows: [PersonalTodayRow]) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                Haptics.selection()
                showQuiet.toggle()
            } label: {
                HStack(spacing: 6) {
                    Text("\(rows.count) more with nothing to report")
                        .font(.system(size: 14, weight: .medium))
                    Image(systemName: "chevron.down")
                        .font(.system(size: 11, weight: .semibold))
                        .rotationEffect(.degrees(showQuiet ? 180 : 0))
                }
                .foregroundStyle(Theme.Personal.mutedOnPage)
                .padding(.horizontal, 4)
                .frame(minHeight: 36)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityAddTraits(showQuiet ? .isSelected : [])
            if showQuiet {
                card(rows, dim: true)
                    .transition(.opacity.combined(with: .offset(y: -6)))
            }
        }
    }
}

/// One run: what it was, when it ended, the first line of what it said, and
/// the files it sent.
private struct TodayRowView: View {
    let row: PersonalTodayRow
    var dim = false
    let open: () -> Void

    private var opens: Bool { row.messageId != nil || row.herdrPaneId != nil || row.runThreadId != nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                guard opens else { return }
                open()
            } label: {
                HStack(alignment: .top, spacing: 10) {
                    Image(systemName: row.symbol)
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(row.statusLabel == nil ? Theme.Personal.muted : row.tint)
                        .frame(width: 28, height: 28)
                        .background((row.statusLabel == nil ? Theme.Personal.well : row.tint.opacity(0.16)), in: Circle())
                    VStack(alignment: .leading, spacing: 3) {
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            Text(row.title.isEmpty ? row.kindLabel : row.title)
                                .font(.system(size: 15, weight: .medium))
                                .foregroundStyle(Theme.Personal.ink)
                                .lineLimit(1)
                                .truncationMode(.tail)
                                .frame(maxWidth: .infinity, alignment: .leading)
                            if let label = row.statusLabel {
                                Text(label)
                                    .font(.system(size: 12, weight: .semibold))
                                    .foregroundStyle(row.tint)
                                    .lineLimit(1)
                                    .layoutPriority(1)
                            }
                            if let at = row.at {
                                Text(at.formatted(date: .omitted, time: .shortened))
                                    .font(.system(size: 13).monospacedDigit())
                                    .foregroundStyle(Theme.Personal.muted)
                                    .lineLimit(1)
                                    .layoutPriority(1)
                            }
                        }
                        if !row.summary.isEmpty || row.files.isEmpty {
                            Text(row.summary.isEmpty ? row.kindLabel : row.summary)
                                .font(.system(size: 14))
                                .foregroundStyle(Theme.Personal.muted)
                                .lineLimit(1)
                                .truncationMode(.tail)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        }
                    }
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.pressableRow)
            .disabled(!opens)
            if !row.files.isEmpty { files }
        }
        .padding(.vertical, 11)
        .opacity(dim ? 0.62 : 1)
    }

    /// Up to three, the rest as "+N": a row stays a row.
    private var files: some View {
        let shown = row.files.prefix(3)
        return ViewThatFits(in: .horizontal) {
            chips(Array(shown), more: row.files.count - shown.count)
            chips(Array(shown.prefix(2)), more: row.files.count - min(2, shown.count))
            chips(Array(shown.prefix(1)), more: row.files.count - 1)
        }
        .padding(.leading, 38)
    }

    private func chips(_ list: [EndResource], more: Int) -> some View {
        HStack(spacing: 6) {
            ForEach(list) { f in
                if let route = f.route {
                    SentFileCard(name: f.name, route: route, compact: true)
                }
            }
            if more > 0 {
                Text("+\(more)")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(Theme.Personal.muted)
                    .padding(.horizontal, 8)
                    .frame(height: 28)
                    .background(Theme.Personal.well, in: Capsule())
            }
        }
        .fixedSize()
    }
}
