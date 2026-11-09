// A phone-width window turns with the phone, upside down aside. A page may
// narrow that while it is on show (the simulator view stays upright, the
// Mac screen's rotate button pins landscape) and hands it back to `base`
// when it goes. Port of Support/OrientationLock.swift: UIKit asks the app
// delegate what the window may show; on Android the activity's requested
// orientation is that answer. A tablet (the iPad's counterpart) keeps every
// orientation.

package me.yetone.alma.support

import android.app.Activity
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import java.lang.ref.WeakReference

object OrientationLock {
    /** UIInterfaceOrientationMask, the cases the app uses. */
    enum class Mask { Portrait, Landscape, LandscapeLeft, LandscapeRight, AllButUpsideDown, All }

    /** What a phone-width window allows when no page narrows it. */
    val base = Mask.AllButUpsideDown

    var mask: Mask = base
        private set

    private var activity: WeakReference<Activity>? = null

    /** MainActivity registers itself so the lock can reach its window. */
    fun attach(a: Activity) {
        activity = WeakReference(a)
        apply(a, allowed(a))
    }

    /**
     * A window that turns freely (`isFree`): a tablet, and any foldable.
     * A foldable is never locked, as iOS never locks the iPhone Duo: open,
     * its inner display lies landscape, and a portrait answer given while
     * it was still the folded outer screen set the inner one upright under
     * a phone held sideways.
     */
    private fun isTablet(a: Activity) = a.resources.configuration.smallestScreenWidthDp >= 600 || isFoldable(a)

    private var foldable: Boolean? = null

    /** A hinge-angle sensor is what every Android foldable has; ALMA_DEV_DUO stands one in. */
    fun isFoldable(a: Activity): Boolean = foldable ?: (
        DevFlags.env("ALMA_DEV_DUO") != null ||
            (android.os.Build.VERSION.SDK_INT >= 30 && a.packageManager.hasSystemFeature(android.content.pm.PackageManager.FEATURE_SENSOR_HINGE_ANGLE))
        ).also { foldable = it }

    /** `supportedInterfaceOrientationsFor`: the iPad (here, a tablet) keeps every orientation. */
    private fun allowed(a: Activity): Int = if (isTablet(a)) ActivityInfo.SCREEN_ORIENTATION_FULL_USER else userOrientation(mask)

    /**
     * The window changed size (a foldable folded or opened, a tablet's
     * window resized): what it may show changes with it. Folded back to a
     * phone-width screen, a phone held sideways turns upright unless a page
     * allows otherwise.
     */
    fun configurationChanged(a: Activity) = apply(a, allowed(a))

    /** What the mask allows, honouring the phone's rotation lock the way iOS does. */
    private fun userOrientation(m: Mask): Int = when (m) {
        Mask.Portrait -> ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
        Mask.Landscape -> ActivityInfo.SCREEN_ORIENTATION_USER_LANDSCAPE
        Mask.LandscapeLeft -> ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE
        Mask.LandscapeRight -> ActivityInfo.SCREEN_ORIENTATION_REVERSE_LANDSCAPE
        Mask.AllButUpsideDown -> ActivityInfo.SCREEN_ORIENTATION_USER
        Mask.All -> ActivityInfo.SCREEN_ORIENTATION_FULL_USER
    }

    /** A turn forced whatever the rotation lock says. */
    private fun forcedOrientation(m: Mask): Int = when (m) {
        Mask.Portrait -> ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
        Mask.Landscape -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        Mask.LandscapeLeft -> ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE
        Mask.LandscapeRight -> ActivityInfo.SCREEN_ORIENTATION_REVERSE_LANDSCAPE
        Mask.AllButUpsideDown -> ActivityInfo.SCREEN_ORIENTATION_SENSOR
        Mask.All -> ActivityInfo.SCREEN_ORIENTATION_FULL_SENSOR
    }

    private fun apply(a: Activity, orientation: Int) {
        if (a.requestedOrientation != orientation) a.requestedOrientation = orientation
    }

    /**
     * Widen or narrow what the window may show. Back to portrait-only: a
     * phone lying on its side turns upright now rather than on its next move
     * (SCREEN_ORIENTATION_PORTRAIT does that by itself).
     */
    fun allow(m: Mask) {
        if (m == mask) return
        mask = m
        val a = activity?.get() ?: return
        apply(a, allowed(a))
    }

    /** What the window shows right now, read from the activity rather than a size a view may still hold. */
    val isSideways: Boolean
        get() = activity?.get()?.resources?.configuration?.orientation == Configuration.ORIENTATION_LANDSCAPE

    /**
     * Turn the interface now, whatever the phone's rotation lock says: the
     * rotate button on the Mac screen, and screenshot runs on an emulator
     * nobody rotates. The next `allow` hands control back to the mask.
     */
    fun request(m: Mask) {
        val a = activity?.get()
        if (a == null) {
            Log.view.debug("[OrientationLock] request failed: no activity")
            return
        }
        if (isTablet(a) && m == Mask.All) return
        apply(a, forcedOrientation(m))
    }
}
