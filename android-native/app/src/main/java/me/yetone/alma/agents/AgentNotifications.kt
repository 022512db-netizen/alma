// Agent notifications, the port of the agent half of App/PushNotifications.swift
// and Agents/AgentNotificationActions.swift.
//
// On iOS the Mac pushes "Claude needs you" / "Finished" through APNs; on
// Android it comes through FCM (postRemote, from app/AlmaMessagingService.kt),
// and while the process lives the same notification is also raised locally
// from the live /ws/herdr snapshot under the same id, so it replaces rather
// than doubles. The rules are the iOS ones:
//  - the words are the Mac's (electron/herdr/alert-text.ts): the latest turn
//    title, else the tab; the body says what happened, then where;
//  - a muted space or tab says nothing;
//  - no banner for the pane already on screen (91f34e70);
//  - an agent that settled, answered on the Mac or back at work, takes its
//    notification off the shade (64d48ea2);
//  - a blocked agent's yes/no question can be answered with Allow / Deny,
//    which re-read the screen first and only answer that same question; a
//    finished agent takes a Reply (e39e69cb).

package me.yetone.alma.agents

import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.RemoteInput
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ProcessLifecycleOwner
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.yetone.alma.R
import me.yetone.alma.app.AlmaApplication
import me.yetone.alma.app.MainActivity
import me.yetone.alma.app.NotificationChime
import me.yetone.alma.app.PushCenter
import me.yetone.alma.app.PushInfo
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform

object AgentNotifications {
    /** Rings Alma's chime (NotificationChime); "alma.agents" was the system sound's. */
    private const val CHANNEL = "alma.agents.chime"
    private const val LEGACY_CHANNEL = "alma.agents"
    private const val TAG = "herdr"
    const val ACTION_ALLOW = "herdr.allow"
    const val ACTION_DENY = "herdr.deny"
    const val ACTION_REPLY = "herdr.reply"
    const val EXTRA_PANE = "herdr.pane"
    const val EXTRA_SCREEN = "herdr.screen"
    const val EXTRA_MAC = "herdr.mac"
    const val REPLY_KEY = "herdr.replyText"

    private val context: Context get() = Platform.context
    private val main = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    /** Panes that needed the user at the last live snapshot; null until the
     *  first one, which only primes it (those were there before this run). */
    private var seen: Set<String>? = null
    /** Panes with a notification up, so a settled one can be taken down. */
    private val posted = HashSet<String>()

    private fun id(pane: String): Int = ("herdr:$pane").hashCode()

    private fun ensureChannel() {
        val nm = context.getSystemService(NotificationManager::class.java) ?: return
        NotificationChime.ensureChannel(
            context, nm, CHANNEL, LEGACY_CHANNEL,
            "Agents", "When an agent on your computer needs you or finishes."
        )
    }

    /** Takes down the notifications of these panes. */
    fun remove(panes: Set<String>) {
        if (panes.isEmpty()) return
        val nm = runCatching { NotificationManagerCompat.from(context) }.getOrNull() ?: return
        for (p in panes) {
            if (posted.remove(p)) nm.cancel(TAG, id(p))
        }
    }

    /** A live snapshot arrived: announce the panes that just started
     *  needing the user. */
    fun sync(model: AgentsModel) {
        val snap = model.snapshot
        // Agents that ask or finish; one that quit isn't announced.
        val waiting = snap.needsYou.filter { it.agent != null }
        val now = waiting.map { it.id }.toSet()
        val before = seen
        seen = now
        if (before == null) return
        for (pane in waiting) {
            if (pane.id in before) continue
            val tab = snap.tab(pane.tabID)
            if (snap.workspace(pane.workspaceID)?.let { model.isMuted(it) } == true) continue
            if (tab != null && model.isMuted(tab)) continue
            val foreground = ProcessLifecycleOwner.get().lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
            if (foreground && model.visiblePane == pane.id) continue
            if (pane.agentStatus == AgentStatus.Blocked) {
                // The question goes in the body, and the screen it came from
                // rides along so Allow/Deny can check it's still the one.
                main.launch {
                    val screen = try { model.screen(pane, ansi = false) } catch (e: CancellationException) { throw e } catch (_: Throwable) { null }
                    if (model.snapshot.pane(pane.id)?.agentStatus != AgentStatus.Blocked) return@launch
                    val prompt = screen?.let { PendingPrompt.parse(it) }
                    val what = prompt?.question?.trim()?.takeIf { it.isNotEmpty() } ?: "Needs your input"
                    post(model, pane, what, screen.takeIf { prompt?.options?.any { it.number == "1" && it.label.startsWith("Yes") } == true })
                }
            } else {
                post(model, pane, "Finished", null)
            }
        }
    }

