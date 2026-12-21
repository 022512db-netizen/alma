// Generative-UI widgets (the widgetRenderer tool: flowcharts, charts, small
// interactive pages). The phone has no copy of the widget stylesheet, so it
// asks the Mac for the same self-contained document the desktop renders a
// finished widget in, and shows it in a web view sized to its content.
// Port of Chat/WidgetView.swift.

package me.yetone.alma.chat

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.graphics.Color as AColor
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.view.View
import android.view.ViewGroup
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import kotlinx.coroutines.launch
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Spinner
import me.yetone.alma.design.Theme
import me.yetone.alma.support.Haptics
import me.yetone.alma.support.JsonValue
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.max

/** A finished widgetRenderer call with markup to show. */
val Part.widgetHTML: String?
    get() {
        if (!isTool || toolName != "widgetRenderer" || state == "input-streaming") return null
        val html = input["html"]?.string
        return if (html.isNullOrEmpty()) null else html
    }

private object WidgetDocumentCache {
    val documents = HashMap<String, String>()
    /** Last measured height, so a row scrolled back into view keeps its size. */
    val heights = HashMap<String, Float>()
    /** Keys the backend could not render (an older Mac without the endpoint). */
    val unsupported = HashSet<String>()
    /** How many times a widget's renderer died while it was shown (see [WidgetWebView]). */
    val crashes = HashMap<String, Int>()

    /** After this many renderer deaths the widget stays a plain tool row. */
    const val MAX_CRASHES = 2
    /** The desktop's cap on a widget frame (widget-renderer.tsx), in dp. */
    const val MAX_HEIGHT = 4000f

    fun key(html: String, dark: Boolean): String = "${if (dark) "d" else "l"}${html.hashCode()}"
}

/**
 * [part] is the widgetRenderer call, shown as its tool row where the page
 * can't be drawn; a page a herdr agent sent (AgentSentWidget) has none and
 * gives its own [fallback]. [onPrompt] takes the page's sendPrompt; null,
 * the chat's thread does.
 */
@Composable
fun WidgetView(
    part: Part?,
    html: String,
    onPrompt: ((String) -> Unit)? = null,
    fallback: @Composable () -> Unit = { if (part != null) ToolGroupRow(listOf(part)) },
) {
    val app = LocalApp.current
    val thread = LocalThread.current
    val dark = LocalDark.current
    val key = WidgetDocumentCache.key(html, dark)
    var document by remember(key) { mutableStateOf<String?>(null) }
    var unsupported by remember(key) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val context = androidx.compose.ui.platform.LocalContext.current

    fun handle(message: JsonValue) {
        when (message["type"]?.string) {
            "open-link" -> {
                val s = message["url"]?.string ?: return
                val uri = runCatching { Uri.parse(s) }.getOrNull() ?: return
                if ((uri.scheme?.lowercase() ?: "") !in listOf("http", "https")) return
                runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, uri).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
            }
            "send-prompt" -> {
                val text = message["text"]?.string
                if (text.isNullOrEmpty()) return
                if (onPrompt != null) {
                    Haptics.impact(Haptics.Impact.Light)
                    onPrompt(text)
                    return
                }
                if (thread == null) return
                Haptics.impact(Haptics.Impact.Light)
                scope.launch { thread.send(text, emptyList()) }
            }
            else -> {}
        }
    }

    val doc = document
    when {
        unsupported -> fallback()
        doc != null -> WidgetFrame(key, doc, { handle(it) }, fallback)
        else -> WidgetPlaceholder()
    }

    LaunchedEffect(key) {
        val cache = WidgetDocumentCache
        if (key in cache.unsupported) { unsupported = true; return@LaunchedEffect }
        cache.documents[key]?.let { document = it; return@LaunchedEffect }
        val api = app?.api ?: return@LaunchedEffect
        val body = JsonValue.of("html" to html, "isDark" to dark)
        try {
            val r = api.backend.post("/api/generative-ui/document", body)
            val d = if (r.isOK) r.json?.get("document")?.string else null
            if (d == null) {
                // 404 = a Mac from before the endpoint existed: keep the plain tool row.
                if (r.status == 404) { cache.unsupported.add(key); unsupported = true }
                return@LaunchedEffect
            }
            cache.documents[key] = d
            document = d
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Throwable) {
            // Tunnel hiccup: leave the placeholder; the effect reruns when the row returns.
        }
    }
}

