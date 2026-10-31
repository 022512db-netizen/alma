// The agents' Live Activity on the lock screen and in the Dynamic Island.

import ActivityKit
import SwiftUI
import WidgetKit

@main
struct AlmaWidgets: WidgetBundle {
    var body: some Widget {
        AgentsLiveActivity()
    }
}

struct AgentsLiveActivity: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: AgentsActivityAttributes.self) { context in
            LockScreenView(state: context.state)
                .activityBackgroundTint(Color(white: 0.2, opacity: 0.35))
                .activitySystemActionForegroundColor(.white)
        } dynamicIsland: { context in
            let s = context.state
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    StatusMark(state: s, size: 40).padding(.leading, 4)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    Counts(state: s).padding(.trailing, 4)
                }
                DynamicIslandExpandedRegion(.center) {
                    Text(s.headline).font(.headline).lineLimit(1)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    Text(s.detail).font(.subheadline).foregroundStyle(.secondary).lineLimit(2)
                }
            } compactLeading: {
                StatusMark(state: s, size: 22)
            } compactTrailing: {
                Text("\(s.blocked > 0 ? s.blocked : s.working)")
                    .font(.caption.weight(.semibold).monospacedDigit())
                    .foregroundStyle(s.tint)
            } minimal: {
                StatusMark(state: s, size: 22)
            }
        }
    }
}

/// A small header, then the agents one per row: what each works on, and
/// how it stands.
private struct LockScreenView: View {
    let state: AgentsActivityAttributes.ContentState

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 6) {
                Image("AlmaMark")
                    .resizable()
                    .interpolation(.high)
                    .frame(width: 16, height: 16)
                    .clipShape(RoundedRectangle(cornerRadius: 4, style: .continuous))
                Text("Alma").font(.footnote.weight(.medium)).foregroundStyle(.secondary)
                Spacer(minLength: 8)
                Counts(state: state, compact: true)
            }
            ForEach(Array(state.rows.enumerated()), id: \.offset) { _, row in
                AgentRow(agent: row)
            }
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
    }
}

private struct AgentRow: View {
    let agent: AgentsActivityAttributes.ContentState.Agent

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: agent.symbol)
                .font(.system(size: 17, weight: .semibold))
                .foregroundStyle(agent.tint)
                .frame(width: 24)
            VStack(alignment: .leading, spacing: 1) {
                Text(agent.headline).font(.subheadline.weight(.semibold)).lineLimit(1)
                Text(agent.detail).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            }
            Spacer(minLength: 0)
        }
    }
}

/// Alma's own face, the way its notifications show it, with the state as a
/// badge on the corner: a raised hand waiting, a tick done, a dot at work.
private struct StatusMark: View {
    let state: AgentsActivityAttributes.ContentState
    var size: CGFloat = 38

    var body: some View {
        // The island clips whatever leaves the frame, so the badge's
        // overhang is room inside it: the icon gives up that corner.
        let overhang = size * 0.14
        Image("AlmaMark")
            .resizable()
            .interpolation(.high)
            .frame(width: size - overhang, height: size - overhang)
            .clipShape(RoundedRectangle(cornerRadius: (size - overhang) * 0.24, style: .continuous))
            .frame(width: size, height: size, alignment: .topLeading)
            .overlay(alignment: .bottomTrailing) { badge }
    }

    @ViewBuilder
    private var badge: some View {
        let d = max(10, size * 0.42)
        if !state.active || state.blocked > 0 {
            Image(systemName: state.active ? "hand.raised.fill" : "checkmark")
                .font(.system(size: d * 0.5, weight: .bold))
                .foregroundStyle(.white)
                .frame(width: d, height: d)
                .background(state.tint, in: Circle())
                .overlay(Circle().stroke(.black, lineWidth: 1.5))
        } else if state.working > 0 {
            Circle().fill(state.tint)
                .frame(width: d * 0.6, height: d * 0.6)
                .overlay(Circle().stroke(.black, lineWidth: 1.5))
        }
    }
}

private struct Counts: View {
    let state: AgentsActivityAttributes.ContentState
    var compact = false

    var body: some View {
        Group {
            if compact {
                HStack(spacing: 6) { lines }
            } else {
                VStack(alignment: .trailing, spacing: 2) { lines }
            }
        }
        .font(.caption.weight(.medium).monospacedDigit())
    }

    @ViewBuilder
    private var lines: some View {
        if state.blocked > 0 {
            Text("\(state.blocked) waiting").foregroundStyle(.orange)
        }
        if state.working > 0 {
            Text("\(state.working) working").foregroundStyle(.secondary)
        }
    }
}

extension AgentsActivityAttributes.ContentState.Agent {
    var symbol: String {
        switch status {
        case "blocked": "hand.raised.fill"
        case "working": "rays"
        default: "checkmark.circle.fill"
        }
    }

    var tint: Color {
        switch status {
        case "blocked": .orange
        case "working": .white
        default: .green
        }
    }

    var headline: String {
        if !title.isEmpty { return title }
        let who = [workspace, agent].filter { !$0.isEmpty }.joined(separator: " · ")
        return who.isEmpty ? "Agents" : who
    }

    var detail: String {
        let what = switch status {
        case "blocked": "Needs your input"
        case "working": "Working"
        default: "All done"
        }
        let who = [workspace, agent].filter { !$0.isEmpty }.joined(separator: " · ")
        return title.isEmpty || who.isEmpty ? what : "\(what) · \(who)"
    }
}

extension AgentsActivityAttributes.ContentState {
    /// What the lock screen lists; a Mac older than the list gives the one agent.
    var rows: [Agent] {
        if active, let agents, !agents.isEmpty { return agents }
        if !active { return [Agent(title: "", workspace: "", agent: "", status: "done")] }
        return [Agent(title: title, workspace: workspace, agent: agent, status: status)]
    }

    var tint: Color { !active ? .green : blocked > 0 ? .orange : .cyan }

    var headline: String {
        let who = [workspace, agent].filter { !$0.isEmpty }.joined(separator: " · ")
        return who.isEmpty ? "Agents" : who
    }

    var detail: String {
        let what = switch status {
        case "blocked": "Needs your input"
        case "working": "Working"
        default: "All done"
        }
        return title.isEmpty || !active ? what : "\(what) — \(title)"
    }
}
