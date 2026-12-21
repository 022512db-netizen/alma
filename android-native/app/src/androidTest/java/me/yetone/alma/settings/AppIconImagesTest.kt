package me.yetone.alma.settings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import me.yetone.alma.app.AppIconChoice
import me.yetone.alma.app.AppIconImages
import me.yetone.alma.app.AppIconManager
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** PM-388: the app icon is decoded once, at the size it is shown, not on every Settings open. */
@RunWith(AndroidJUnit4::class)
class AppIconImagesTest {
    @get:Rule val rule = createComposeRule()

    @Test fun decodedOnceAtTheShownSize() {
        val res = AppIconChoice.Default.pickerDrawableRes
        val a = AppIconImages.get(res, 63)
        val b = AppIconImages.get(res, 63)
        assertSame(a, b)
        // The 1024 px artwork comes back at 64 px, not 1024.
        assertTrue("width ${a.width}", a.width in 63 until 126)
    }

    @Test fun settingsOpensDoNotDecodeAgain() {
        var shown by mutableStateOf(true)
        rule.setContent { if (shown) AppIconThumbnail(AppIconManager.current, 24.dp) }
        rule.waitForIdle()
        val before = AppIconImages.decodes
        repeat(4) {
            rule.runOnIdle { shown = false }; rule.waitForIdle()
            rule.runOnIdle { shown = true }; rule.waitForIdle()
        }
        assertEquals(before, AppIconImages.decodes)
    }
}
