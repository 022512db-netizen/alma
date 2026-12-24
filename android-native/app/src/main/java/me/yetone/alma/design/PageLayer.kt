package me.yetone.alma.design

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.res.Configuration
import android.view.MotionEvent
import android.view.TextureView
import android.view.View
import android.view.ViewGroup
import android.view.accessibility.AccessibilityManager
import android.view.animation.DecelerateInterpolator
import androidx.activity.compose.BackHandler
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionContext
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCompositionContext
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.platform.AbstractComposeView
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat

/**
 * Something laid over the whole page in the page's own window.
 *
 * A Dialog is a window: the system has to add it, give it a surface, size it
 * and hand it the focus, several frames on the main thread before it shows
 * anything, and the page's refresh rate is up for grabs meanwhile
 * (postmortem 425). A layer is one more view over the page. It can also be
 * there before it is [shown]: composed, laid out and recorded, but clear,
 * untouchable and unread.
 *
 * It takes Back like a Dialog, hides the page from screen readers while it
 * is up, and goes with the same short fade. A touch on nothing of its own
 * closes it and ends there; not [modal], it goes on to the page under it.
 */
@Composable
internal fun PageLayer(
    host: ViewGroup, shown: Boolean, onDismiss: () -> Unit,
    modal: Boolean = true, leaveMs: Long = 150, content: @Composable () -> Unit,
) {
    val parent = rememberCompositionContext()
    val body by rememberUpdatedState(content)
    val dismiss by rememberUpdatedState(onDismiss)
    val layer = remember(host) { PageLayerView(host, parent, modal, leaveMs, { dismiss() }) { body() } }
    DisposableEffect(layer) {
        layer.arrive()
        onDispose { layer.leave() }
    }
    SideEffect { if (shown) layer.show() }
    BackHandler(enabled = shown) { onDismiss() }
}

internal object PageLayers {
    /**
     * Where a layer over [view]'s page goes, or null where only a window
     * will do: in a sheet or a cover, which is a window over the page
     * itself; with the keyboard up, which stands over everything in the
     * page's; and with a hardware keyboard or TalkBack, whose focus a
     * window takes and gives back by itself.
     */
    fun host(view: View): ViewGroup? {
        val decor = view.context.activity()?.window?.decorView ?: return null
        if (view.rootView !== decor) return null
        if (view.resources.configuration.keyboard != Configuration.KEYBOARD_NOKEYS) return null
        if (view.context.getSystemService(AccessibilityManager::class.java)?.isTouchExplorationEnabled == true) return null
        if (ViewCompat.getRootWindowInsets(view)?.isVisible(WindowInsetsCompat.Type.ime()) == true) return null
        return decor.findViewById(android.R.id.content)
    }

    private tailrec fun Context.activity(): Activity? = when (this) {
        is Activity -> this
        is ContextWrapper -> baseContext.activity()
        else -> null
    }
}

internal class PageLayerView(
    private val host: ViewGroup, parent: CompositionContext,
    private val modal: Boolean, private val leaveMs: Long,
    private val beside: () -> Unit, private val body: @Composable () -> Unit,
) : AbstractComposeView(host.context) {
    /** On screen: it takes the touches and is read aloud. */
    var shown = false
        private set
    private val quieted = ArrayList<Pair<View, Int>>()

    init {
        // Its own saved state, not the page's.
        id = View.generateViewId()
        setParentCompositionContext(parent)
        alpha = 0f
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
    }

    @Composable override fun Content() = body()

    fun arrive() = host.addView(this, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))

    fun show() {
        if (shown) return
        shown = true
        alpha = 1f
        if (modal) for (i in 0 until host.childCount) {
            val v = host.getChildAt(i)
            if (v === this) break
            quieted += v to v.importantForAccessibility
            v.importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        }
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_YES
        holdPage(true)
    }

    fun leave() {
        if (!shown) return host.removeView(this)
        shown = false
        for ((v, was) in quieted) v.importantForAccessibility = was
        quieted.clear()
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        // As a Dialog's window goes (anim/window_exit.xml).
        animate().alpha(0f).setDuration(leaveMs).setInterpolator(DecelerateInterpolator()).withEndAction {
            host.removeView(this)
            holdPage(false)
        }
    }

    /**
     * The page is one picture while something fades over it. In a window of
     * its own the dimming left the page's surface alone; in the page's, every
     * step of it drew the whole page again, bars' blur and all. A page with
     * a video in it is a new picture every frame: left as it is.
     */
    private fun holdPage(held: Boolean) {
        val all = (0 until host.childCount).map(host::getChildAt)
        // Opened again before this one was gone: that one's now.
        if (!held && all.any { it is PageLayerView && it.shown }) return
        for (v in all) if (v !is PageLayerView) v.setLayerType(if (held && !plays(v)) LAYER_TYPE_HARDWARE else LAYER_TYPE_NONE, null)
    }

    private fun plays(v: View): Boolean = v is TextureView || v is ViewGroup && (0 until v.childCount).any { plays(v.getChildAt(it)) }

    // Before it shows, and on its way out, the page under it has the touches.
    override fun dispatchTouchEvent(e: MotionEvent): Boolean {
        if (!shown) return false
        if (super.dispatchTouchEvent(e)) return true
        if (e.actionMasked == MotionEvent.ACTION_DOWN) beside()
        return modal
    }
    override fun dispatchGenericMotionEvent(e: MotionEvent) = shown && super.dispatchGenericMotionEvent(e)
}
