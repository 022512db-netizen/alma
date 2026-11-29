package me.yetone.alma.agents

import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.LinearGradient
import android.graphics.Paint
import android.graphics.RectF
import android.graphics.Shader
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipe
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import me.yetone.alma.design.LocalDark
import me.yetone.alma.design.Theme
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.support.JsonValue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.ByteArrayOutputStream
import java.io.File

/** A card's files, to look at by eye: the paperclip on the board's cards,
 *  the card sheet's thumbnails and file rows, and an image full screen. The
 *  images are drawn here and served as the thumb and the file. */
@RunWith(AndroidJUnit4::class)
class BoardAttachShotTest {
    @get:Rule val rule = createComposeRule()

    private fun file(id: String, name: String, kind: String, bytes: Long, mime: String?) = JsonValue.of(
        "id" to id, "name" to name, "path" to "/Users/me/Library/Application Support/alma/boards/b1/attachments/t1/$name",
        "kind" to kind, "bytes" to bytes, "mime" to mime, "addedAt" to "2026-11-29T10:00:00.000Z",
    )

    private fun card(id: String, order: Int, title: String, vararg more: Pair<String, Any?>) =
        JsonValue.of("id" to id, "boardId" to "b1", "title" to title, "column" to "todo", "order" to order.toDouble(), *more)

    private val cards = listOf(
        card(
            "t1", 0, "Match the login screen to the mockup",
            "body" to "The spacing and the button colour are off — see the screenshots and the spec.",
            "attachments" to JsonValue.Arr(
                listOf(
                    file("a_shot", "login-mockup.png", "image", 1_284_311, "image/png"),
                    file("a_now", "login-now.png", "image", 845_002, "image/png"),
                    file("a_tall", "phone.jpg", "image", 412_870, "image/jpeg"),
                    file("a_spec", "Login spec v3.pdf", "file", 2_431_118, "application/pdf"),
                    file("a_log", "crash.log", "file", 18_204, "text/plain"),
                ),
            ),
        ),
        card("t2", 1, "Fix the flaky relay reconnect test", "attachments" to JsonValue.Arr(listOf(file("a_trace", "trace.zip", "file", 5_902_113, "application/zip")))),
        card("t3", 2, "Write the 0.4.1044 release notes"),
    )

    private val boardJson = JsonValue.of(
        "id" to "b1", "name" to "Alma release", "workspace" to "alma", "parallel" to 0,
        "counts" to JsonValue.of("todo" to 3),
    )

    /** A stand-in picture: a gradient with a few cards on it, like a screen. */
    private fun picture(w: Int, h: Int, top: Int, bottom: Int, cards: Int): Bitmap {
        val bmp = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
        val c = Canvas(bmp)
        val p = Paint(Paint.ANTI_ALIAS_FLAG)
        p.shader = LinearGradient(0f, 0f, w.toFloat(), h.toFloat(), top, bottom, Shader.TileMode.CLAMP)
        c.drawRect(0f, 0f, w.toFloat(), h.toFloat(), p)
        p.shader = null
        p.color = 0xEEFFFFFF.toInt()
        val m = w * 0.08f
        val rowH = (h - m * 2) / (cards * 1.4f)
        for (i in 0 until cards) {
            val y = m + i * rowH * 1.4f
            c.drawRoundRect(RectF(m, y, w - m, y + rowH), rowH * 0.25f, rowH * 0.25f, p)
        }
        p.color = top
        c.drawRoundRect(RectF(m * 1.6f, m + rowH * 0.3f, w * 0.55f, m + rowH * 0.55f), 12f, 12f, p)
        return bmp
    }

    private fun Bitmap.bytes(format: Bitmap.CompressFormat): ByteArray =
        ByteArrayOutputStream().also { compress(format, 90, it) }.toByteArray()

    private val images: Map<String, Bitmap> by lazy {
        mapOf(
            "a_shot" to picture(1600, 1000, 0xFF6D5AE6.toInt(), 0xFF46B4F0.toInt(), 3),
            "a_now" to picture(1600, 1000, 0xFFF0784A.toInt(), 0xFFF3C34A.toInt(), 4),
            "a_tall" to picture(900, 1600, 0xFF1FA67A.toInt(), 0xFF2A6FD6.toInt(), 5),
        )
    }

