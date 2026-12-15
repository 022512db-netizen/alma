// Keeps the process (and with it the thread socket) alive while a reply is
// being written, so "the reply finished" still reaches a pocketed phone.
//
// iOS gets that notification through APNs even with the app suspended.
// Android has no push path yet (no Firebase config, and the relay signs for
// APNs only), so PushCenter raises it locally from the live socket — which
// Android would otherwise freeze minutes after the app leaves the screen.
// A data-sync foreground service for exactly the length of the turn is the
// platform's sanctioned way to finish that work; it stops itself when no
// conversation is generating any more, or after a hard cap.

package me.yetone.alma.app

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import androidx.compose.runtime.snapshotFlow
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ProcessLifecycleOwner
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import me.yetone.alma.R
import me.yetone.alma.support.Log

class ReplyKeepAlive : Service() {
    private val handler = Handler(Looper.getMainLooper())

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val nm = getSystemService(NotificationManager::class.java)
        if (nm != null && nm.getNotificationChannel(CHANNEL) == null) {
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL, "Replies in progress", NotificationManager.IMPORTANCE_MIN).apply {
                    description = "Shown while Alma keeps the connection open to finish a reply."
                    setShowBadge(false)
                }
            )
        }
        val open = PendingIntent.getActivity(
            this, 0,
            Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE,
        )
        val n = NotificationCompat.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_alma)
            .setContentTitle("Finishing a reply")
            .setContentText("You'll be notified when it's done.")
            .setPriority(NotificationCompat.PRIORITY_MIN)
            .setOngoing(true)
            .setSilent(true)
            .setContentIntent(open)
            .build()
        val type = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC else 0
        runCatching { ServiceCompat.startForeground(this, NOTIFICATION_ID, n, type) }
            .onFailure { Log.app.error("keep-alive start failed: ${it.message}"); stopSelf() }
        handler.removeCallbacksAndMessages(null)
        handler.postDelayed({ stopSelf() }, MAX_MS)
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        handler.removeCallbacksAndMessages(null)
        super.onDestroy()
    }

    companion object {
        private const val CHANNEL = "reply-keepalive"
        private const val NOTIFICATION_ID = 7301
        /** No turn is worth holding the phone awake longer than this. */
        private const val MAX_MS = 30L * 60 * 1000

        private var running = false
        private var watching = false
        /** A turn is under way; started once the app is in front if not yet. */
        private var wanted = false

        /** Follows `generatingIds`: on while any conversation is generating. */
        fun watch(app: AppModel, context: Context) {
            if (watching) return
            watching = true
            val c = context.applicationContext
            app.scope.launch {
                // ALMA_DEV_KEEPALIVE=1 holds it on, to test without a real turn.
                val pinned = me.yetone.alma.support.DevFlags.env("ALMA_DEV_KEEPALIVE") == "1"
                snapshotFlow { pinned || app.generatingIds.isNotEmpty() || app.subagentWorkingIds.isNotEmpty() }.distinctUntilChanged().collect { on ->
                    wanted = on
                    if (on) start(c) else stop(c)
                }
            }
            ProcessLifecycleOwner.get().lifecycle.addObserver(object : androidx.lifecycle.DefaultLifecycleObserver {
                override fun onStart(owner: androidx.lifecycle.LifecycleOwner) { if (wanted) start(c) }
            })
        }

        private fun start(c: Context) {
            if (running) return
            // Android 12+ refuses a foreground service started from the
            // background; a turn begun while away simply goes without.
            if (!ProcessLifecycleOwner.get().lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) return
            runCatching { c.startForegroundService(Intent(c, ReplyKeepAlive::class.java)) }
                .onSuccess { running = true; Log.app.info("keep-alive on (reply in progress)") }
                .onFailure { Log.app.error("keep-alive refused: ${it.message}") }
        }

        private fun stop(c: Context) {
            if (!running) return
            running = false
            c.stopService(Intent(c, ReplyKeepAlive::class.java))
            Log.app.info("keep-alive off")
        }
    }
}
