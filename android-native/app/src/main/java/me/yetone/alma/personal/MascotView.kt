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
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import kotlinx.coroutines.delay
import me.yetone.alma.chat.MessageRole
import me.yetone.alma.chat.PartKind
import me.yetone.alma.chat.ThreadModel
import me.yetone.alma.design.Theme

enum class MascotMood(val raw: String) {
    Idle("idle"), Listen("listen"), Think("think"), Speak("speak"), Happy("happy"),
    // feelings, read from the conversation (MascotCue)
    Shy("shy"), Angry("angry"), Busy("busy"), Relaxed("relaxed"), Embarrassed("embarrassed"), Nervous("nervous"), Scared("scared"),
}

/**
 * What a line of the conversation makes her feel. Emoji are the strongest
 * signal (Alma uses them in her own replies); then words, Chinese and
 * English. null when nothing in it is about feelings.
 */
object MascotCue {
    private class Entry(val mood: MascotMood, val emoji: List<String>, val words: List<String>)

    private val table = listOf(
        Entry(
            MascotMood.Shy, listOf("😳", "☺️", "🥰", "😊", "🙈", "💕", "❤️"),
            listOf("害羞", "脸红", "被夸", "爱你", "喜欢你", "好可爱", "真可爱", "你真好", "夸我", "真棒", "好厉害", "太厉害", "谢谢你", "辛苦了", "love you", "you're cute", "so cute", "thank you so much", "you're amazing", "good job", "well done"),
        ),
        Entry(
            MascotMood.Angry, listOf("😠", "😡", "🤬", "💢", "😤"),
            listOf("生气", "气死", "可恶", "滚", "闭嘴", "笨蛋", "蠢", "垃圾", "废物", "哼", "烦死", "你怎么又", "shut up", "stupid", "idiot", "useless", "angry", "wtf"),
        ),
        Entry(
            MascotMood.Embarrassed, listOf("😅", "🫣", "😓", "🙃", "😬"),
            listOf("尴尬", "抱歉", "对不起", "不好意思", "我搞错", "我弄错", "是我的错", "翻车", "失误", "说错了", "oops", "my bad", "sorry", "i apologize", "my mistake", "awkward"),
        ),
        Entry(
            MascotMood.Scared, listOf("😱", "😨", "😰", "👻", "💀"),
            listOf("害怕", "吓", "恐怖", "可怕", "鬼", "危险", "rm -rf", "格式化", "删库", "全部删除", "不可恢复", "无法恢复", "scary", "terrif", "dangerous", "irreversible", "can't be undone", "cannot be undone"),
        ),
        Entry(
            MascotMood.Nervous, listOf("😟", "😥", "🥺", "😖"),
            listOf("紧张", "着急", "急", "赶紧", "马上", "快点", "来不及", "截止", "deadline", "紧急", "千万别", "小心", "确认一下", "需要你确认", "urgent", "asap", "hurry", "nervous", "careful", "please confirm"),
        ),
        Entry(
            MascotMood.Relaxed, listOf("😌", "☕", "🍵", "🌙", "😴", "🛀", "🌿"),
            listOf("惬意", "放松", "休息", "慢慢来", "不急", "晚安", "睡吧", "周末", "喝茶", "咖啡", "躺平", "舒服", "悠闲", "relax", "chill", "take it easy", "good night", "weekend", "cozy"),
        ),
        Entry(
            MascotMood.Happy, listOf("😄", "😁", "🎉", "🥳", "✨", "👍", "✅", "😆", "🤩"),
            listOf("太好了", "哈哈", "开心", "高兴", "成功", "搞定", "完成了", "好耶", "棒", "恭喜", "nice", "great", "awesome", "yay", "done!", "congrat", "haha"),
        ),
    )

    fun feeling(text: String): MascotMood? {
        if (text.isEmpty()) return null
        val lower = text.lowercase()
        var best: MascotMood? = null
        var bestScore = 0
        for (e in table) {
            var score = 0
            for (x in e.emoji) if (text.contains(x)) score += 3
            for (w in e.words) if (lower.contains(w)) score += 2
            if (score > 0 && score > bestScore) { best = e.mood; bestScore = score }
        }
        return best
    }
}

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
 * talking to: her face, standing on the page. She acts out what is going
 * on (listening while you type, thinking while the computer works, talking
 * while the reply streams in, pleased when it is done).
 *
 * [model] is null while the conversation is still being opened; [title]
 * replaces her name in what TalkBack reads (the Routines page).
 */
