// The app asks for the panel's fastest refresh rate while it is on screen.
// Android leaves an app that asks for nothing at the system's default, and
// on many phones (HyperOS/MIUI, ColorOS, OriginOS, One UI's "adaptive" on
// some models) that default is 60 Hz for any app not on the vendor's own
// list — so scrolling, drags and every animation ran at half a 120 Hz
// panel's rate, however light each frame was. iOS's counterpart is
// CADisableMinimumFrameDurationOnPhone in Info.plist.
//
// Only modes of the current resolution are considered, so asking never
// changes the picture's size (a mode switch at the same size is seamless).
// Battery Saver keeps the system's choice: the user asked for less there.
// It is asked again whenever the display changes — a foldable's other
// panel, an external display, Battery Saver going on or off.

package me.yetone.alma.support

import android.app.Activity
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.hardware.display.DisplayManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.view.Display
import java.lang.ref.WeakReference

object HighRefresh {
    private var activity: WeakReference<Activity>? = null
    private var registered = false

    private val displays = object : DisplayManager.DisplayListener {
        override fun onDisplayAdded(displayId: Int) {}
        override fun onDisplayRemoved(displayId: Int) {}
        override fun onDisplayChanged(displayId: Int) { activity?.get()?.let(::apply) }
    }

    private val power = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) { activity?.get()?.let(::apply) }
    }

    fun attach(a: Activity) {
        activity = WeakReference(a)
        apply(a)
        if (registered) return
        registered = true
        val ctx = a.applicationContext
        ctx.getSystemService(DisplayManager::class.java)?.registerDisplayListener(displays, Handler(Looper.getMainLooper()))
        ctx.registerReceiver(power, IntentFilter(PowerManager.ACTION_POWER_SAVE_MODE_CHANGED))
    }

    /** A display mode, as `pick` reads it. */
    data class Mode(val id: Int, val width: Int, val height: Int, val hz: Float)

    /** The mode to ask for: the fastest at the current resolution, or 0 (the system's choice). */
    fun pick(current: Mode, supported: List<Mode>, saving: Boolean): Int {
        if (saving) return 0
        val best = supported
            .filter { it.width == current.width && it.height == current.height }
            .maxByOrNull { it.hz } ?: return 0
        return if (best.hz > 61f) best.id else 0
    }

    private fun Display.Mode.read() = Mode(modeId, physicalWidth, physicalHeight, refreshRate)

    fun apply(a: Activity) {
        runCatching {
            @Suppress("DEPRECATION")
            val display = (if (Build.VERSION.SDK_INT >= 30) a.display else a.windowManager.defaultDisplay) ?: return
            val saving = a.getSystemService(PowerManager::class.java)?.isPowerSaveMode == true
            val want = pick(display.mode.read(), display.supportedModes.map { it.read() }, saving)
            val lp = a.window.attributes
            if (lp.preferredDisplayModeId == want) return
            lp.preferredDisplayModeId = want
            a.window.attributes = lp
            Log.app.info("refresh: mode=$want (${display.supportedModes.firstOrNull { it.modeId == want }?.refreshRate ?: display.mode.refreshRate} Hz) saving=$saving")
        }
    }
}
