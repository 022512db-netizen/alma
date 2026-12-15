package me.yetone.alma.app

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.widget.RemoteViews
import me.yetone.alma.R

/**
 * Home Screen Quick Chat widget (iOS counterpart: `AlmaQuickChatWidget`).
 * Adapts between the 4×2 full bar and a compact 2×2 card when resized, and
 * launches `AlmaActivity` via `alma://widget/<action>` without background wakeups.
 */
class AlmaQuickChatWidgetProvider : AppWidgetProvider() {

    override fun onUpdate(context: Context, appWidgetManager: AppWidgetManager, appWidgetIds: IntArray) {
        for (widgetId in appWidgetIds) {
            val options = appWidgetManager.getAppWidgetOptions(widgetId)
            updateWidget(context, appWidgetManager, widgetId, options)
        }
    }

    override fun onAppWidgetOptionsChanged(
        context: Context,
        appWidgetManager: AppWidgetManager,
        appWidgetId: Int,
        newOptions: Bundle,
    ) {
        updateWidget(context, appWidgetManager, appWidgetId, newOptions)
    }

    companion object {
        internal const val COMPACT_WIDTH_THRESHOLD_DP = 190
        private const val REQ_NEW_CHAT = 4101
        private const val REQ_PERSONAL_CHAT = 4102
        private const val REQ_VOICE_CHAT = 4103
        private const val REQ_AGENTS = 4104

        internal fun isCompactWidth(minWidthDp: Int): Boolean =
            minWidthDp in 1 until COMPACT_WIDTH_THRESHOLD_DP

        internal fun buildLaunchIntent(context: Context, action: PendingShortcut.Action): Intent =
            Intent(Intent.ACTION_VIEW, Uri.parse(AlmaWidgetRoute.uriFor(action)))
                .setClass(context, AlmaActivity::class.java)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)

        private fun pendingIntent(context: Context, action: PendingShortcut.Action): PendingIntent {
            val requestCode = when (action) {
                PendingShortcut.Action.NewChat -> REQ_NEW_CHAT
                PendingShortcut.Action.PersonalChat -> REQ_PERSONAL_CHAT
                PendingShortcut.Action.VoiceChat -> REQ_VOICE_CHAT
                PendingShortcut.Action.Agents -> REQ_AGENTS
            }
            return PendingIntent.getActivity(
                context,
                requestCode,
                buildLaunchIntent(context, action),
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
        }

        internal fun buildRemoteViews(context: Context, minWidthDp: Int): RemoteViews {
            val compact = isCompactWidth(minWidthDp)
            val views = RemoteViews(
                context.packageName,
                if (compact) R.layout.widget_quick_chat_compact else R.layout.widget_quick_chat,
            )
            if (compact) {
                views.setOnClickPendingIntent(R.id.widget_compact_root, pendingIntent(context, PendingShortcut.Action.NewChat))
                views.setOnClickPendingIntent(R.id.widget_compact_alma, pendingIntent(context, PendingShortcut.Action.PersonalChat))
                views.setOnClickPendingIntent(R.id.widget_compact_voice, pendingIntent(context, PendingShortcut.Action.VoiceChat))
            } else {
                views.setOnClickPendingIntent(R.id.widget_root, pendingIntent(context, PendingShortcut.Action.NewChat))
                views.setOnClickPendingIntent(R.id.widget_new_chat, pendingIntent(context, PendingShortcut.Action.NewChat))
                views.setOnClickPendingIntent(R.id.widget_alma, pendingIntent(context, PendingShortcut.Action.PersonalChat))
                views.setOnClickPendingIntent(R.id.widget_voice, pendingIntent(context, PendingShortcut.Action.VoiceChat))
                views.setOnClickPendingIntent(R.id.widget_agents, pendingIntent(context, PendingShortcut.Action.Agents))
            }
            return views
        }

        private fun updateWidget(
            context: Context,
            appWidgetManager: AppWidgetManager,
            appWidgetId: Int,
            options: Bundle?,
        ) {
            val minWidthDp = options?.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH, 0) ?: 0
            appWidgetManager.updateAppWidget(appWidgetId, buildRemoteViews(context, minWidthDp))
        }
    }
}
