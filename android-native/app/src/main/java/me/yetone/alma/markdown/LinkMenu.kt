package me.yetone.alma.markdown

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.platform.LocalContext
import me.yetone.alma.chat.copyToClipboard
import me.yetone.alma.design.MenuItem
import me.yetone.alma.support.Haptics

/** Opens a link in the paired computer's browser, where its sign-ins and
 *  its localhost are (an agent's chat); null where there is none. */
val LocalOpenOnComputer = compositionLocalOf<((String) -> Unit)?> { null }

/** A web page shown inside the app: a full-screen Custom Tab over the app, from
 *  whichever browser supports them (the protocol's session extra, without
 *  the library); the browser itself where none does. */
object InAppBrowser {
    fun open(context: Context, url: String) {
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url))
            .putExtras(Bundle().apply { putBinder("android.support.customtabs.extra.SESSION", null) })
            .putExtra("androidx.browser.customtabs.extra.SHARE_STATE", 1)
            // The address bar slides away as the page scrolls, so the page
            // has the whole screen (Discord: EC).
            .putExtra("android.support.customtabs.extra.ENABLE_URLBAR_HIDING", true)
        if (context !is android.app.Activity) intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { context.startActivity(intent) }
    }
}

/** Links past this are left to the tap: a menu of a dozen addresses is no help. */
private const val MAX_LINKS = 4

fun linksIn(text: String): List<String> =
    WebLinks.matches(text).map { it.url }.distinct().take(MAX_LINKS)

/** The links in a message, in its long-press menu: a tap on a link opens
 *  it in the app (a Custom Tab), and these are the other places it can go.
 *  One link's choices sit in the menu itself; several each get their own. */
@Composable
fun linkMenuItems(text: String): List<MenuItem> {
    val context = LocalContext.current
    val onComputer = LocalOpenOnComputer.current
    val links = linksIn(text)
    if (links.isEmpty()) return emptyList()
    fun choices(url: String) = buildList {
        add(MenuItem("Open in Browser", "safari") {
            runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).apply { if (context !is android.app.Activity) addFlags(Intent.FLAG_ACTIVITY_NEW_TASK) }) }
        })
        if (onComputer != null) add(MenuItem("Open on Computer", "desktopcomputer") { onComputer(url) })
        add(MenuItem("Copy Link", "link") {
            copyToClipboard(context, url)
            Haptics.impact(Haptics.Impact.Light)
        })
    }
    return if (links.size == 1) {
        choices(links[0]) + MenuItem.Divider
    } else {
        links.map { MenuItem(WebLinks.describe(it), "link", children = choices(it)) } + MenuItem.Divider
    }
}
