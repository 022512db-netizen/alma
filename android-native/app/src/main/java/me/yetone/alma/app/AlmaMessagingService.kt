// Firebase Cloud Messaging — Android's counterpart of the APNs half of
// App/PushNotifications.swift.
//
//   desktop --{t:'push'}--> relay --FCM HTTP v1--> this service --> PushCenter
//
// The Mac sends Android phones *data-only* messages (no `notification`
// block), so `onMessageReceived` runs whether or not the app is in front and
// the notification is drawn by PushCenter exactly like a locally raised one:
// same channel, same tap intent, same collapse key. A reply the live socket
// already announced is therefore replaced, not doubled.
//
// Data keys (all strings, FCM's rule): title, body, kind, threadId, mac,
// category, plus whatever the Mac put under `alma` for the tap; `quiet`
// ("1": no sound), `mesh` (an agent's terminal across meshed computers) and
// `digest` (a summary of N held-back ones) follow the phone's Notifications
// settings (NotifyPrefs.kt).

package me.yetone.alma.app

import android.os.Handler
import android.os.Looper
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform

class AlmaMessagingService : FirebaseMessagingService() {
    /** Token rotation (reinstall, data clear, FCM's own refresh): tell the Mac. */
    override fun onNewToken(token: String) {
        Platform.init(applicationContext)
        Log.app.info("FCM token refreshed")
        Handler(Looper.getMainLooper()).post { AlmaApplication.app.didReceivePushToken(token) }
    }

    override fun onMessageReceived(message: RemoteMessage) {
        Platform.init(applicationContext)
        val data = message.data
        Log.app.info("FCM message: kind=${data["kind"]}")
        Handler(Looper.getMainLooper()).post { PushCenter.postRemote(data) }
    }

    companion object {
        /** `registerForRemoteNotifications()`: ask FCM for the current token. */
        fun fetchToken(onToken: (String) -> Unit) {
            runCatching {
                FirebaseMessaging.getInstance().token
                    .addOnSuccessListener { t -> if (!t.isNullOrEmpty()) onToken(t) }
                    .addOnFailureListener { e -> Log.app.error("FCM token unavailable: ${e.message}") }
            }.onFailure { Log.app.error("FCM unavailable: ${it.message}") }
        }
    }
}