/**
 * A widget document in a web view sized to its content. Its own messages
 * (resize) are handled here; the rest go to [onMessage]. A widget whose
 * renderer keeps dying is shown as [fallback] instead.
 */
@Composable
internal fun WidgetFrame(key: String, document: String, onMessage: (JsonValue) -> Unit, fallback: @Composable () -> Unit) {
    var height by remember(key) { mutableFloatStateOf(WidgetDocumentCache.heights[key] ?: 0f) }
    var crashes by remember(key) { mutableIntStateOf(WidgetDocumentCache.crashes[key] ?: 0) }
    if (crashes >= WidgetDocumentCache.MAX_CRASHES) { fallback(); return }

    fun handle(message: JsonValue) {
        if (message["type"]?.string != "widget-resize") { onMessage(message); return }
        val h = message["height"]?.double ?: return
        if (h <= 0) return
        // A document laid out against its own viewport can report a height
        // that never settles; the desktop caps the frame at the same height.
        val next = ceil(h).toFloat().coerceAtMost(WidgetDocumentCache.MAX_HEIGHT)
        if (abs(next - height) < 1) return
        height = next
        WidgetDocumentCache.heights[key] = next
    }

    Box(Modifier.blockSwipeReply()) {
        // A dead renderer leaves the web view unusable: a new one is built.
        androidx.compose.runtime.key(crashes) {
            WidgetWebView(
                key, document, { handle(it) },
                onGone = { crashes++; WidgetDocumentCache.crashes[key] = crashes },
                modifier = Modifier.fillMaxWidth().height(max(height, 1f).dp).alpha(if (height > 0) 1f else 0f),
            )
        }
        if (height == 0f) WidgetPlaceholder()
    }
}

@Composable
internal fun WidgetPlaceholder() {
    Box(
        Modifier.fillMaxWidth().height(120.dp).clip(RoundedCornerShape(14.dp)).background(Theme.Surface.code),
        contentAlignment = Alignment.Center,
    ) { Spinner() }
}

/**
 * The widget document posts to `window.parent`; at the top level that is the
 * page itself, so a listener relays those messages to the app.
 */
private const val widgetBridge = """
window.addEventListener('message', function (e) {
  var d = e.data;
  if (d && typeof d === 'object' && typeof d.type === 'string') {
    try { AlmaWidget.postMessage(JSON.stringify(d)); } catch (err) { /* handler gone during teardown */ }
  }
});
"""

/**
 * A widget is tapped, not hovered (iOS WidgetView.touch): no grey tap box
 * over the hit area, and a `:hover` look holds only for a pointer
 * (`@media (hover: hover)`), so a tapped button doesn't keep its hover
 * colour until the next tap. `:active` stays.
 */
