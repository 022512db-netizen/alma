package me.yetone.alma.personal

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** Every live-avatar mood (BotAvatarLive.kt) on six shapes, and the room
 *  message header in each, light and dark: screenshots for the eye. */
@RunWith(AndroidJUnit4::class)
class BotMoodShotTest {
    @get:Rule val rule = createComposeRule()

    @Test fun moods() {
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("bot-moods")!!
        val colors = listOf("#7c8cf8", "#e8a33d", "#4bb39a", "#d8d4cc", "#2b2b30", "#c46ad8")
        val names = listOf("Writer", "Translator", "Reviewer", "Planner", "Scout")
        val shapes = BotAvatarShape.entries.take(6)
        val moods = BotMood.entries
        var dark by mutableStateOf(false)
        rule.mainClock.autoAdvance = false
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(
                    Modifier.fillMaxWidth().background(Theme.Personal.page).padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    for (mood in moods) {
                        Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                            shapes.forEachIndexed { i, sh ->
                                BotAvatarCircle(avatar = "f:${sh.id}:calm", colorHex = colors[i], size = 44.dp, mood = mood)
                            }
                        }
                    }
                    moods.forEachIndexed { i, mood ->
                        BotAuthorHeader(BotAuthorMeta("b$i", names[i].lowercase(), names[i], "f:${shapes[i].id}:happy", colors[i]), mood = mood)
                    }
                }
            }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            rule.mainClock.advanceTimeBy(1200)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "android-$scheme.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
    }
}
