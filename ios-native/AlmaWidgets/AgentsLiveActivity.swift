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

private struct LockScreenView: View {
    let state: AgentsActivityAttributes.ContentState

    var body: some View {
        HStack(spacing: 12) {
            StatusMark(state: state)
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
