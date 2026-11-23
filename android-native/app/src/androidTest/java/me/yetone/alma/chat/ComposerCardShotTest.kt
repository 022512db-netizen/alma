package me.yetone.alma.chat

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performTextClearance
import androidx.compose.ui.test.performTextInput
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import me.yetone.alma.app.AppModel
import me.yetone.alma.app.LocalApp
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** The composer as a pill for one line, and as a card (field on top, +
 *  bottom-left, send bottom-right) once the words wrap; light and dark,
 *  and a frame of the move between. */
@RunWith(AndroidJUnit4::class)
class ComposerCardShotTest {
    @get:Rule val rule = createComposeRule()

    private val dir: File
        get() = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("composer-shots")!!

    private fun shot(name: String, settle: Long = 600) {
        rule.mainClock.advanceTimeBy(settle)
        val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
        File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun pillAndCard() {
        rule.mainClock.autoAdvance = false
        val app = AppModel()
        val model = ThreadModel.draft("draft-card-shot", null, app, lazy = true)
        var dark by mutableStateOf(false)
        var round by mutableIntStateOf(0)
        rule.setContent {
            CompositionLocalProvider(LocalApp provides app, LocalDark provides dark) {
                Column(Modifier.fillMaxWidth().background(Theme.Personal.page).padding(vertical = 24.dp)) {
                    key(round) { ComposerView(model) }
                }
            }
        }
        val field = rule.onNode(hasSetTextAction())
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            round++
            shot("composer-empty-$scheme")
            field.performTextInput("Can you check the build?")
            shot("composer-pill-$scheme")
            val send = rule.onNodeWithContentDescription("Send").fetchSemanticsNode().boundsInRoot
            val attach = rule.onNodeWithContentDescription("Attach").fetchSemanticsNode().boundsInRoot
            // A pill: + sits left of send, on one row.
            assertEquals(send.bottom, attach.bottom, 1f)
            field.performTextInput(" The release checksum didn't match on the Linux AppImage, and the feed still points at yesterday's build.")
            shot("composer-move-$scheme", settle = 140)
            shot("composer-card-$scheme")
            val cardSend = rule.onNodeWithContentDescription("Send").fetchSemanticsNode().boundsInRoot
            val cardAttach = rule.onNodeWithContentDescription("Attach").fetchSemanticsNode().boundsInRoot
            // A card: + bottom-left, send bottom-right, under the words.
            assertEquals(cardSend.bottom, cardAttach.bottom, 1f)
            check(cardAttach.left < cardSend.left - 200) { "+ is not on the left: $cardAttach vs $cardSend" }
            field.performTextClearance()
            shot("composer-cleared-$scheme")
        }
    }
}
