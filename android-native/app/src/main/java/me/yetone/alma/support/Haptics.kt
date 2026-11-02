// UIKit's three feedback generators, mapped onto Android's haptic
// primitives so a selection tick, an impact and a success/failure buzz feel
// like their iOS counterparts.

package me.yetone.alma.support

import android.content.Context
import android.os.Build
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager

object Haptics {
    enum class Impact { Light, Medium, Heavy, Soft, Rigid }
    enum class Notify { Success, Warning, Error }

    private val vibrator: Vibrator? by lazy {
        val c = Platform.context
        if (Build.VERSION.SDK_INT >= 31) {
            (c.getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as? VibratorManager)?.defaultVibrator
        } else {
            @Suppress("DEPRECATION")
            c.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
        }
    }

    private fun primitive(id: Int, scale: Float = 1f): Boolean {
        val v = vibrator ?: return true
        if (Build.VERSION.SDK_INT >= 30 && v.areAllPrimitivesSupported(id)) {
            v.vibrate(VibrationEffect.startComposition().addPrimitive(id, scale).compose())
            return true
        }
        return false
    }

    fun selection() {
        if (Build.VERSION.SDK_INT >= 30 && primitive(VibrationEffect.Composition.PRIMITIVE_TICK, 0.6f)) return
        vibrator?.vibrate(VibrationEffect.createPredefined(VibrationEffect.EFFECT_TICK))
    }

    fun impact(style: Impact = Impact.Medium) {
        if (Build.VERSION.SDK_INT >= 30) {
            val (id, scale) = when (style) {
                Impact.Light -> VibrationEffect.Composition.PRIMITIVE_TICK to 0.8f
                Impact.Soft -> VibrationEffect.Composition.PRIMITIVE_LOW_TICK to 1f
                Impact.Medium -> VibrationEffect.Composition.PRIMITIVE_CLICK to 0.7f
                Impact.Rigid -> VibrationEffect.Composition.PRIMITIVE_CLICK to 1f
                Impact.Heavy -> VibrationEffect.Composition.PRIMITIVE_THUD to 1f
            }
            if (primitive(id, scale)) return
        }
        vibrator?.vibrate(VibrationEffect.createPredefined(if (style == Impact.Heavy) VibrationEffect.EFFECT_HEAVY_CLICK else VibrationEffect.EFFECT_CLICK))
    }

    fun notify(type: Notify) {
        val v = vibrator ?: return
        val effect = when (type) {
            Notify.Success -> VibrationEffect.createPredefined(VibrationEffect.EFFECT_DOUBLE_CLICK)
            Notify.Warning -> VibrationEffect.createWaveform(longArrayOf(0, 20, 80, 30), intArrayOf(0, 120, 0, 180), -1)
            Notify.Error -> VibrationEffect.createWaveform(longArrayOf(0, 25, 60, 25, 60, 40), intArrayOf(0, 200, 0, 200, 0, 255), -1)
        }
        v.vibrate(effect)
    }
}
