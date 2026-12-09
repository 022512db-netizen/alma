// A game that is one page in assets/AgentGames/<folder>, drawn in a WebView
// (iOS: Agents/WebGame.swift): Chocolate Chips (CookieChips.kt) and Catch the
// Cat (CatTrap.kt).

package me.yetone.alma.agents

import android.annotation.SuppressLint
import android.graphics.Color as AColor
import android.graphics.Outline as AOutline
import android.os.Handler
import android.os.Looper
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.view.ViewOutlineProvider
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import me.yetone.alma.design.*
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.DevFlags
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.L10n
import org.json.JSONObject

/**
 * A game that is one page in `assets/AgentGames/<folder>/` (the same folder
 * as iOS's), drawn in a WebView: Chocolate Chips and Catch the Cat. The page
 * tells the sheet's header its score, the app keeps its save
 * (iOS: Agents/WebGame.swift).
 */
enum class WebGame(val folder: String, val saveKey: String, val devEnv: String, val pageTag: String, val subfolders: Set<String>) {
    /** The dish, the box, the cookie being worked and a melt under way. */
    Cookie("cookie", "agentGames.cookie.save", "ALMA_DEV_COOKIE", "cookiePage", setOf("a", "s")),
    /** The board under way and how many cats were caught or got away. */
    Cat("cat", "agentGames.cat.save", "ALMA_DEV_CAT", "catPage", emptySet());

    val host get() = "alma-$folder.local"

    fun url(dark: Boolean): String {
        var q = "lang=${if (L10n.chinese) "zh" else "en"}&theme=${if (dark) "dark" else "light"}"
        // The game's dev hook, e.g. ALMA_DEV_COOKIE=fill (40 chips in the
        // dish) or ALMA_DEV_CAT=mid|near|won, goes to the page as `dev`.
        DevFlags.env(devEnv)?.split(",")?.firstOrNull()?.takeIf { it.isNotEmpty() && it.all(Char::isLetter) }?.let { q += "&dev=$it" }
        return "https://$host/index.html?$q"
    }

    private val types get() = mapOf("html" to "text/html", "webp" to "image/webp", "wav" to "audio/wav", "json" to "application/json")

    /** Only a file in the folder or one of its subfolders. */
    fun serve(view: WebView, request: WebResourceRequest): WebResourceResponse? {
        val url = request.url
        if (url.host != host) return null
        val parts = url.pathSegments
        val ok = (parts.size == 1 || (parts.size == 2 && parts[0] in subfolders)) && parts.none { it.startsWith(".") }
        val notFound = WebResourceResponse("text/plain", "utf-8", 404, "Not Found", emptyMap(), "".byteInputStream())
        if (!ok) return notFound
        val type = types[parts.last().substringAfterLast('.')] ?: "application/octet-stream"
        return try {
            WebResourceResponse(type, if (type.startsWith("text/") || type.endsWith("json")) "utf-8" else null,
                view.context.assets.open("AgentGames/$folder/" + parts.joinToString("/")))
        } catch (_: Throwable) {
            notFound
        }
    }
}

/** What the page says to the app, from the WebView's own thread. */
private class GameHost(private val saveKey: String, private val onMessage: (JSONObject) -> Unit) {
    private val main = Handler(Looper.getMainLooper())

    @JavascriptInterface
    fun post(json: String) {
        val m = runCatching { JSONObject(json) }.getOrNull() ?: return
        main.post { onMessage(m) }
    }

    /** The save, read once as the page starts. */
    @JavascriptInterface
    fun load(): String? = Defaults.string(saveKey)?.takeIf {
        runCatching { JSONObject(it) }.isSuccess
    }
}

