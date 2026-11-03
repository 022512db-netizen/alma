// Routines: the Mac's scheduled jobs, as things Alma does for you on a
// clock. One frosted card each — what, when, how the last run went — and
// a switch. Making one is a sentence in the chat, so the page ends with
// that, not a form.

import SwiftUI

@MainActor @Observable
final class RoutinesModel {
    var routines: [Routine] = []
    var loaded = false
    var error: String?

    func load(_ api: AlmaAPI?) async {
        guard let api else { return }
        do {
            let list = try await api.routines()
            routines = list.sorted { a, b in
                if a.enabled != b.enabled { return a.enabled }
                return RoutineSchedule.sortKey(a) < RoutineSchedule.sortKey(b)
            }
            error = nil
        } catch {
            if !loaded { self.error = error.localizedDescription }
        }
        loaded = true
    }

    func set(_ r: Routine, enabled: Bool, api: AlmaAPI?) async {
        guard let api, let i = routines.firstIndex(where: { $0.id == r.id }) else { return }
        routines[i].enabled = enabled
        do {
            if let fresh = try await api.setRoutine(r.id, enabled: enabled), let j = routines.firstIndex(where: { $0.id == r.id }) {
                routines[j] = fresh
            }
        } catch {
            // The Mac said no: put the switch back where it is.
            if let j = routines.firstIndex(where: { $0.id == r.id }) { routines[j].enabled = !enabled }
            Haptics.notify(.error)
        }
    }

    func delete(_ r: Routine, api: AlmaAPI?) async {
        guard let api else { return }
        let before = routines
        routines.removeAll { $0.id == r.id }
        do { try await api.deleteRoutine(r.id) } catch { routines = before }
    }
}

struct RoutinesView: View {
    @Environment(AppModel.self) private var app
    @State private var model = RoutinesModel()
    @State private var activity = PersonalActivityModel()
    @State private var open: Routine?
    /// "New": the chat is where a routine is made.
    var onNew: () -> Void = {}

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                headline
                    .padding(.horizontal, 4)
                    .padding(.bottom, 18)
                PersonalActivitySection(model: activity)
                    .padding(.bottom, activity.available || activity.needsMacUpdate ? 18 : 0)
                if !model.loaded {
                    ForEach(0..<3, id: \.self) { _ in
                        RoundedRectangle(cornerRadius: 22, style: .continuous)
                            .fill(Theme.Personal.glassLight)
                            .frame(height: 76)
                            .padding(.bottom, 8)
                    }
                } else {
                    LazyVStack(spacing: 8) {
                        ForEach(model.routines) { r in
                            RoutineCard(routine: r) { on in
                                Haptics.selection()
                                Task { await model.set(r, enabled: on, api: app.api) }
                            } open: { open = r }
                        }
                    }
                }
                newCard.padding(.top, 14)
            }
            .padding(.horizontal, Theme.Spacing.gutter)
            .padding(.top, 12)
            .padding(.bottom, 32)
            .animation(Motion.snappy, value: model.routines)
            .animation(Motion.snappy, value: activity.approvals)
        }
        // Background runs move while this page is open; keep it current.
        .task(id: app.connectionGeneration) {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(15))
                if Task.isCancelled { break }
                await activity.load(app.api)
            }
        }
        .scrollIndicators(.hidden)
        .refreshable {
            async let routines: Void = model.load(app.api)
            async let personal: Void = activity.load(app.api)
            _ = await (routines, personal)
        }
        .task(id: app.connectionGeneration) {
            async let personal: Void = activity.load(app.api)
            await model.load(app.api)
            await personal
            #if DEBUG
            if ProcessInfo.processInfo.environment["ALMA_DEV_SCREEN"] == "routine" { open = model.routines.first }
            #endif
        }
        .sheet(item: $open) { r in
            RoutineDetailView(routine: r, model: model)
                .presentationDetents([.medium, .large])
                .presentationBackground(Theme.Personal.page)
        }
    }

    @ViewBuilder
    private var headline: some View {
        let on = model.routines.filter(\.enabled).count
        if let error = model.error {
            TwoTone(lead: "Routines aren't reachable.", rest: error)
        } else if model.loaded && model.routines.isEmpty {
            TwoTone(lead: "No routines yet.", rest: "Ask Alma to do something on a schedule and it shows up here.")
        } else if model.loaded {
            TwoTone(lead: on == 1 ? "1 routine." : "\(on) routines.",
                    rest: "Alma tells you in the chat when one is done.")
        } else {
            TwoTone(lead: "Routines", rest: "")
        }
    }

    private var newCard: some View {
        Button {
            Haptics.impact(.light)
            onNew()
        } label: {
            HStack(spacing: 8) {
                Text("New")
                    .font(.system(size: 15, weight: .semibold))
                    .foregroundStyle(Theme.Personal.ink)
                    .padding(.horizontal, 12)
                    .frame(height: 36)
                    .personalChip(RoundedRectangle(cornerRadius: 12, style: .continuous))
                Text("Or just say it in the chat")
                    .font(.system(size: 15))
                    .foregroundStyle(Theme.Personal.ink)
                    .lineLimit(1)
                    .minimumScaleFactor(0.85)
                Spacer(minLength: 0)
            }
            .padding(.leading, 9)
            .padding(.trailing, 14)
            .frame(height: 54)
            .personalGlass(RoundedRectangle(cornerRadius: 21, style: .continuous))
            .contentShape(RoundedRectangle(cornerRadius: 21, style: .continuous))
        }
        .buttonStyle(.pressable)
    }
}

