package me.yetone.alma.artifacts

/**
 * What a `{type:'error'}` from the computer's `/ws/screen` means for the
 * phone. A capture that only ran out of time is worth retrying on its own;
 * a screen helper that went away is a different story; and neither should
 * reach the user in the helper's own words ("computer-use daemon
 * disconnected").
 *
 * Newer desktops send a `code`; older ones (0.4.428 and before) only the
 * message, which is matched as a fallback.
 */
internal enum class ScreenErrorKind { Timeout, HelperDisconnected, Locked, Other }

internal object ScreenCaptureError {
    fun kind(code: String?, message: String?): ScreenErrorKind {
        when (code) {
            "timeout", "connection_reset" -> return ScreenErrorKind.Timeout
            "helper_disconnected" -> return ScreenErrorKind.HelperDisconnected
            "locked" -> return ScreenErrorKind.Locked
            null, "" -> Unit
            else -> return ScreenErrorKind.Other
        }
        val m = message?.lowercase() ?: return ScreenErrorKind.Other
        return when {
            "timed out" in m || "connection was reset" in m || "was interrupted" in m -> ScreenErrorKind.Timeout
            "daemon disconnected" in m || "helper on the computer stopped" in m -> ScreenErrorKind.HelperDisconnected
            else -> ScreenErrorKind.Other
        }
    }

    /** The words the user sees. */
    fun text(kind: ScreenErrorKind, message: String?): String? = when (kind) {
        ScreenErrorKind.Timeout -> "The computer took too long to send its screen."
        ScreenErrorKind.HelperDisconnected -> "Alma's screen helper on the computer stopped. Try again to restart it."
        ScreenErrorKind.Locked -> SCREEN_UNLOCK_AT_COMPUTER
        ScreenErrorKind.Other -> message
    }
}

/** Windows' lock screen can't be seen or unlocked from the phone. */
internal const val SCREEN_UNLOCK_AT_COMPUTER = "Unlock it at the computer. The screen comes back here by itself."
internal const val SCREEN_TYPE_TO_UNLOCK = "The lock screen can't be shown here. Type the password on the keyboard and press Return; the screen comes back by itself."
