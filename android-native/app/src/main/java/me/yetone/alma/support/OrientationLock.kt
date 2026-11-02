// The app is portrait-only, except the full-screen Mac screen, which may
// turn with the phone: a desktop is wider than it is tall, and on its side
// the phone shows it at twice the size. Port of Support/OrientationLock.swift:
// UIKit asks the app delegate what the window may show; on Android the
// activity's requested orientation is that answer, widened by the one page
// that wants more and narrowed back when it goes. A tablet (the iPad's
// counterpart) keeps every orientation.

package me.yetone.alma.support

import android.app.Activity
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import java.lang.ref.WeakReference

object OrientationLock {
    /** UIInterfaceOrientationMask, the cases the app uses. */
    enum class Mask { Portrait, Landscape, LandscapeLeft, LandscapeRight, AllButUpsideDown, All }

    var mask: Mask = Mask.Portrait
        private set

    private var activity: WeakReference<Activity>? = null

    /** MainActivity registers itself so the lock can reach its window. */
    fun attach(a: Activity) {
        activity = WeakReference(a)
        apply(a, allowed(a))
    }

    private fun isTablet(a: Activity) = a.resources.configuration.smallestScreenWidthDp >= 600

    /** `supportedInterfaceOrientationsFor`: the iPad (here, a tablet) keeps every orientation. */
    private fun allowed(a: Activity): Int = if (isTablet(a)) ActivityInfo.SCREEN_ORIENTATION_FULL_USER else userOrientation(mask)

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