private struct RoutineCard: View {
    let routine: Routine
    let toggle: @MainActor (Bool) -> Void
    let open: @MainActor () -> Void

    var body: some View {
        let look = RoutineLook.of(routine)
        HStack(spacing: 12) {
            Button(action: open) {
                HStack(spacing: 12) {
                    PersonalTile(symbol: look.symbol, tint: look.tint)
                        .saturation(routine.enabled ? 1 : 0.2)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(routine.name)
                            .font(.system(size: 16, weight: .semibold))
                            .foregroundStyle(Theme.Personal.ink)
                            .lineLimit(1)
                        Text(RoutineSchedule.line(routine))
                            .font(.system(size: 13).monospacedDigit())
                            .foregroundStyle(Theme.Personal.muted)
                            .lineLimit(1)
                    }
                    Spacer(minLength: 0)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.pressableRow)
            Toggle(routine.name, isOn: Binding(get: { routine.enabled }, set: toggle))
                .labelsHidden()
                .tint(Color(uiColor: .systemGreen))
        }
        .padding(.leading, 12)
        .padding(.trailing, 14)
        .frame(minHeight: 76)
        .personalGlass(RoundedRectangle(cornerRadius: 22, style: .continuous))
    }
}

/// What a routine is about, guessed from its name: a glyph and a colour,
/// so a list of them can be told apart at a glance.
enum RoutineLook {
    struct Look { let symbol: String; let tint: Color }

    static func of(_ r: Routine) -> Look {
        // The name decides; the prompt only when the name says nothing.
        if let look = match(r.name.lowercased()) { return look }
        if let look = match(String(r.prompt.prefix(80)).lowercased()) { return look }
        let palette = [Theme.Personal.blue, Theme.Personal.teal, Theme.Personal.violet, Theme.Personal.amber, Theme.Personal.coral]
        let h = r.id.unicodeScalars.reduce(0) { ($0 &* 31 &+ Int($1.value)) & 0xffff }
        return Look(symbol: r.kind == .every ? "arrow.clockwise" : "clock.fill", tint: palette[h % palette.count])
    }