internal const val widgetTouch = """
(function () {
  var st = document.createElement('style');
  st.textContent = 'html{-webkit-tap-highlight-color:transparent}';
  (document.head || document.documentElement).appendChild(st);
  document.addEventListener('touchstart', function () {}, { passive: true });
  // A slider, or anything that drags itself sideways (touch-action none or
  // pan-y), keeps its drag: the page's content swipe-back took a rightward
  // slider drag and left the page (Discord: Blues).
  function holds(el) {
    for (; el && el.nodeType === 1; el = el.parentElement) {
      if (el.tagName === 'INPUT' && el.type === 'range') return true;
      var ta = getComputedStyle(el).touchAction || '';
      if (ta === 'none' || (ta.indexOf('pan-y') >= 0 && ta.indexOf('pan-x') < 0)) return true;
    }
    return false;
  }
  document.addEventListener('touchstart', function (e) {
    try { if (holds(e.target)) AlmaWidget.hold(); } catch (err) {}
  }, { passive: true, capture: true });
  function gate(rules, owner) {
    for (var i = rules.length - 1; i >= 0; i--) {
      var r = rules[i];
      if (r.type === 1 && r.selectorText && r.selectorText.indexOf(':hover') >= 0) {
        var sel = r.selectorText, body = r.cssText.slice(r.cssText.indexOf('{'));
        var parts = sel.indexOf('(') < 0 ? sel.split(',') : [sel];
        var hover = parts.filter(function (p) { return p.indexOf(':hover') >= 0; });
        var rest = parts.filter(function (p) { return p.indexOf(':hover') < 0; });
        try {
          owner.deleteRule(i);
          owner.insertRule('@media (hover: hover){' + hover.join(',') + body + '}', i);
          if (rest.length) owner.insertRule(rest.join(',') + body, i);
        } catch (e) {}
      } else if ((r.type === 4 && !/hover/.test(r.conditionText || (r.media && r.media.mediaText) || '')) || r.type === 12) {
        gate(r.cssRules, r);
      }
    }
  }
  function run() {
    for (var k = 0; k < document.styleSheets.length; k++) {
      try { gate(document.styleSheets[k].cssRules, document.styleSheets[k]); } catch (e) {}
    }
  }
  document.addEventListener('DOMContentLoaded', run);
  window.addEventListener('load', run);
})();
"""

private val headTagRe = Regex("<head[^>]*>", RegexOption.IGNORE_CASE)

/** WKUserScript(.atDocumentStart): the bridge goes in front of the document's own scripts. */
private fun withBridge(document: String): String {
    val tag = "<script>$widgetBridge</script><script>$widgetTouch</script>"
    val head = headTagRe.find(document)
    return if (head != null) document.substring(0, head.range.last + 1) + tag + document.substring(head.range.last + 1) else tag + document
}

/**
 * Live web views by widget key. A LazyColumn disposes a row the moment it
 * scrolls away; destroying its web view there meant every return reloaded
 * the page — a blank frame, then the chart's entry animation all over again
 * (the "闪屏" report). Recent ones are kept and re-attached instead.
 */
private object WidgetWebViews {
    private const val MAX = 6
    private val views = object : LinkedHashMap<String, StaticWebView>(8, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, StaticWebView>): Boolean {
            if (size <= MAX) return false
            // Still on screen: its AndroidView's onRelease destroys it later.
            if (!eldest.value.isAttachedToWindow) release(eldest.value)
            return true
        }
    }

    /** A kept view not on screen now; the same widget shown twice gets a second one. */
    fun take(key: String): StaticWebView? =
        views[key]?.takeIf { !it.isAttachedToWindow }?.also { (it.parent as? ViewGroup)?.removeView(it) }
    fun put(key: String, web: StaticWebView) { views[key] = web }
    /** Its renderer died: never hand it out again. Destroyed now unless a row still shows it (that row's onRelease does it). */
    fun forget(web: StaticWebView) {
        views.entries.filter { it.value === web }.map { it.key }.forEach { views.remove(it) }
        if (!web.isAttachedToWindow) release(web)
    }
    fun owns(web: StaticWebView): Boolean = views.containsValue(web)
    fun release(web: StaticWebView) { web.removeJavascriptInterface("AlmaWidget"); web.destroy() }
}

/** A web view that never scrolls itself; its frame is the content height. */
private class StaticWebView(context: Context) : WebView(context) {
    var loaded: String? = null
    var onMessage: (JsonValue) -> Unit = {}
    var onGone: () -> Unit = {}
    /** A finger is down: a hold asked for after it lifts would take the next gesture. */
    var touching = false

