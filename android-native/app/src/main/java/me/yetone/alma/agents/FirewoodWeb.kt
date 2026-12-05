// Firewood is shapiro500's own game, played where it lives: their page
// (screen.toys/firewood) in a WebView, nothing of it copied into Alma
// (iOS: Agents/FirewoodWeb.swift). Links out of it open outside.

package me.yetone.alma.agents

import android.annotation.SuppressLint
import android.content.Intent
import android.graphics.Color as AColor
import android.graphics.Outline as AOutline
import android.net.Uri
import android.view.MotionEvent
import android.view.View
import android.view.ViewOutlineProvider
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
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
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import me.yetone.alma.design.*
import me.yetone.alma.support.Haptics

private const val FIREWOOD_URL = "https://screen.toys/firewood/"

private enum class PageState { Loading, Ready, Failed }

@SuppressLint("SetJavaScriptEnabled", "ClickableViewAccessibility")
@Composable
fun FirewoodWeb(modifier: Modifier = Modifier) {
    var state by remember { mutableStateOf(PageState.Loading) }
    // Bumped by Try Again, or when the renderer dies: a fresh WebView.
    var generation by remember { mutableIntStateOf(0) }
    val shown by animateFloatAsState(
        if (state == PageState.Ready) 1f else 0f,
        tween(200, easing = CubicBezierEasing(0.23f, 1f, 0.32f, 1f)), label = "firewoodPage",
    )
    val corner = with(LocalDensity.current) { 16.dp.toPx() }
    Box(modifier.background(Theme.Text.primary.copy(alpha = 0.04f)), contentAlignment = Alignment.Center) {
        key(generation) {
            AndroidView(
                modifier = Modifier.fillMaxSize().alpha(shown).testTag("firewoodPage"),
                factory = { ctx ->
                    WebView(ctx).apply {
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
                                if (state == PageState.Loading && Uri.parse(url ?: "").host == "screen.toys") state = PageState.Ready
                            }

                            override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                                if (request.isForMainFrame && state == PageState.Loading) state = PageState.Failed
                            }

                            override fun onRenderProcessGone(view: WebView, detail: android.webkit.RenderProcessGoneDetail?): Boolean {
                                state = PageState.Loading
                                generation++
                                return true
                            }
                        }
                        loadUrl(FIREWOOD_URL)
                    }
                },
                onRelease = { it.stopLoading(); it.destroy() },
            )
        }
        when (state) {
            PageState.Loading -> Spinner(22.dp, Theme.Text.secondary)
            PageState.Failed -> Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                T("Couldn't load", IosFont.footnote, Theme.Text.secondary, maxLines = 1)
                Box(
                    Modifier.clip(CircleShape).background(Theme.Text.primary.copy(alpha = 0.07f))
                        .pressable { Haptics.selection(); state = PageState.Loading; generation++ }
                        .padding(horizontal = 14.dp, vertical = 7.dp).testTag("firewoodRetry"),
                ) { T("Try Again", IosFont.footnote.semibold, Theme.Text.primary, maxLines = 1) }
            }
            PageState.Ready -> {}
        }
    }
}