    private static func match(_ n: String) -> Look? {
        func has(_ words: String...) -> Bool { words.contains { n.contains($0) } }
        if has("morning", "brief", "digest", "早", "汇总", "日报") { return Look(symbol: "sun.max.fill", tint: Theme.Personal.amber) }
        if has("memory", "sleep", "night", "记忆", "整理", "夜") { return Look(symbol: "moon.fill", tint: Theme.Personal.violet) }
        if has("depend", "update", "upgrade", "git", "pr ", "release", "build", "依赖", "发布") { return Look(symbol: "arrow.triangle.branch", tint: Theme.Personal.graphite) }
        if has("read", "article", "news", "rss", "读", "文章", "新闻") { return Look(symbol: "book.fill", tint: Theme.Personal.coral) }
        if has("bill", "invoice", "archive", "receipt", "账单", "归档", "发票") { return Look(symbol: "archivebox.fill", tint: Theme.Personal.teal) }
        if has("mail", "email", "inbox", "邮件") { return Look(symbol: "envelope.fill", tint: Theme.Personal.blue) }
        if has("calendar", "meeting", "日历", "会议") { return Look(symbol: "calendar", tint: Theme.Personal.red) }
        if has("flight", "travel", "trip", "机票", "出行") { return Look(symbol: "airplane", tint: Theme.Personal.navy) }
        return nil
    }
}

/// Cron and interval schedules, said the way a person would.
enum RoutineSchedule {
    private static let weekdays = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]

    static func describe(_ r: Routine) -> String {
        switch r.kind {
        case .every:
            return "Every " + interval(r.schedule)
        case .at:
            guard let d = PersonalDates.parse(r.schedule) else { return r.schedule }
            return d.formatted(.dateTime.month(.abbreviated).day().hour().minute())
        case .cron:
            return cron(r.schedule) ?? r.schedule
        }
    }

    /// "Daily 07:30 · Ran 2 hours ago", or "… · Paused".
    static func line(_ r: Routine) -> String {
        let when = describe(r)
        if !r.enabled { return when + " · Paused" }
        if let last = r.lastRunAt {
            return when + " · " + last.formatted(.relative(presentation: .named, unitsStyle: .abbreviated))
        }
        return when + " · Not run yet"
    }

    /// Enabled-first lists are then ordered by time of day.
    static func sortKey(_ r: Routine) -> String {
        guard r.kind == .cron else { return "9" + r.name }
        let f = r.schedule.split(separator: " ")
        guard f.count >= 2, let m = Int(f[0]), let h = Int(f[1]) else { return "8" + r.name }
        return String(format: "%d%02d%02d", f[4] == "*" && f[2] == "*" ? 0 : 1, h, m)
    }

    private static func interval(_ s: String) -> String {
        let n = s.dropLast()
        switch s.last {
        case "m": return n == "1" ? "minute" : "\(n) min"
        case "h": return n == "1" ? "hour" : "\(n) hours"
        case "d": return n == "1" ? "day" : "\(n) days"
        case "s": return "\(n) s"
        default: return s
        }
    }

    private static func cron(_ s: String) -> String? {
        let f = s.split(separator: " ").map(String.init)
        guard f.count == 5, let m = Int(f[0]) else { return nil }
        let (hour, dom, month, dow) = (f[1], f[2], f[3], f[4])
        if hour == "*" {
            return m == 0 ? "Hourly" : String(format: "Hourly at :%02d", m)
        }
        if hour.hasPrefix("*/"), let n = Int(hour.dropFirst(2)) { return "Every \(n) hours" }
        guard let h = Int(hour), month == "*" else { return nil }
        let time = String(format: "%02d:%02d", h, m)
        if dom == "*" && dow == "*" { return "Daily " + time }
        if dom == "*" {
            if dow == "1-5" { return "Weekdays " + time }
            if dow == "0,6" || dow == "6,0" { return "Weekends " + time }
            let days = dow.split(separator: ",").compactMap { Int($0) }.map { weekdays[$0 % 7] }
            guard !days.isEmpty else { return nil }
            return days.joined(separator: ", ") + " " + time
        }
        if dow == "*", let d = Int(dom) { return "Monthly, \(ordinal(d)) " + time }
        return nil
    }

    private static func ordinal(_ n: Int) -> String {
        let suffix: String
        switch (n % 10, n % 100) {
        case (1, let t) where t != 11: suffix = "st"
        case (2, let t) where t != 12: suffix = "nd"
        case (3, let t) where t != 13: suffix = "rd"
        default: suffix = "th"
        }
        return "\(n)\(suffix)"
    }
}

