import SwiftUI

/// Settings → Appearance → Visual effects. Off (or under the system's
/// Reduce Motion) the app keeps its look but stops what only decorates:
/// the chat's water (the send wave, the finger's wake and the light), the
/// shimmer over working labels, the thinking orb, the working drop, the
/// busy sprites and pulsing dots, the reply's fade-in, and the blur under
/// the composer (the page's own colour instead). Most of those draw a
/// frame many times a second, often for as long as an agent works, and a
/// phone left on a busy chat got hot (X: @Neil5173). Off, the glass also
/// holds still under the finger instead of swelling and wobbling, which
/// made some dizzy (X: @jiejiejohnny). Discord: DownLost first asked for
/// the water alone ("can the mobile animations be turned off, it feels
/// laggy"); the key is still that switch's, so a choice made there
/// carries over.
enum VisualEffects {
    static let key = "chat.water"
    static let defaultOn = true
}

/// True when the decorative effects are off: the Settings switch, or the
/// system's Reduce Motion.
///
///     @PlainEffects private var plain
@propertyWrapper
struct PlainEffects: DynamicProperty {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @AppStorage(VisualEffects.key) private var on = VisualEffects.defaultOn

    init() {}

    var wrappedValue: Bool { reduceMotion || !on }
}

/// Settings → Appearance → Chat water: the chat's water alone (the send
/// wave, the finger's wake and the light), for those who keep the other
/// effects but not the water. Visual effects off stills it too.
enum ChatWater {
    static let key = "chat.waterEffect"
    static let defaultOn = false
}

/// True when the chat's water is still: Visual effects off, Reduce Motion,
/// or the Chat water switch off.
///
///     @StillWater private var plain
@propertyWrapper
struct StillWater: DynamicProperty {
    @PlainEffects private var plain
    @AppStorage(ChatWater.key) private var water = ChatWater.defaultOn

    init() {}

    var wrappedValue: Bool { plain || !water }
}
