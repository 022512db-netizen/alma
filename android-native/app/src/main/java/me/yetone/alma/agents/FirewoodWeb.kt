// Firewood is shapiro500's own game, played where it lives: their page
// (screen.toys/firewood) in a WebView, nothing of it copied into Alma
// (iOS: Agents/FirewoodWeb.swift). Links out of it open outside. The page is
// kept for the app's life, so the pile outlasts a game switch.

package me.yetone.alma.agents

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.content.MutableContextWrapper
import android.graphics.Color as AColor
import android.graphics.Outline as AOutline
import android.net.Uri
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.view.ViewOutlineProvider
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import me.yetone.alma.design.*
import me.yetone.alma.support.Haptics

private const val FIREWOOD_URL = "https://screen.toys/firewood/"

enum class FirewoodState { Loading, Ready, Failed }

/**
 * One page for the life of the app, so the pile of split wood is still there
 * after another game, or after the sheet was closed (iOS: FirewoodKeeper).
 * The page keeps no save of its own, so it can't outlive the app. Off screen
 * its sound is held (the page's background music loops) and it is paused.
 * The WebView's context follows the activity showing it, the application
 * while none does, so a recreated activity isn't held on to.
 */
@SuppressLint("SetJavaScriptEnabled", "ClickableViewAccessibility")
object FirewoodKeeper {
    var state by mutableStateOf(FirewoodState.Loading)
        private set
    /** Bumped when the renderer dies: a fresh WebView. */
    var generation by mutableIntStateOf(0)
        private set
    private var web: WebView? = null
    private var host: MutableContextWrapper? = null

    /** Holds the page's Web Audio while it is off screen. Ours, around their
     *  page: it only remembers each AudioContext the page makes. */
    private const val SOUND_HOLD = """
(() => {
  const all = []; let held = false;
  for (const k of ['AudioContext', 'webkitAudioContext']) {
    const C = window[k]; if (!C) continue;
    window[k] = class extends C { constructor(...a) { super(...a); all.push(this); if (held) this.suspend(); } };
  }
  window.__almaHold = h => { held = h; for (const c of all) { try { h ? c.suspend() : c.resume(); } catch (e) {} } };
})();
"""

    /** The page, taken from wherever it was last shown, or made and loaded. */
    fun page(context: Context): WebView {
        web?.let { w ->
            (w.parent as? ViewGroup)?.removeView(w)
            host?.baseContext = context
            w.onResume()
            w.evaluateJavascript("window.__almaHold && __almaHold(false)", null)
            return w
        }
        val wrapper = MutableContextWrapper(context)
        val corner = 16f * context.resources.displayMetrics.density
        // Debug builds: chrome://inspect reaches the page.
        if (me.yetone.alma.BuildConfig.DEBUG) WebView.setWebContentsDebuggingEnabled(true)
        val w = WebView(wrapper).apply {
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
            // Drags on it are the game's (it turns the round), not the sheet's.
            setOnTouchListener { v, e ->
                if (e.actionMasked == MotionEvent.ACTION_DOWN) v.parent?.requestDisallowInterceptTouchEvent(true)
                false
            }
            if (WebViewFeature.isFeatureSupported(WebViewFeature.DOCUMENT_START_SCRIPT)) {
                WebViewCompat.addDocumentStartJavaScript(this, SOUND_HOLD, setOf("https://screen.toys"))
            }
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                    val url = request.url
                    val own = url.host == "screen.toys" && (url.path ?: "").startsWith("/firewood")
                    if (own && !request.hasGesture()) return false
                    // The author, more toys, the App Store: outside.
                    runCatching {
                        view.context.startActivity(Intent(Intent.ACTION_VIEW, url).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                    }
                    return true
                }

                // Shown as soon as its page is drawn: the page then counts its
                // own 3D assets in (its window load waits for all of them).
                override fun onPageCommitVisible(view: WebView, url: String?) {
                    if (view === web && state == FirewoodState.Loading && Uri.parse(url ?: "").host == "screen.toys") state = FirewoodState.Ready
                }

                override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                    if (view === web && request.isForMainFrame && state == FirewoodState.Loading) state = FirewoodState.Failed
                }

                // A crashed page comes back by itself (its pile is gone with it).
                override fun onRenderProcessGone(view: WebView, detail: android.webkit.RenderProcessGoneDetail?): Boolean {
                    if (view === web) {
                        web = null
                        host = null
                        state = FirewoodState.Loading
                        generation++
                    }
                    (view.parent as? ViewGroup)?.removeView(view)
                    view.destroy()
                    return true
                }
            }
            loadUrl(FIREWOOD_URL)
        }
        web = w
        host = wrapper
        return w
    }

    /** Taken off screen, not thrown away. */
    fun hidden(view: View) {
        (view.parent as? ViewGroup)?.removeView(view)
        val w = web ?: return
        if (view !== w) return
        w.evaluateJavascript("window.__almaHold && __almaHold(true)", null)
        w.onPause()
        host?.let { it.baseContext = it.applicationContext }
    }

    fun retry() {
        state = FirewoodState.Loading
        web?.loadUrl(FIREWOOD_URL)
    }
}

@Composable
fun FirewoodWeb(modifier: Modifier = Modifier) {
    val state = FirewoodKeeper.state
    val shown by animateFloatAsState(
        if (state == FirewoodState.Ready) 1f else 0f,
        tween(200, easing = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)), label = "firewoodPage",
    )
    Box(modifier.background(Theme.Text.primary.copy(alpha = 0.04f)), contentAlignment = Alignment.Center) {
        key(FirewoodKeeper.generation) {
            AndroidView(
                modifier = Modifier.fillMaxSize().alpha(shown).testTag("firewoodPage"),
                factory = { ctx -> FirewoodKeeper.page(ctx) },
                // Another game or a closed sheet leaves the pile where it was.
                onRelease = { FirewoodKeeper.hidden(it) },
            )
        }
        when (state) {
            FirewoodState.Loading -> Spinner(22.dp, Theme.Text.secondary)
            FirewoodState.Failed -> Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                T("Couldn't load", IosFont.footnote, Theme.Text.secondary, maxLines = 1)
                Box(
                    Modifier.clip(CircleShape).background(Theme.Text.primary.copy(alpha = 0.07f))
                        .pressable { Haptics.selection(); FirewoodKeeper.retry() }
                        .padding(horizontal = 14.dp, vertical = 7.dp).testTag("firewoodRetry"),
                ) { T("Try Again", IosFont.footnote.semibold, Theme.Text.primary, maxLines = 1) }
            }
            FirewoodState.Ready -> {}
        }
    }
}