/// One routine: what it asks Alma, when, how its last runs went; run it
/// now or remove it.
private struct RoutineDetailView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    let routine: Routine
    let model: RoutinesModel
    @State private var runs: [RoutineRun] = []
    @State private var running = false
    @State private var confirmDelete = false

    var body: some View {
        let look = RoutineLook.of(routine)
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HStack(spacing: 12) {
                    PersonalTile(symbol: look.symbol, tint: look.tint)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(routine.name).font(.system(size: 20, weight: .semibold)).foregroundStyle(Theme.Personal.ink)
                        Text(RoutineSchedule.describe(routine)).font(.system(size: 14).monospacedDigit()).foregroundStyle(Theme.Personal.muted)
                    }
                }
                .padding(.top, 22)

                if !routine.prompt.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("What Alma does").font(.system(size: 13, weight: .medium)).foregroundStyle(Theme.Personal.muted)
                        Text(routine.prompt)
                            .font(.system(size: 15))
                            .foregroundStyle(Theme.Personal.ink)
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 10)
                            .background(Theme.Personal.well, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                    }
                    .padding(14)
                    .personalGlass(RoundedRectangle(cornerRadius: 24, style: .continuous))
                }

                if !runs.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("Recent runs").font(.system(size: 13, weight: .medium)).foregroundStyle(Theme.Personal.muted)
                        VStack(spacing: 0) {
                            ForEach(Array(runs.prefix(5).enumerated()), id: \.element.id) { i, run in
                                HStack(alignment: .firstTextBaseline, spacing: 12) {
                                    Text(run.startedAt?.formatted(.dateTime.month(.defaultDigits).day().hour(.twoDigits(amPM: .omitted)).minute()) ?? "—")
                                        .lineLimit(1)
                                        .font(.system(size: 13).monospacedDigit())
                                        .foregroundStyle(Theme.Personal.muted)
                                        .frame(width: 92, alignment: .leading)
                                    Text(run.error ?? run.result ?? (run.completedAt == nil ? "Running…" : "Done"))
                                        .font(.system(size: 15))
                                        .foregroundStyle(run.error == nil ? Theme.Personal.ink : Theme.Text.destructive)
                                        .lineLimit(2)
                                        .frame(maxWidth: .infinity, alignment: .leading)
                                }
                                .padding(.vertical, 9)
                                .overlay(alignment: .bottom) {
                                    if i < min(runs.count, 5) - 1 { Rectangle().fill(Theme.Personal.hairline).frame(height: 0.5) }
                                }
                            }
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 2)
                        .background(Theme.Personal.well, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                    }
                    .padding(14)
                    .personalGlass(RoundedRectangle(cornerRadius: 24, style: .continuous))
                }

                HStack(spacing: 8) {
                    Button {
                        Haptics.impact(.light)
                        running = true
                        Task {
                            try? await app.api?.runRoutineNow(routine.id)
                            running = false
                            await model.load(app.api)
                            dismiss()
                        }
                    } label: {
                        Group {
                            if running { ProgressView().tint(Theme.Personal.onPrimary) } else { Text("Run now") }
                        }
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(Theme.Personal.onPrimary)
                        .frame(maxWidth: .infinity)
                        .frame(height: 50)
                        .background(Theme.Personal.primary, in: Capsule())
                    }
                    .buttonStyle(.pressable)
                    .disabled(running || !app.status.isOnline)

                    Button(role: .destructive) { confirmDelete = true } label: {
                        Image(systemName: "trash")
                            .font(.system(size: 17, weight: .medium))
                            .foregroundStyle(Theme.Text.destructive)
                            .frame(width: 50, height: 50)
                            .personalGlass(Circle())
                    }
                    .buttonStyle(.pressable)
                    .accessibilityLabel("Delete routine")
                }
            }
            .padding(.horizontal, Theme.Spacing.gutter)
            .padding(.bottom, 24)
        }
        .task { runs = (try? await app.api?.routineRuns(routine.id)) ?? [] }
        .confirmationDialog("Delete “\(routine.name)”?", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete", role: .destructive) {
                Task { await model.delete(routine, api: app.api); dismiss() }
            }
        }
    }
}
