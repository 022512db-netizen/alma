package me.yetone.alma.support

import android.content.pm.ActivityInfo
import org.junit.Assert.assertEquals
import org.junit.Test

/** fengweilin, 2026-11-25: the rotate button turned the screen sideways and
 *  back again while the phone's rotation lock was on. */
class OrientationLockTest {
    @Test fun landscapePinIgnoresTheRotationLock() {
        // USER_LANDSCAPE asks the lock, which says portrait on HyperOS / One UI.
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE, OrientationLock.userOrientation(OrientationLock.Mask.Landscape))
    }

    @Test fun freeMasksStillFollowTheLock() {
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_USER, OrientationLock.userOrientation(OrientationLock.Mask.AllButUpsideDown))
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_FULL_USER, OrientationLock.userOrientation(OrientationLock.Mask.All))
    }

    @Test fun theTurnIsFixed() {
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE, OrientationLock.forcedOrientation(OrientationLock.Mask.LandscapeRight))
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_REVERSE_LANDSCAPE, OrientationLock.forcedOrientation(OrientationLock.Mask.LandscapeLeft))
        assertEquals(ActivityInfo.SCREEN_ORIENTATION_PORTRAIT, OrientationLock.forcedOrientation(OrientationLock.Mask.Portrait))
    }
}