@Composable
fun MascotBadge(
    model: ThreadModel?,
    title: String? = null,
    /** 84 over her conversation; small in the list's Alma row, where she
     *  acts out the same conversation. */
    size: androidx.compose.ui.unit.Dp = 84.dp,
    /** What she fades into at her feet: the colour behind her. */
    fadeTo: Color? = null,
) {
    /**
     * A feeling she is showing for a moment: from what you just said, from
     * what she is saying, or from how the turn ended.
     */
    var flash by remember { mutableStateOf<MascotMood?>(null) }
    /** Bumped per [show], so a newer feeling restarts the timer. */
    var flashSeq by remember { mutableIntStateOf(0) }
    var flashFor by remember { mutableLongStateOf(0L) }
    /** Text arrived in the last moment (a pause in the stream is thinking). */
    var talking by remember { mutableStateOf(false) }
    /** The current turn has run a while with tools: she is hard at work. */
    var longRun by remember { mutableStateOf(false) }
    /** Nothing has happened for a while: she settles in. */
    var lazing by remember { mutableStateOf(false) }

    fun show(feeling: MascotMood, seconds: Double) {
        flash = feeling
        flashFor = (seconds * 1000).toLong()
        flashSeq++
    }
    LaunchedEffect(flashSeq) {
        if (flashSeq == 0) return@LaunchedEffect
        delay(flashFor)
        flash = null
    }

    val lastReply = model?.messages?.lastOrNull()?.takeIf { it.role == MessageRole.Assistant }
    fun replyText(): String = lastReply?.parts?.filter { it.kind == PartKind.Text }?.joinToString("\n") { it.text } ?: ""
    val awaitingApproval = model?.isGenerating == true &&
        (lastReply?.parts?.any { it.kind == PartKind.Tool && it.state == "approval-requested" } ?: false)

    val tick = model?.streamTick ?: 0
    LaunchedEffect(model, tick) {
        val m = model
        val lastIsText = lastReply?.parts?.lastOrNull()?.kind == PartKind.Text
        if (m == null || !m.isGenerating || !lastIsText) { talking = false; return@LaunchedEffect }
        talking = true
        // What she is saying shows on her face while she says it.
        MascotCue.feeling(replyText().takeLast(160))?.let { show(it, 3.0) }
        delay(700)
        talking = false
    }
    val sendTick = model?.sendTick ?: 0
    LaunchedEffect(model, sendTick) {
        // What you just said: praise makes her shy, a snap makes her cross.
        val m = model ?: return@LaunchedEffect
        if (m.sendTick <= 0) return@LaunchedEffect
        val text = m.messages.lastOrNull { it.role == MessageRole.User }?.plainText ?: return@LaunchedEffect
        val f = MascotCue.feeling(text) ?: return@LaunchedEffect
        show(if (f == MascotMood.Happy) MascotMood.Shy else f, 2.6)
    }
    val generating = model?.isGenerating == true
    LaunchedEffect(model, generating) {
        // A turn that keeps going with tools is work, not a pause to think.
        longRun = false
        if (!generating) return@LaunchedEffect
        delay(8000)
        if (model?.messages?.lastOrNull()?.takeIf { it.role == MessageRole.Assistant }?.parts?.any { it.kind == PartKind.Tool } == true) longRun = true
    }
    val focused = model?.composerFocused == true
    LaunchedEffect(tick, sendTick, focused, generating) {
        lazing = false
        delay(75_000)
        lazing = true
    }
    LaunchedEffect(model) {
        val m = model ?: return@LaunchedEffect
        var was = m.isGenerating
        snapshotFlow { m.isGenerating }.collect { now ->
            if (was && !now) {
                val last = m.messages.lastOrNull()
                if (m.lastError != null) {
                    show(MascotMood.Embarrassed, 3.0)
                } else if (last != null && last.role == MessageRole.Assistant && last.parts.any { it.kind == PartKind.Text }) {
                    // How the reply ends is how she feels about it; a plain good answer is a smile.
                    val text = last.parts.filter { it.kind == PartKind.Text }.joinToString("\n") { it.text }
                    val f = MascotCue.feeling(text.takeLast(240)) ?: MascotMood.Happy
                    show(f, if (f == MascotMood.Relaxed) 6.0 else 2.4)
                }
            }
            was = now
        }
    }

    val target = when {
        model == null || title != null -> MascotMood.Idle
        // Waiting on you to approve something on the computer is nerve-racking.
        awaitingApproval -> MascotMood.Nervous
        flash != null -> flash!!
        model.isGenerating -> if (talking) MascotMood.Speak else if (longRun) MascotMood.Busy else MascotMood.Think
        model.composerFocused -> MascotMood.Listen
        lazing -> MascotMood.Relaxed
        else -> MascotMood.Idle
    }
    val tag = title ?: when (target) {
        MascotMood.Listen -> "Listening"
        MascotMood.Think -> "Thinking…"
        MascotMood.Busy -> "Working…"
        MascotMood.Nervous -> if (awaitingApproval) "Needs your OK" else "Alma"
        else -> "Alma"
    }

    // No disc and no name tag: she stands on the page as cut-out art, the
    // shirt fading out under her. Her face says what is going on; the words
    // are for TalkBack.
    // A WebView draws outside Compose's layers (an offscreen DstIn mask
    // clips it to a sliver), so the fade is the page colour laid over.
    val page = fadeTo ?: Theme.Personal.page
    Box(Modifier.size(size).clearAndSetSemantics { contentDescription = tag }) {
        MascotView(target, tick, Modifier.matchParentSize())
        Box(
            Modifier.matchParentSize().drawWithContent {
                drawRect(Brush.verticalGradient(0.8f to Color.Transparent, 1f to page))
            }
                // Taps go to whatever she stands in (the list's row), not
                // into the WebView: seen here, never consumed.
                .pointerInput(Unit) { awaitPointerEventScope { while (true) awaitPointerEvent(androidx.compose.ui.input.pointer.PointerEventPass.Initial) } },
        )
    }
}