    private inner class Fake(val routes: Map<String, JsonValue>) : Backend {
        override val displayName = "test"
        override val isEncrypted = false
        override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
            val m = Regex("^/api/boards/cards/[^/]+/attachments/([^/?]+)(\\?thumb=(\\d+))?$").find(path)
            if (m != null) {
                val img = images[m.groupValues[1]] ?: return HttpResponse(404, emptyMap(), "{}".toByteArray())
                val thumb = m.groupValues[3].toIntOrNull()
                if (thumb == null) return HttpResponse(200, mapOf("content-type" to "image/png"), img.bytes(Bitmap.CompressFormat.PNG))
                val f = thumb.toFloat() / maxOf(img.width, img.height)
                val small = Bitmap.createScaledBitmap(img, (img.width * f).toInt(), (img.height * f).toInt(), true)
                return HttpResponse(200, mapOf("content-type" to "image/jpeg"), small.bytes(Bitmap.CompressFormat.JPEG))
            }
            val j = routes["$method $path"] ?: return HttpResponse(404, emptyMap(), """{"error":{"code":"not_found","message":"No such board"}}""".toByteArray())
            return HttpResponse(200, mapOf("content-type" to "application/json"), j.encoded())
        }
        override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?) = throw IllegalStateException("offline")
        override suspend fun socket(path: String): BackendSocket = throw IllegalStateException("offline")
        override suspend fun shutdown() {}
    }

    @Test fun attachments() {
        val api = AlmaApi(
            Fake(
                mapOf(
                    "GET /api/boards" to JsonValue.of("boards" to JsonValue.Arr(listOf(boardJson))),
                    "GET /api/boards/b1" to JsonValue.of("board" to boardJson, "cards" to JsonValue.Arr(cards)),
                ),
            ),
        )
        val store = BoardStore(CoroutineScope(SupervisorJob() + Dispatchers.Main))
        var dark by mutableStateOf(false)
        var round by mutableIntStateOf(0)
        var ui = BoardUi()
        rule.mainClock.autoAdvance = false
        rule.setContent {
            CompositionLocalProvider(LocalDark provides dark) {
                key(round) {
                    Box(Modifier.fillMaxSize().background(Theme.Surface.background)) {
                        BoardScreen(api, store, "b1", HerdrSnapshot.empty, {}, {}, {}, ui)
                    }
                }
            }
        }
        val dir = InstrumentationRegistry.getInstrumentation().targetContext.getExternalFilesDir("board-attach-shots")!!
        dir.listFiles()?.forEach { it.delete() }
        fun settle() {
            repeat(2) {
                rule.mainClock.advanceTimeBy(900)
                rule.waitForIdle()
                Thread.sleep(300)
            }
        }
        fun save(name: String) {
            settle()
            val bmp = InstrumentationRegistry.getInstrumentation().uiAutomation.takeScreenshot()
            File(dir, "$name.png").outputStream().use { bmp.compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        for (scheme in listOf("light", "dark")) {
            dark = scheme == "dark"
            ui = BoardUi(BoardColumn.Todo)
            round++
            save("attach-1-board-$scheme")
            ui.open = "t1"
            save("attach-2-card-$scheme")
            // The sheet pulled up: every file row.
            rule.onNodeWithText("Files").performTouchInput { swipe(center, androidx.compose.ui.geometry.Offset(center.x, center.y - 1400f), durationMillis = 500) }
            save("attach-2b-card-full-$scheme")
            rule.onNodeWithContentDescription("login-mockup.png").performClick()
            save("attach-3-viewer-$scheme")
            // Back closes the viewer, then the sheet.
            InstrumentationRegistry.getInstrumentation().uiAutomation.performGlobalAction(android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_BACK)
            save("attach-4-back-$scheme")
            ui.open = null
            settle()
        }
    }
}
