import SwiftUI

/// The wave a sent message sends up through the chat: from the top of the
/// composer, each row it reaches swells and settles as the ring passes, and
/// a soft light blooms where it left. The rows stay live under it (each is
/// its own layer effect), so the new message and the scroll to it are never
/// a frozen picture. Reduce Motion keeps only the light.
struct SendRipple: Equatable {
    /// Bumped on each send; zero never ran.
    var id = 0
    /// The top centre of the composer, in global space.
    var origin: CGPoint = .zero

    static let duration = 0.8
    static let amplitude: Float = 7
    static let frequency: Float = 90
    static let decay: Float = 10
    static let speed: Float = 2000
}

extension EnvironmentValues {
    @Entry var sendRipple = SendRipple()
}

extension View {
    /// Where the chat's rows are: sends `ripple` down to every row marked
    /// with `sendRippleRow()` and lights its origin.
    func sendRippleHost(_ ripple: SendRipple) -> some View {
        modifier(SendRippleHost(ripple: ripple))
    }

    /// One row the wave passes through. A row holding a UIKit view (a
    /// widget's web view, marked `holdsPlatformView()`) is left still: a
    /// layer effect draws one as a "no entry" sign.
    func sendRippleRow() -> some View {
        modifier(SendRippleRow())
    }

    /// Says a UIKit view is in here, so no layer effect is put over it.
    func holdsPlatformView() -> some View {
        preference(key: HoldsPlatformView.self, value: true)
    }
}

struct HoldsPlatformView: PreferenceKey {
    static let defaultValue = false
    static func reduce(value: inout Bool, nextValue: () -> Bool) { value = value || nextValue() }
}

private struct SendRippleHost: ViewModifier {
    let ripple: SendRipple
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        content
            .environment(\.sendRipple, ripple)
            .overlay {
                GeometryReader { proxy in
                    let frame = proxy.frame(in: .global)
                    let at = CGPoint(x: ripple.origin.x - frame.minX, y: ripple.origin.y - frame.minY)
                    Circle()
                        .fill(RadialGradient(colors: [.white.opacity(scheme == .dark ? 0.22 : 0.75), .white.opacity(0)],
                                             center: .center, startRadius: 0, endRadius: 110))
                        .frame(width: 220, height: 220)
                        .keyframeAnimator(initialValue: Bloom(), trigger: ripple.id) { glow, bloom in
                            glow.scaleEffect(bloom.scale).opacity(bloom.opacity)
                        } keyframes: { _ in
                            KeyframeTrack(\.opacity) {
                                MoveKeyframe(0)
                                CubicKeyframe(1, duration: 0.08)
                                CubicKeyframe(0, duration: 0.42)
                            }
                            KeyframeTrack(\.scale) {
                                MoveKeyframe(0.5)
                                CubicKeyframe(1.35, duration: 0.5)
                            }
                        }
                        .position(at)
                        .opacity(ripple.id == 0 ? 0 : 1)
                }
                .allowsHitTesting(false)
                .accessibilityHidden(true)
            }
    }

    struct Bloom {
        var opacity = 0.0
        var scale = 1.0
    }
}

private struct SendRippleRow: ViewModifier {
    @Environment(\.sendRipple) private var ripple
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var platformView = false

    func body(content: Content) -> some View {
        // One shape whatever the state: a branch would give the row a new
        // identity (and lose its folds) the first time a message is sent.
        let still = reduceMotion || platformView || ripple.id == 0
        let origin = ripple.origin
        content
            .keyframeAnimator(initialValue: SendRipple.duration, trigger: ripple.id) { row, time in
                row.visualEffect { row, proxy in
                    let frame = proxy.frame(in: .global)
                    let reach = CGFloat(SendRipple.speed) * time + 40
                    let gap = hypot(max(0, abs(origin.x - frame.midX) - frame.width / 2),
                                    max(0, abs(origin.y - frame.midY) - frame.height / 2))
                    // Past a GPU texture's side a row would draw blank.
                    let on = !still && time > 0 && time < SendRipple.duration && frame.height < 4000 && gap < reach
                    return row.layerEffect(
                        ShaderLibrary.sendRipple(.float2(origin.x - frame.minX, origin.y - frame.minY), .float(time),
                                                 .float(SendRipple.amplitude), .float(SendRipple.frequency),
                                                 .float(SendRipple.decay), .float(SendRipple.speed)),
                        maxSampleOffset: CGSize(width: CGFloat(SendRipple.amplitude), height: CGFloat(SendRipple.amplitude)),
                        isEnabled: on)
                }
            } keyframes: { _ in
                MoveKeyframe(0)
                LinearKeyframe(SendRipple.duration, duration: SendRipple.duration)
            }
            .onPreferenceChange(HoldsPlatformView.self) { holds in
                MainActor.assumeIsolated { platformView = holds }
            }
    }
}

extension View {
    /// DEBUG: `ALMA_DEV_RIPPLE=<seconds>` sets the wave off on that beat, to
    /// film it frame by frame without sending anything.
    @ViewBuilder
    func devRippleTimer(_ fire: @escaping @MainActor () -> Void) -> some View {
        #if DEBUG
        task {
            guard let beat = ProcessInfo.processInfo.environment["ALMA_DEV_RIPPLE"].flatMap(Double.init) else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(beat))
                fire()
            }
        }
        #else
        self
        #endif
    }
}
