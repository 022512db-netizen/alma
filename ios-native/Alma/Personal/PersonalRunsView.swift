// What Alma is working on right now: the personal agent's background runs
// (routines, work dispatched from the chat, herdr tasks it follows),
// opened from the Duo rail. The list is the Mac's /api/personal/runs; it is
// reloaded when the Mac says the personal agent's state changed
// (`personal_state_changed`, sent whenever a run starts, waits or ends),
// so nothing here polls.

import SwiftUI

@MainActor @Observable
final class PersonalRunsModel {
    var runs: [BackgroundRun] = []
    /// The first answer is in (an empty list then means nothing ran).
    var loaded = false
    /// The Mac's Alma predates the personal agent.
    var needsMacUpdate = false

    /// Running, or stopped to wait for the user: what the badge counts.
    var active: [BackgroundRun] { runs.filter { $0.status == .running || $0.status == .waiting } }
    var recent: [BackgroundRun] { runs.filter { $0.status != .running && $0.status != .waiting } }
    var anyWaiting: Bool { runs.contains { $0.status == .waiting } }

    func load(_ api: AlmaAPI?) async {
        guard let api else { return }
        do {
            let a = try await api.personalActivity(limit: 50)
            runs = a.runs
            needsMacUpdate = false
            loaded = true
        } catch let e as APIError where e.status == 404 {
            runs = []
            needsMacUpdate = true
            loaded = true
        } catch {
            // Keep what is shown; the next state change tries again.
        }
    }
}

/// The rail's symbol, with a dot drawn in while runs are in progress (teal,
/// amber when one waits for the user). The rail turns only a plain image into
/// a bar item: a composed view (symbol + overlay) is dropped below the
/// composer, and it draws no `.badge`. So the dot is painted into the image,
/// in the colors of the current appearance.
enum PersonalRunsGlyph {
    static let symbol = "timelapse"

    @MainActor
    static func image(_ model: PersonalRunsModel, scheme: ColorScheme) -> Image {
        guard !model.active.isEmpty else { return Image(systemName: symbol) }
        let traits = UITraitCollection(userInterfaceStyle: scheme == .dark ? .dark : .light)
        let dot = UIColor(model.anyWaiting ? Theme.Personal.amber : Theme.Personal.teal).resolvedColor(with: traits)
        let ink = UIColor.label.resolvedColor(with: traits)
        let cfg = UIImage.SymbolConfiguration(pointSize: pointSize, weight: .regular)
        guard let sym = UIImage(systemName: symbol, withConfiguration: cfg) else { return Image(systemName: symbol) }
        let size = sym.size
        let d = (size.width * 0.36).rounded()
        let img = UIGraphicsImageRenderer(size: size).image { ctx in
            sym.withTintColor(ink, renderingMode: .alwaysOriginal).draw(at: .zero)
            let r = CGRect(x: size.width - d, y: 0, width: d, height: d)
            // A gap around the dot so it reads as a badge, not a blot.
            ctx.cgContext.setBlendMode(.clear)
            ctx.cgContext.fillEllipse(in: r.insetBy(dx: -1.5, dy: -1.5))
            ctx.cgContext.setBlendMode(.normal)
            dot.setFill()
            ctx.cgContext.fillEllipse(in: r)
        }
        return Image(uiImage: img.withRenderingMode(.alwaysOriginal))
    }

    /// The bar's symbol size, so the dotted image matches its neighbours.
    static let pointSize: CGFloat = 22
}

