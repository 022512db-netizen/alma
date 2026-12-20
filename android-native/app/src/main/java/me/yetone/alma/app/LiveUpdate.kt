// Android 16 Live Updates: an ongoing notification the system may promote
// to a chip in the status bar and the top of the lock screen, so a reply
// under way or an agent waiting on you is seen without opening the shade
// (Discord: fan, asking for HyperOS's island). Xiaomi's own Super Island
// takes a separate grant from Xiaomi; this is the platform's route.
//
// The system promotes only a notification that is ongoing, has a title,
// uses no style or BigText/Progress/Call, isn't colorized, and sits on a
// channel above IMPORTANCE_MIN; the user may still turn it off per app.

package me.yetone.alma.app

import android.os.Build
import android.os.Bundle
import androidx.core.app.NotificationCompat

object LiveUpdate {
    // Notification.EXTRA_REQUEST_PROMOTED_ONGOING and EXTRA_SHORT_CRITICAL_TEXT
    // (API 36), set as Notification.Builder sets them.
    private const val EXTRA_PROMOTED = "android.requestPromotedOngoing"
    private const val EXTRA_CHIP = "android.shortCriticalText"

    /** Asks for promotion, with [chip] as the status-bar chip's few words. */
    fun request(b: NotificationCompat.Builder, chip: String?): NotificationCompat.Builder {
        if (Build.VERSION.SDK_INT < 36) return b
        return b.addExtras(Bundle().apply {
            putBoolean(EXTRA_PROMOTED, true)
            chip?.trim()?.takeIf { it.isNotEmpty() }?.let { putString(EXTRA_CHIP, it) }
        })
    }
}
