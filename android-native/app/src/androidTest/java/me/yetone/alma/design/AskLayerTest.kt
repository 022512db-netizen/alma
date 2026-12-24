package me.yetone.alma.design

import android.content.res.Configuration
import android.os.SystemClock
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.view.inspector.WindowInspector
import androidx.activity.compose.setContent
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.dp
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import kotlin.math.abs

/**
 * An alert or a confirmation over a page is drawn in the page's window, where
 * and as its Dialog was (postmortem 445), and is a Dialog still wherever the
 * page's window is not the one in front.
 */
@RunWith(AndroidJUnit4::class)
class AskLayerTest {
    @get:Rule val rule = createAndroidComposeRule<androidx.activity.ComponentActivity>()
    private var open by mutableStateOf(false)
    private var picked by mutableIntStateOf(0)
    private var under by mutableIntStateOf(0)
    private var keyboard = 0
    private val two = listOf(AlertButton("Cancel", AlertButton.Role.Cancel), AlertButton("Delete", AlertButton.Role.Destructive) { picked++ })
    private val three = listOf(AlertButton("Archive") { picked++ }, AlertButton("Delete", AlertButton.Role.Destructive) { picked++ }, AlertButton("Cancel", AlertButton.Role.Cancel))

    @Before fun phone() {
        keyboard = rule.activity.resources.configuration.keyboard
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
        rule.waitUntil(5_000) { rule.runOnUiThread { rule.activity.hasWindowFocus() } }
    }

    @After fun restore() { rule.activity.resources.configuration.keyboard = keyboard }

    private val content get() = rule.activity.findViewById<ViewGroup>(android.R.id.content)
    private fun layer(): PageLayerView? = (0 until content.childCount).map(content::getChildAt).filterIsInstance<PageLayerView>().firstOrNull()
    private fun windows() = WindowInspector.getGlobalWindowViews().count { it !== rule.activity.window.decorView && it.isAttachedToWindow }
    private fun set(value: Boolean) { rule.runOnUiThread { open = value }; rule.waitForIdle() }
    private fun gone() = rule.waitUntil(3_000) { rule.runOnUiThread { layer() == null && windows() == 0 && rule.activity.hasWindowFocus() } }

    private fun page(body: @Composable BoxScope.() -> Unit) {
        rule.setContent { Box(Modifier.fillMaxSize().clickable { under++ }, content = body) }
        rule.waitForIdle()
    }

    private fun tap(at: Offset) {
        val inst = InstrumentationRegistry.getInstrumentation()
        val t = SystemClock.uptimeMillis()
        inst.sendPointerSync(MotionEvent.obtain(t, t, MotionEvent.ACTION_DOWN, at.x, at.y, 0))
        inst.sendPointerSync(MotionEvent.obtain(t, t + 40, MotionEvent.ACTION_UP, at.x, at.y, 0))
        rule.waitForIdle()
    }

    private fun box(text: String): Rect = rule.onNodeWithText(text, useUnmergedTree = true).fetchSemanticsNode().let { Rect(it.positionOnScreen, androidx.compose.ui.geometry.Size(it.size.width.toFloat(), it.size.height.toFloat())) }

    @Test fun itStandsWhereTheDialogDid() {
        val long = "Everything said in it goes with it, on this phone and on the computer. ".repeat(4).trim()
        val kinds: List<Pair<String, @Composable () -> Unit>> = listOf(
            "alert, two side by side" to { IosAlert("Title", "Message", two, { open = false }) },
            "alert, three stacked" to { IosAlert("Title", long, three, { open = false }) },
            "alert, no message" to { IosAlert("Title", null, two, { open = false }) },
            "confirmation" to { IosConfirmationDialog("Title", "Message", three, { open = false }) },
            "confirmation, long" to { IosConfirmationDialog("Title", long, three, { open = false }) },
        )
        var kind by mutableIntStateOf(0)
        page { if (open) kinds[kind].second() }
        fun where(layered: Boolean): List<Rect> {
            set(true)
            assertEquals(layered, rule.runOnUiThread { layer() != null })
            val at = listOf("Title", "Delete").map(::box)
            set(false); gone()
            return at
        }
        for (k in kinds.indices) {
            rule.runOnUiThread { kind = k }
            val here = where(true)
            rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_QWERTY
            val dialog = where(false)
            rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
            // The system centres a window on the pixel below, Compose on the nearest.
            for ((d, l) in dialog.zip(here)) assertTrue("${kinds[k].first}: $dialog, in the page $here", d.size == l.size && (d.topLeft - l.topLeft).let { abs(it.x) <= 1 && abs(it.y) <= 1 })
        }
    }

    @Test fun aTapBesideItClosesItAndEndsThere() {
        var alert by mutableStateOf(true)
        page { if (open) if (alert) IosAlert("Title", "Message", two, { open = false }) else IosConfirmationDialog("Title", "Message", three, { open = false }) }
        for (a in listOf(true, false)) {
            rule.runOnUiThread { alert = a; under = 0 }
            set(true)
            tap(box("Title").center)
            tap(box("Message").center)
            assertTrue("a tap on its words leaves it", open)
            val beside = Offset(rule.activity.window.decorView.width / 2f, rule.activity.window.decorView.height * 0.85f)
            tap(beside)
            assertFalse(open)
            assertEquals("the page heard nothing of it", 0, under)
            tap(beside)
            assertEquals("it is out of the way while it fades", 1, under)
            assertEquals(0, picked)
            gone()
        }
    }

