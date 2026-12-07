package me.yetone.alma.artifacts

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.support.JsonValue
import org.junit.Test
import org.junit.runner.RunWith

/** The remote desktop keyboard never opens or closes automatically when the
 *  computer's focus moves — it is always controlled manually. */
@RunWith(AndroidJUnit4::class)
class ScreenAutoKeyboardTest {
    private fun focus(live: ScreenLiveModel, editable: Boolean, secure: Boolean = false, after: String?) {
        val json = if (after != null) {
            JsonValue.of("type" to "focus", "editable" to editable, "secure" to secure, "after" to after)
        } else {
            JsonValue.of("type" to "focus", "editable" to editable, "secure" to secure)
        }
        live.debugReceive(json)
    }

    private fun onMain(block: () -> Unit) = InstrumentationRegistry.getInstrumentation().runOnMainSync(block)

    @Test fun focusNeverRaisesKeyboard() = onMain {
        val live = ScreenLiveModel(AppModel())
        focus(live, editable = true, after = "click")
        check(!live.keyboardShown) { "a click into a field must not raise the keyboard automatically" }
        check(!live.focusSecure)

        focus(live, editable = true, secure = true, after = "key")
        check(!live.keyboardShown) { "a key moving focus into a password field must not raise the keyboard" }
        check(live.focusSecure) { "focusSecure should still reflect a password field" }

        focus(live, editable = true, after = null)
        check(!live.keyboardShown) { "a focus poll must not raise the keyboard" }
        check(!live.focusSecure)
    }

    @Test fun manualKeyboardStaysThroughFocusChanges() = onMain {
        val live = ScreenLiveModel(AppModel())
        live.toggleKeyboard()
        check(live.keyboardShown)

        focus(live, editable = false, after = null)
        check(live.keyboardShown) { "a focus poll must not dismiss a manually opened keyboard" }
        focus(live, editable = false, after = "key")
        check(live.keyboardShown) { "a key focus check must not dismiss a manually opened keyboard" }
        focus(live, editable = false, after = "click")
        check(live.keyboardShown) { "a click outside a field must not dismiss a manually opened keyboard" }

        live.toggleKeyboard()
        check(!live.keyboardShown)
        focus(live, editable = true, after = "click")
        check(!live.keyboardShown) { "clicking back into a field must not raise the keyboard" }
    }
}