    /** The Mac's words for it (alert-text.ts). */
    private fun text(model: AgentsModel, pane: HerdrPane, what: String): Pair<String, String> {
        val snap = model.snapshot
        val tab = snap.tab(pane.tabID)?.displayName.orEmpty()
        val workspace = snap.workspace(pane.workspaceID)?.label.orEmpty()
        val turn = pane.turnTitle?.trim().orEmpty()
        if (turn.isNotEmpty()) return turn to listOf(what, tab, workspace).filter { it.isNotEmpty() }.joinToString(" · ")
        val agent = pane.agent?.let { capitalized(it) } ?: "Agent"
        val title = tab.ifEmpty { workspace.ifEmpty { agent } }
        return title to listOf(what, if (tab.isNotEmpty()) workspace else "").filter { it.isNotEmpty() }.joinToString(" · ")
    }

    private fun post(model: AgentsModel, pane: HerdrPane, what: String, screen: String?) {
        // A headless screenshot run must not stack banners over the screen it shoots.
        if (me.yetone.alma.support.DevFlags.isDevLaunch) return
        val (title, body) = text(model, pane, what)
        val actions = when {
            pane.agentStatus == AgentStatus.Blocked && screen != null -> "blocked"
            pane.agentStatus == AgentStatus.Done -> "done"
            else -> null
        }
        show(pane.id, title, body, actions, screen, AlmaApplication.app.pairing?.pushKey, pane.agentStatus.raw)
    }

    /**
     * A pushed agent alert (FCM, kind `agent`): the Mac already chose the
     * words, and its category `herdr.blocked` / `herdr.done` picks the
     * buttons, as the registered UNNotificationCategory does on iOS.
     */
    fun postRemote(paneId: String, title: String, body: String, category: String?, screen: String?, mac: String?) {
        val foreground = ProcessLifecycleOwner.get().lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
        val app = AlmaApplication.app
        val model = app.peerPairing(mac)?.let { app.peerAgents[it.id] } ?: app.agents
        if (foreground && model?.visiblePane == paneId) return
        val actions = when (category) {
            "herdr.blocked" -> if (screen != null) "blocked" else null
            "herdr.done" -> "done"
            else -> null
        }
        show(paneId, title, body, actions, screen, mac, "push")
    }

