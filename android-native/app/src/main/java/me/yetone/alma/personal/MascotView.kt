// Alma herself: the line-art character, animated (breathing, blinking,
// glances, hair that swings when she moves her head). The animation is a
// WebGL page in the app's assets (mascot/); this hosts it and tells it
// what the conversation is doing. Port of Personal/MascotView.swift.

package me.yetone.alma.personal

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Color as AColor
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import kotlinx.coroutines.delay
import me.yetone.alma.chat.PartKind
import me.yetone.alma.chat.ThreadModel
import me.yetone.alma.design.T
import me.yetone.alma.design.Theme
import me.yetone.alma.design.sysFont

enum class MascotMood(val raw: String) { Idle("idle"), Listen("listen"), Think("think"), Speak("speak"), Happy("happy") }

/**
 * Serves the mascot folder from assets under a fixed https origin, so the
 * page and its images share an origin (WebGL refuses art it may not read,
 * and fetch does not work on file URLs).
 */
private class MascotClient(private val context: Context) : WebViewClient() {
    override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? {
        val url = request.url
        if (url.host != HOST) return null
        // Only a plain name inside the folder.
        val name = url.lastPathSegment ?: return null
        if (name.contains('/') || name.startsWith(".")) return null
        val type = when (name.substringAfterLast('.')) {
            "html" -> "text/html"
            "png" -> "image/png"
            "json" -> "application/json"
            else -> "application/octet-stream"
        }
        return try {
            WebResourceResponse(type, if (type.startsWith("text/") || type.endsWith("json")) "utf-8" else null, context.assets.open("mascot/$name"))
        } catch (_: Throwable) {
            WebResourceResponse("text/plain", "utf-8", 404, "Not Found", emptyMap(), "".byteInputStream())
        }
    }

    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean = true

    companion object {
        const val HOST = "alma-mascot.local"
    }
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
fun MascotView(mood: MascotMood, pulse: Int, modifier: Modifier = Modifier) {
    // What the page was last told, so a recomposition sends only changes.
    val sent = remember { arrayOf<Any?>(null, pulse) }
    AndroidView(
        modifier = modifier,
        factory = { ctx ->
            WebView(ctx).apply {
                setBackgroundColor(AColor.TRANSPARENT)
                isVerticalScrollBarEnabled = false
                isHorizontalScrollBarEnabled = false
                overScrollMode = WebView.OVER_SCROLL_NEVER
                isClickable = false
                isFocusable = false
                importantForAccessibility = android.view.View.IMPORTANT_FOR_ACCESSIBILITY_NO
                settings.javaScriptEnabled = true
                settings.allowFileAccess = false
                settings.allowContentAccess = false
                webViewClient = MascotClient(ctx)
                // Taps go to the badge, not the page.
                setOnTouchListener { _, _ -> false }
                loadUrl("https://${MascotClient.HOST}/index.html?embed&bust")
            }
        },
        update = { web ->
            if (sent[0] != mood) {
                sent[0] = mood
                // Kept on window too: the page may still be loading its art,
                // and picks the mood up when it is ready.
                web.evaluateJavascript("window.__mood='${mood.raw}';window.alma&&window.alma.setMood('${mood.raw}')", null)
            }
            if (sent[1] != pulse) {
                sent[1] = pulse
                web.evaluateJavascript("window.alma&&window.alma.pulse()", null)
            }
        },
        onRelease = { it.destroy() },
    )
}

/**
 * Alma at the top of her conversation, the way a chat shows who you are
 * talking to: her face, her name under it. She acts out what is going on
 * (listening while you type, thinking while the computer works, talking
 * while the reply streams in, pleased when it is done), and the name tag
 * says it in words while it lasts.
 *
 * [model] is null while the conversation is still being opened; [title]
 * replaces her name in the tag (the Routines page).
 */
@Composable
fun MascotBadge(model: ThreadModel?, title: String?) {
    var pleased by remember { mutableStateOf(false) }
    var talking by remember { mutableStateOf(false) }

    val tick = model?.streamTick ?: 0
    LaunchedEffect(model, tick) {
        val m = model
        val last = m?.messages?.lastOrNull()
        val lastIsText = last != null && last.role == me.yetone.alma.chat.MessageRole.Assistant && last.parts.lastOrNull()?.kind == PartKind.Text
        if (m == null || !m.isGenerating || !lastIsText) { talking = false; return@LaunchedEffect }
        talking = true
        delay(700)
        talking = false
    }
    LaunchedEffect(model) {
        val m = model ?: return@LaunchedEffect
        var was = m.isGenerating
        snapshotFlow { m.isGenerating }.collect { now ->
            // Only a reply that came back; a failed turn is not a win.
            val last = m.messages.lastOrNull()
            if (was && !now && m.lastError == null && last != null && last.role == me.yetone.alma.chat.MessageRole.Assistant && last.parts.any { it.kind == PartKind.Text }) {
                pleased = true
                delay(1800)
                pleased = false
            }
            was = now
        }
    }

    val target = when {
        model == null || title != null -> MascotMood.Idle
        model.isGenerating -> if (talking) MascotMood.Speak else MascotMood.Think
        pleased -> MascotMood.Happy
        model.composerFocused -> MascotMood.Listen
        else -> MascotMood.Idle
    }
    val tag = title ?: when (target) {
        MascotMood.Listen -> "Listening"
        MascotMood.Think -> "Thinking…"
        else -> "Alma"
    }

    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy((-4).dp)) {
        // No disc: she stands on the page as cut-out art, her collar
        // showing above the name tag and the shirt fading out under it.
        // A WebView draws outside Compose's layers (an offscreen DstIn mask
        // clips it to a sliver), so the fade is the page colour laid over.
        val page = Theme.Personal.page
        Box(Modifier.size(84.dp)) {
            MascotView(target, tick, Modifier.matchParentSize())
            Box(
                Modifier.matchParentSize().drawWithContent {
                    drawRect(Brush.verticalGradient(0.86f to Color.Transparent, 1f to page))
                },
            )
        }
        Box(
            Modifier.height(24.dp).personalGlass(CircleShape, shadow = false).padding(horizontal = 10.dp),
            contentAlignment = Alignment.Center,
        ) {
            AnimatedContent(tag, transitionSpec = { fadeIn(tween(200)) togetherWith fadeOut(tween(200)) }, label = "mascot-tag") { t ->
                T(t, sysFont(13, FontWeight.SemiBold), Theme.Personal.ink, maxLines = 1)
            }
        }
    }
}
