package me.yetone.alma.app

import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.media.AudioAttributes
import android.net.Uri
import me.yetone.alma.R

/**
 * Alma's chime (design-assets/notification-chime), the sound every client
 * rings with. On Android a channel's sound is fixed once the channel exists,
 * so the channels that ring it are new ids; the old channel of each hands
 * over what the user set on it (its importance, a sound turned off) and goes.
 */
object NotificationChime {
    fun uri(c: Context): Uri = Uri.parse("android.resource://${c.packageName}/${R.raw.alma_chime}")

    private val attributes: AudioAttributes = AudioAttributes.Builder()
        .setUsage(AudioAttributes.USAGE_NOTIFICATION)
        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
        .build()

    /** Creates channel [id] ringing the chime, unless it exists, taking over [legacy]. */
    fun ensureChannel(c: Context, nm: NotificationManager, id: String, legacy: String, name: String, description: String) {
        if (nm.getNotificationChannel(id) != null) return
        val old = nm.getNotificationChannel(legacy)
        val importance = old?.importance?.takeIf { it != NotificationManager.IMPORTANCE_UNSPECIFIED }
            ?: NotificationManager.IMPORTANCE_HIGH
        val ch = NotificationChannel(id, name, importance).apply {
            this.description = description
            enableVibration(old?.shouldVibrate() ?: true)
            // A sound the user turned off on the old channel stays off.
            if (old != null && old.sound == null) setSound(null, null) else setSound(uri(c), attributes)
        }
        nm.createNotificationChannel(ch)
        if (old != null) nm.deleteNotificationChannel(legacy)
    }

    /**
     * A channel that never rings or pops up: for Sound off in Settings and
     * what a computer sends quietly. A channel's importance can't change once
     * it exists, so the quiet half of each kind is a channel of its own.
     */
    fun ensureQuietChannel(nm: NotificationManager, id: String, name: String, description: String) {
        if (nm.getNotificationChannel(id) != null) return
        val ch = NotificationChannel(id, name, NotificationManager.IMPORTANCE_LOW).apply {
            this.description = description
            setSound(null, null)
            enableVibration(false)
        }
        nm.createNotificationChannel(ch)
    }
}