struct PersonalRunsSheet: View {
    @Environment(AppModel.self) private var app
    @Environment(\.dismiss) private var dismiss
    let model: PersonalRunsModel

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 18) {
                    if !model.loaded {
                        ProgressView().tint(Theme.Personal.muted).frame(maxWidth: .infinity).padding(.top, 60)
                    } else if model.needsMacUpdate {
                        empty("arrow.down.circle", "Update Alma on your Mac",
                              "Background runs show here with Alma v0.4.408 or later on your Mac.")
                    } else {
                        if model.active.isEmpty {
                            empty("checkmark.circle", "Nothing running", "Routines and work you hand to Alma show here while they run.")
                        } else {
                            section("In progress", model.active)
                        }
                        if !model.recent.isEmpty { section("Recent", Array(model.recent.prefix(30))) }
                    }
                }
                .padding(.horizontal, Theme.Spacing.gutter)
                .padding(.bottom, 24)
            }
            .refreshable { await model.load(app.api) }
            .background(Theme.Personal.page.ignoresSafeArea())
            .navigationTitle("Running Tasks")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
        }
    }

    private func empty(_ symbol: String, _ title: LocalizedStringKey, _ text: LocalizedStringKey) -> some View {
        VStack(spacing: 8) {
            Image(systemName: symbol).font(.system(size: 28, weight: .regular)).foregroundStyle(Theme.Personal.muted)
            Text(title).font(.system(size: 16, weight: .semibold)).foregroundStyle(Theme.Personal.ink)
            Text(text).font(.system(size: 13)).foregroundStyle(Theme.Personal.muted).multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 28)
        .padding(.horizontal, 16)
    }

    private func section(_ title: LocalizedStringKey, _ runs: [BackgroundRun]) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.system(size: 13, weight: .medium)).foregroundStyle(Theme.Personal.mutedOnPage)
                .padding(.leading, 4)
            VStack(spacing: 0) {
                ForEach(Array(runs.enumerated()), id: \.element.id) { i, run in
                    row(run)
                        .overlay(alignment: .bottom) {
                            if i < runs.count - 1 { Rectangle().fill(Theme.Personal.hairline).frame(height: 0.5) }
                        }
                }
            }
            .padding(.horizontal, 14)
            .personalGlass(RoundedRectangle(cornerRadius: 22, style: .continuous))
        }
    }

    private func row(_ run: BackgroundRun) -> some View {
        Button {
            guard let id = run.threadId else { return }
            Haptics.selection()
            dismiss()
            // Over the Alma page, so Back returns to it.
            app.open(threadId: id, push: true)
        } label: {
            HStack(alignment: .top, spacing: 10) {
                StatusDot(status: run.status).padding(.top, 5)
                VStack(alignment: .leading, spacing: 3) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(run.title)
                            .font(.system(size: 15, weight: .medium))
                            .foregroundStyle(Theme.Personal.ink)
                            .lineLimit(2)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Text(run.statusLabel)
                            .font(.system(size: 13, weight: .medium))
                            .foregroundStyle(StatusDot.tint(run.status))
                    }
                    Text(detail(run))
                        .font(.system(size: 13))
                        .foregroundStyle(Theme.Personal.muted)
                        .lineLimit(2)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                if run.threadId != nil {
                    Image(systemName: "chevron.right")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(Theme.Personal.muted)
                        .padding(.top, 4)
                }
            }
            .padding(.vertical, 11)
            .contentShape(Rectangle())
        }
        .buttonStyle(.pressableRow)
        .disabled(run.threadId == nil)
    }

    private func detail(_ run: BackgroundRun) -> String {
        var bits = [run.kindLabel]
        if let d = run.startedAt {
            bits.append(Calendar.current.isDateInToday(d)
                ? d.formatted(date: .omitted, time: .shortened)
                : d.formatted(date: .abbreviated, time: .shortened))
        }
        let head = bits.joined(separator: " · ")
        let live = run.status == .running || run.status == .waiting ? run.progress : nil
        if let text = run.error ?? run.summary ?? live, !text.isEmpty { return head + " — " + text }
        return head
    }
}

/// A run's state at a glance; a running one breathes.
private struct StatusDot: View {
    let status: BackgroundRun.Status
    @State private var breathe = false
    @Environment(\.accessibilityReduceMotion) private var still

    static func tint(_ s: BackgroundRun.Status) -> Color {
        switch s {
        case .running: Theme.Personal.teal
        case .waiting: Theme.Personal.amber
        case .failed: Theme.Text.destructive
        case .done, .skipped: Theme.Personal.muted
        }
    }

    var body: some View {
        Circle()
            .fill(Self.tint(status))
            .frame(width: 8, height: 8)
            .opacity(status == .running && breathe ? 0.35 : 1)
            .onAppear {
                guard status == .running, !still else { return }
                withAnimation(.easeInOut(duration: 0.9).repeatForever(autoreverses: true)) { breathe = true }
            }
            .accessibilityHidden(true)
    }
}