    override fun dispatchTouchEvent(event: android.view.MotionEvent): Boolean {
        when (event.actionMasked) {
            android.view.MotionEvent.ACTION_DOWN -> touching = true
            android.view.MotionEvent.ACTION_UP, android.view.MotionEvent.ACTION_CANCEL -> touching = false
        }
        return super.dispatchTouchEvent(event)
    }

    override fun overScrollBy(deltaX: Int, deltaY: Int, scrollX: Int, scrollY: Int, scrollRangeX: Int, scrollRangeY: Int, maxOverScrollX: Int, maxOverScrollY: Int, isTouchEvent: Boolean) = false
    override fun scrollTo(x: Int, y: Int) {}
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun WidgetWebView(key: String, document: String, onMessage: (JsonValue) -> Unit, onGone: () -> Unit, modifier: Modifier) {
    AndroidView(
        factory = { ctx ->
            WidgetWebViews.take(key)?.also { it.onMessage = onMessage; it.onGone = onGone } ?: StaticWebView(ctx).apply {
                setBackgroundColor(AColor.TRANSPARENT)
                isVerticalScrollBarEnabled = false
                isHorizontalScrollBarEnabled = false
                overScrollMode = View.OVER_SCROLL_NEVER
                settings.javaScriptEnabled = true
                settings.domStorageEnabled = true
                // A widget taller than the screen otherwise rasters only the
                // visible tiles, and scrolling shows the rest blank for a frame.
                settings.offscreenPreRaster = true
                val main = Handler(Looper.getMainLooper())
                addJavascriptInterface(object {
                    @JavascriptInterface
                    fun hold() {
                        main.post { if (this@apply.touching) this@apply.parent?.requestDisallowInterceptTouchEvent(true) }
                    }

                    @JavascriptInterface
                    fun postMessage(json: String) {
                        val body = JsonValue.parse(json) ?: return
                        if (body !is JsonValue.Obj) return
                        main.post { this@apply.onMessage(body) }
                    }
                }, "AlmaWidget")
                webViewClient = object : WebViewClient() {
                    /** Plain link taps leave the widget for the system browser; the document itself never navigates. */
                    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                        if (!request.isForMainFrame) return false
                        val url = request.url
                        if ((url.scheme?.lowercase() ?: "") in listOf("http", "https")) {
                            runCatching { view.context.startActivity(Intent(Intent.ACTION_VIEW, url).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
                        }
                        return true
                    }

                    /**
                     * Android kills the WebView renderer under memory pressure
                     * (a tall flowchart pre-rastered offscreen, several widgets
                     * kept alive), and a page can crash it. Every WebView it
                     * served is told; unless each one answers true, Android
                     * kills the whole app too ("Render process ... wasn't
                     * handled by all associated webviews, killing application"):
                     * the chat crashed as soon as a flowchart scrolled in.
                     */
                    override fun onRenderProcessGone(view: WebView, detail: android.webkit.RenderProcessGoneDetail?): Boolean {
                        val web = view as? StaticWebView ?: return true
                        // A kept view off screen is just dropped; a shown one is rebuilt by its row.
                        val shown = web.isAttachedToWindow
                        WidgetWebViews.forget(web)
                        val gone = web.onGone
                        web.onGone = {}
                        if (shown) main.post { gone() }
                        return true
                    }
                }
                this.onMessage = onMessage
                this.onGone = onGone
                loadDataWithBaseURL(null, withBridge(document), "text/html", "utf-8", null)
                loaded = document
            }.also { WidgetWebViews.put(key, it) }
        },
        update = { web ->
            web.onMessage = onMessage
            web.onGone = onGone
            if (web.loaded != document) {
                web.loaded = document
                web.loadDataWithBaseURL(null, withBridge(document), "text/html", "utf-8", null)
            }
        },
        onRelease = { web -> if (!WidgetWebViews.owns(web)) WidgetWebViews.release(web) },
        modifier = modifier,
    )
}
