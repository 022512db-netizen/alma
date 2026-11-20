package me.yetone.alma.chat

import android.graphics.Bitmap
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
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
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

/** A skill picked with `/` on the desktop (`<pdf>` + slashSelectedSkills)
 *  drawn in the user bubble as a wand and the name, to look at by eye. */
@RunWith(AndroidJUnit4::class)
class SkillChipShotTest {
    @get:Rule val rule = createComposeRule()

    private fun message(id: String, text: String, skills: List<String>): ChatMessage {
        val names = skills.joinToString(",") { """{"id":"s-$it","name":"$it"}""" }
        val json = JsonValue.parse(
            """{"id":"$id","threadId":"t1","createdAt":"2026-11-20T08:00:00Z",
               "metadata":{"slashSelectedSkills":[$names]},
               "message":{"role":"user","parts":[{"type":"text","text":"$text"}]}}""",
        )
        return ChatMessage.from(json)!!
    }

    @Test fun rendersTheChip() {
        var dark by mutableStateOf(false)
        val rows = listOf(
            message("m1", "<pdf> 总结一下这个文件", listOf("pdf")),
            message("m2", "Use <docx> to rewrite this, then export with <pdf> please", listOf("docx", "pdf")),
            message("m3", "<pdf> hi, and a <div> stays as text", listOf("pdf")),
        )
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                Column(
                    Modifier.fillMaxWidth().background(Theme.Personal.page).padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    rows.forEach { MessageRow(it, isLast = false, generating = false) }
                }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("skill-shots")!!
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            rule.waitForIdle()
            Thread.sleep(300)
            val bmp = rule.onRoot().captureToImage().asAndroidBitmap()
            File(dir, "skill-$scheme.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
    }
}
