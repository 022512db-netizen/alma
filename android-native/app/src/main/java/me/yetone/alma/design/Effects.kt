package me.yetone.alma.design

import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import me.yetone.alma.support.Defaults

/**
 * Settings → Appearance → Visual effects. Off (or under the system's
 * Remove animations) the app keeps its look but stops what only decorates:
 * the chat's water (the send wave, the finger's wake and the light), the
 * shimmer over working labels, the thinking orb, the working drop, the busy
 * sprites and pulsing dots, Alma's moving face, and the blur under the
 * floating bars (a plain backing instead). Each of those draws a frame many
 * times a second, often for as long as an agent works, and a phone left on
 * a busy chat got hot (X: @Neil5173). Discord: DownLost first asked for the
 * water alone ("can the mobile animations be turned off, it feels laggy");
 * the key is still that switch's, so a choice made there carries over.
 * iOS: VisualEffects / PlainEffects.
 */
object VisualEffects {
    const val KEY = "chat.water"
    var on by mutableStateOf(!Defaults.contains(KEY) || Defaults.bool(KEY))
        private set

    fun set(v: Boolean) { on = v; Defaults.set(KEY, v) }
}

/** True when the decorative effects are off: the Settings switch, or Remove animations. */
val plainEffects: Boolean
    @Composable @ReadOnlyComposable
    get() = LocalReduceMotion.current || !VisualEffects.on

/**
 * Settings → Appearance → Chat water: the chat's water alone (the send wave,
 * the finger's wake and the light), for those who keep the other effects but
 * not the water. Visual effects off stills it too. iOS: ChatWater / StillWater.
 */
object ChatWater {
    const val KEY = "chat.waterEffect"
    var on by mutableStateOf(!Defaults.contains(KEY) || Defaults.bool(KEY))
        private set

    fun set(v: Boolean) { on = v; Defaults.set(KEY, v) }
}

/** True when the chat's water is still: Visual effects off, Remove animations, or Chat water off. */
val stillWater: Boolean
    @Composable @ReadOnlyComposable
    get() = plainEffects || !ChatWater.on
