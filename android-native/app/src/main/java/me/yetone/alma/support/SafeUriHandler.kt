package me.yetone.alma.support

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.ui.platform.UriHandler

/**
 * What a tapped link opens, or null for one the phone has nothing to open
 * with: no scheme (a path on the computer, `notes.md`) or `file:` (the
 * computer's file, not the phone's). A bare `www.` address gets `https://`.
 */
object LinkTargets {
    private val scheme = Regex("^[A-Za-z][A-Za-z0-9+.-]*:")

    fun target(uri: String): String? {
        val s = uri.trim()
        if (s.isEmpty() || s.startsWith("#")) return null
        if (s.startsWith("www.", ignoreCase = true)) return "https://$s"
        if (!scheme.containsMatchIn(s)) return null
        if (s.startsWith("file:", ignoreCase = true)) return null
        return s
    }
}

/**
 * Every tapped link in the app goes through here (MainActivity provides it
 * as LocalUriHandler). Compose's own handler turns only "no app for this
 * link" into an error it swallows; anything else startActivity threw took
 * the app down (X: Xezn_w): a `file://` link is FileUriExposedException on
 * Android 7+, an app that refuses the intent is a SecurityException. A link
 * that can't be opened now does nothing.
 */
class SafeUriHandler(
    private val context: Context,
    /** A link to a file on the computer (a path, `file://`), opened in
     *  the app: true when it was (Discord: TheSiren). */
    private val fileLink: (String) -> Boolean = { false },
    /** The app's own link, opened in place: true when it was. */
    private val inApp: (String) -> Boolean = { false },
) : UriHandler {
    override fun openUri(uri: String) {
        val target = LinkTargets.target(uri)
        if (target == null) {
            if (fileLink(uri.trim())) return
            Log.view.info("link not opened: ${uri.take(200)}")
            return
        }
        if (inApp(target)) return
        try {
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(target).normalizeScheme())
            if (context !is Activity) intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(intent)
        } catch (e: Throwable) {
            Log.view.error("link ${target.take(200)}: ${e.javaClass.simpleName}: ${e.message}")
        }
    }
}

/**
 * The chat an `alma://thread/<id>` link names, or null;
 * `alma://thread/<id>/message/<msg-id>` names a message in it.
 */
fun threadLinkId(link: String): String? {
    if (!link.startsWith("alma://thread/")) return null
    val id = link.removePrefix("alma://thread/").substringBefore('?').substringBefore('#').substringBefore('/')
    return id.takeIf { it.isNotEmpty() && it != "new" }
}
