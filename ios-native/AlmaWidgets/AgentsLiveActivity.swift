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
                .activityBackgroundTint(Color.black.opacity(0.55))
                .activitySystemActionForegroundColor(.white)
        } dynamicIsland: { context in
            let s = context.state
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    StatusMark(state: s).font(.title2).padding(.leading, 4)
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
                StatusMark(state: s)
            } compactTrailing: {
                Text("\(s.blocked > 0 ? s.blocked : s.working)")
                    .font(.caption.weight(.semibold).monospacedDigit())
                    .foregroundStyle(s.tint)
            } minimal: {
                StatusMark(state: s)
            }
        }
    }
}

private struct LockScreenView: View {
    let state: AgentsActivityAttributes.ContentState

    var body: some View {
        HStack(spacing: 12) {
            StatusMark(state: state).font(.title2)
            VStack(alignment: .leading, spacing: 2) {
                Text(state.headline).font(.headline).lineLimit(1)
                Text(state.detail).font(.subheadline).foregroundStyle(.secondary).lineLimit(2)
            }
            Spacer(minLength: 8)
            Counts(state: state)
        }
        .foregroundStyle(.white)
        .padding(16)
    }
}

private struct StatusMark: View {
    let state: AgentsActivityAttributes.ContentState

    var body: some View {
        Image(systemName: !state.active ? "checkmark.circle.fill" : state.blocked > 0 ? "hand.raised.fill" : "sparkles")
            .foregroundStyle(state.tint)
            .symbolEffect(.pulse, isActive: state.blocked == 0 && state.working > 0)
    }
}

private struct Counts: View {
    let state: AgentsActivityAttributes.ContentState

    var body: some View {
        VStack(alignment: .trailing, spacing: 2) {
            if state.blocked > 0 {
                Text("\(state.blocked) waiting").foregroundStyle(.orange)
            }
            if state.working > 0 {
                Text("\(state.working) working").foregroundStyle(.secondary)
            }
        }
        .font(.caption.weight(.medium).monospacedDigit())
    }
}

extension AgentsActivityAttributes.ContentState {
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