    @Test fun aButtonIsPressedAndItGoes() {
        page { if (open) IosAlert("Title", "Message", two, { open = false }) }
        set(true)
        rule.runOnUiThread { assertEquals("held still while it dims", View.LAYER_TYPE_HARDWARE, content.getChildAt(0).layerType) }
        tap(box("Delete").center)
        rule.waitUntil(3_000) { picked == 1 }
        assertFalse(open)
        assertEquals(0, under)
        gone()
        rule.runOnUiThread { assertEquals(View.LAYER_TYPE_NONE, content.getChildAt(0).layerType) }
    }

    @Test fun oneQuestionMayRaiseTheNext() {
        var second by mutableStateOf(false)
        page {
            if (open) IosConfirmationDialog("First", null, listOf(AlertButton("Go on") { second = true }), { open = false })
            if (second) IosAlert("Second", null, two, { second = false })
        }
        set(true)
        tap(box("Go on").center)
        rule.waitUntil(3_000) { second }
        rule.onNodeWithText("Second").assertIsDisplayed()
        Thread.sleep(400)
        rule.runOnUiThread { assertEquals("the one that left did not let go of the page", View.LAYER_TYPE_HARDWARE, content.getChildAt(0).layerType) }
        rule.runOnUiThread { rule.activity.onBackPressedDispatcher.onBackPressed() }
        rule.waitForIdle()
        assertFalse(second)
        assertFalse("the activity stays", rule.activity.isFinishing)
        gone()
        rule.runOnUiThread { assertEquals(View.LAYER_TYPE_NONE, content.getChildAt(0).layerType) }
    }

    /** A page's own alert, raised by something that came in while a sheet is up. */
    @Test fun askedUnderASheetThatIsAWindowItStandsOverIt() {
        var sheet by mutableStateOf(true)
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_QWERTY
        page {
            if (sheet) IosSheet({ sheet = false }) { Box(Modifier.size(300.dp)) }
            if (open) IosAlert("Title", "Message", two, { open = false })
        }
        rule.waitUntil(5_000) { rule.runOnUiThread { !rule.activity.hasWindowFocus() } }
        rule.activity.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
        val before = rule.runOnUiThread { windows() }
        set(true)
        rule.runOnUiThread {
            assertNull("under the sheet nobody would see it", layer())
            assertEquals(before + 1, windows())
        }
        tap(box("Delete").center)
        rule.waitUntil(3_000) { picked == 1 }
    }

    @Test fun oneThatAsksForWordsIsAWindow() {
        page { if (open) IosAlert("Title", null, two, { open = false }, field = AlertField("Name", "", {})) }
        set(true)
        rule.runOnUiThread { assertNull(layer()); assertEquals(1, windows()) }
    }
}

/** On the display's own frames: a compose rule lays the page out itself before anything is drawn. */
@RunWith(AndroidJUnit4::class)
class AskLayerFirstFrameTest {
    @Test fun itIsInPlaceInTheFirstFrameItsLayerIsIn() {
        ActivityScenario.launch(androidx.activity.ComponentActivity::class.java).use { scenario ->
            var kind by mutableStateOf("")
            val seen = ArrayList<Float>()
            scenario.onActivity { a ->
                a.resources.configuration.keyboard = Configuration.KEYBOARD_NOKEYS
                a.setContent {
                    Box(Modifier.fillMaxSize()) {
                        if (kind == "alert") IosAlert("Title", "Message", listOf(AlertButton("Fine")), { kind = "" })
                        if (kind == "confirmation") IosConfirmationDialog("Title", "Message", listOf(AlertButton("Fine")), { kind = "" })
                    }
                }
            }
            fun PageLayerView.title(): Float? {
                var y: Float? = null
                fun walk(n: androidx.compose.ui.semantics.SemanticsNode) {
                    if (n.config.getOrNull(androidx.compose.ui.semantics.SemanticsProperties.Text)?.any { it.text == "Title" } == true) y = n.positionInRoot.y
                    n.children.forEach(::walk)
                }
                (getChildAt(0) as? androidx.compose.ui.node.RootForTest)?.let { walk(it.semanticsOwner.unmergedRootSemanticsNode) }
                return y
            }
            var watching = false
            for (k in listOf("alert", "confirmation", "alert", "confirmation")) {
                Thread.sleep(700)
                scenario.onActivity { a ->
                    val content = a.findViewById<ViewGroup>(android.R.id.content)
                    fun layer() = (0 until content.childCount).firstNotNullOfOrNull { (content.getChildAt(it) as? PageLayerView)?.takeIf { l -> l.shown } }
                    seen.clear()
                    if (!watching) content.viewTreeObserver.addOnDrawListener { layer()?.let { seen += it.title() ?: -1f } }
                    watching = true
                    kind = k
                }
                Thread.sleep(700)
                scenario.onActivity { a ->
                    assertTrue("$k: in the page's window", seen.isNotEmpty())
                    val rest = seen.last()
                    // What growing into place moves it, and no more: never from under the bars.
                    val slack = 24 * a.resources.displayMetrics.density
                    assertTrue("$k: $seen, at rest $rest", rest > 0 && seen.all { abs(it - rest) < slack })
                    kind = ""
                }
            }
        }
    }
}