@SuppressLint("SetJavaScriptEnabled", "ClickableViewAccessibility", "JavascriptInterface")
@Composable
fun WebGamePage(game: WebGame, onScore: (String) -> Unit, modifier: Modifier = Modifier) {
    val dark = LocalDark.current
    val score by rememberUpdatedState(onScore)
    // Bumped when the renderer dies: a fresh WebView, from the last save.
    var generation by remember { mutableIntStateOf(0) }
    var web by remember { mutableStateOf<WebView?>(null) }
    val corner = with(LocalDensity.current) { 16.dp.toPx() }
    LaunchedEffect(dark) {
        web?.evaluateJavascript("window.__setTheme && __setTheme('${if (dark) "dark" else "light"}')", null)
    }
    Box(modifier.background(Theme.Text.primary.copy(alpha = 0.04f))) {
        key(generation) {
            AndroidView(
                modifier = Modifier.fillMaxSize().testTag(game.pageTag),
                factory = { ctx ->
                    var lastHaptic = 0L
                    // Debug builds: chrome://inspect reaches the page.
                    if (me.yetone.alma.BuildConfig.DEBUG) WebView.setWebContentsDebuggingEnabled(true)
                    WebView(ctx).apply {
                        // Wrap-content height makes the page's height:100% come out as 0.
                        layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
                        setBackgroundColor(AColor.TRANSPARENT)
                        isVerticalScrollBarEnabled = false
                        isHorizontalScrollBarEnabled = false
                        overScrollMode = View.OVER_SCROLL_NEVER
                        // A WebView ignores Compose's clip; round it here.
                        outlineProvider = object : ViewOutlineProvider() {
                            override fun getOutline(view: View, outline: AOutline) {
                                outline.setRoundRect(0, 0, view.width, view.height, corner)
                            }
                        }
                        clipToOutline = true
                        settings.javaScriptEnabled = true
                        settings.domStorageEnabled = true
                        settings.mediaPlaybackRequiresUserGesture = false
                        settings.allowFileAccess = false
                        settings.allowContentAccess = false
                        settings.textZoom = 100
                        // Drags on it are the game's, not the sheet's.
                        setOnTouchListener { v, e ->
                            if (e.actionMasked == MotionEvent.ACTION_DOWN) v.parent?.requestDisallowInterceptTouchEvent(true)
                            false
                        }
                        addJavascriptInterface(GameHost(game.saveKey) { m ->
                            when (m.optString("t")) {
                                "score" -> score(m.optString("text"))
                                "save" -> m.optString("json").takeIf { it.isNotEmpty() && it.length < 200_000 }
                                    ?.let { Defaults.set(game.saveKey, it) }
                                // A link the page offers (a credit): the browser, never the game's view.
                                "open" -> m.optString("url").takeIf { it.startsWith("https://") }?.let { url ->
                                    runCatching {
                                        ctx.startActivity(android.content.Intent(android.content.Intent.ACTION_VIEW, android.net.Uri.parse(url))
                                            .addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK))
                                    }
                                }
                                "haptic" -> {
                                    // The page speaks in vibration lengths, as a browser would:
                                    // the cookie's tick while working a chip loose up to a crunch
                                    // when one snaps; a stone put down on the cat's board.
                                    val ms = m.optDouble("ms", 10.0)
                                    val now = System.currentTimeMillis()
                                    if (!(ms < 6 && now - lastHaptic < 50)) {
                                        lastHaptic = now
                                        when {
                                            ms < 6 -> Haptics.impact(Haptics.Impact.Soft)
                                            ms < 12 -> Haptics.impact(Haptics.Impact.Light)
                                            ms < 20 -> Haptics.impact(Haptics.Impact.Medium)
                                            else -> Haptics.impact(Haptics.Impact.Rigid)
                                        }
                                    }
                                }
                            }
                        }, "AlmaHost")
                        webViewClient = object : WebViewClient() {
                            override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest) =
                                game.serve(view, request)

                            // Nothing leaves the game's own files.
                            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest) =
                                request.url.host != game.host

                            override fun onRenderProcessGone(view: WebView, detail: android.webkit.RenderProcessGoneDetail?): Boolean {
                                web = null
                                generation++
                                return true
                            }
                        }
                        loadUrl(game.url(dark))
                        web = this
                    }
                },
                // Stops its sound now, not when the collector gets to it.
                onRelease = { if (web === it) web = null; it.stopLoading(); it.loadUrl("about:blank"); it.destroy() },
            )
        }
    }
}