    private fun show(paneId: String, title: String, body: String, actions: String?, screen: String?, mac: String?, why: String) {
        PushCenter.refresh()
        if (!PushCenter.status.isOn) return
        ensureChannel()
        val nid = id(paneId)
        val tap = PushInfo(AgentRoute.pane(paneId), "agent", mac, System.currentTimeMillis()).into(
            Intent(context, MainActivity::class.java)
                .setAction(PushInfo.ACTION_OPEN)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        )
        val b = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_alma)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(context, nid, tap, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE))
        fun action(name: String, n: Int): Intent =
            Intent(context, AgentNotificationReceiver::class.java).setAction(name)
                .putExtra(EXTRA_PANE, paneId).putExtra(EXTRA_MAC, mac)
                .also { if (screen != null) it.putExtra(EXTRA_SCREEN, screen) }
                .also { it.data = android.net.Uri.parse("alma-herdr://$name/$paneId/$n") }
        if (actions == "blocked" && screen != null) {
            b.addAction(0, "Allow", PendingIntent.getBroadcast(context, nid + 1, action(ACTION_ALLOW, 1), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE))
            b.addAction(0, "Deny", PendingIntent.getBroadcast(context, nid + 2, action(ACTION_DENY, 2), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE))
        } else if (actions == "done") {
            // A text reply has to be filled in by the system: mutable.
            val input = RemoteInput.Builder(REPLY_KEY).setLabel("Message").build()
            val pi = PendingIntent.getBroadcast(context, nid + 3, action(ACTION_REPLY, 3), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE)
            b.addAction(NotificationCompat.Action.Builder(0, "Reply", pi).addRemoteInput(input).setAllowGeneratedReplies(false).build())
        }
        // With the app open, a pane that finished is already on the agents
        // list: it goes to the shade without a sound or a banner. A pane that
        // needs you still rings (Discord: xiangri1124).
        if (actions == "done" && ProcessLifecycleOwner.get().lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
            b.setSilent(true).setPriority(NotificationCompat.PRIORITY_LOW)
        }
        try {
            NotificationManagerCompat.from(context).notify(TAG, nid, b.setOnlyAlertOnce(true).build())
            posted.add(paneId)
            Log.app.info("agent notification posted ($why) → pane $paneId")
        } catch (e: SecurityException) {
            Log.app.error("agent notification failed: ${e.message}")
        }
    }

    /** The keys that pick `allow`'s option on `now`, when `now` is still the
     *  question the notification showed (`seen`); null otherwise. */
    fun notificationKeys(allow: Boolean, seen: PendingPrompt, now: PendingPrompt): List<String>? {
        if (!now.isSameQuestion(seen)) return null
        val index = if (allow) now.options.indexOfFirst { it.number == "1" && it.label.startsWith("Yes") }
        else now.options.indexOfFirst { it.label.startsWith("No") }
        if (index < 0) return null
        val steps = now.steps(now.row(index)) ?: return null
        return List(kotlin.math.abs(steps)) { if (steps < 0) "up" else "down" } + "enter"
    }

    /** Allow or Deny the question shown on `screen`. False when it is no
     *  longer on the agent's screen (answered on the Mac, or another one). */
    private suspend fun answer(agents: AgentsModel, paneID: String, allow: Boolean, screen: String): Boolean {
        val seen = PendingPrompt.parse(screen) ?: return false
        val res = agents.rpc("pane.read", mapOf("pane_id" to paneID, "source" to "visible", "format" to "text"))
        val now = PendingPrompt.parse(res["read"]?.get("text")?.string ?: "") ?: return false
        val keys = notificationKeys(allow, seen, now) ?: return false
        agents.rpc("pane.send_keys", mapOf("pane_id" to paneID, "keys" to keys))
        return true
    }

    /** A button on an agent's notification. Whatever stops it from going
     *  through comes back as a notification of its own. */
    fun perform(action: String, paneID: String, mac: String?, screen: String?, text: String?) {
        main.launch {
            Log.app.info("notification action $action → pane $paneID")
            remove(setOf(paneID))
            val app = AlmaApplication.app
            val key = app.pairing?.pushKey
            // Another paired computer's agent: answered over its own link,
            // which stays up beside the one on screen.
            var agents = app.agents
            if (mac != null && key != null && key != mac) {
                agents = app.peerPairing(mac)?.let { app.peerAgents[it.id] }
                    ?: return@launch couldNotAnswer(paneID, mac, "It's on another device. Open Alma to answer.")
            }
            if (agents == null) return@launch couldNotAnswer(paneID, mac, "Alma isn't paired with this device.")
            // The tunnel may have died while the phone slept: one more go.
            for (attempt in 0 until 2) {
                try {
                    when (action) {
                        ACTION_ALLOW, ACTION_DENY -> {
                            if (screen == null) return@launch couldNotAnswer(paneID, mac, "Open Alma to answer.")
                            if (!answer(agents, paneID, action == ACTION_ALLOW, screen)) {
                                return@launch couldNotAnswer(paneID, mac, "The question changed. Open Alma to see it.")
                            }
                        }
                        ACTION_REPLY -> {
                            val words = text?.trim().orEmpty()
                            if (words.isEmpty()) return@launch
                            agents.prompt(paneID, words)
                        }
                    }
                    return@launch
                } catch (e: CancellationException) {
                    throw e
                } catch (e: me.yetone.alma.networking.DeliveryUnknown) {
                    // It went out and the link dropped before the answer: the
                    // agent may have it, and a second go would run it twice.
                    return@launch
                } catch (e: Throwable) {
                    if (attempt == 0) { delay(1_000); continue }
                    return@launch couldNotAnswer(paneID, mac, e.message ?: "Something went wrong.")
                }
            }
        }
    }

    private fun couldNotAnswer(paneID: String, mac: String?, why: String) {
        ensureChannel()
        val nid = id(paneID)
        val tap = PushInfo(AgentRoute.pane(paneID), "agent", mac).into(
            Intent(context, MainActivity::class.java)
                .setAction(PushInfo.ACTION_OPEN)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        )
        val n = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_alma)
            .setContentTitle("Couldn't answer the agent")
            .setContentText(why)
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(context, nid, tap, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE))
            .build()
        try {
            NotificationManagerCompat.from(context).notify(TAG, nid, n)
            posted.add(paneID)
        } catch (_: SecurityException) {
        }
    }
}

/** Allow, Deny and Reply on an agent's notification, without opening the app. */
class AgentNotificationReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val pane = intent.getStringExtra(AgentNotifications.EXTRA_PANE) ?: return
        val text = RemoteInput.getResultsFromIntent(intent)?.getCharSequence(AgentNotifications.REPLY_KEY)?.toString()
        val pending = goAsync()
        AgentNotifications.perform(
            intent.action ?: return pending.finish(),
            pane,
            intent.getStringExtra(AgentNotifications.EXTRA_MAC),
            intent.getStringExtra(AgentNotifications.EXTRA_SCREEN),
            text,
        )
        // The work runs on the app's own scope; the broadcast only has to
        // hand it over.
        pending.finish()
    }
}
