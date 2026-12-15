package me.yetone.alma.chat

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.networking.ApiError
import me.yetone.alma.networking.Backend
import me.yetone.alma.networking.BackendSocket
import me.yetone.alma.networking.HttpResponse
import me.yetone.alma.relay.RelayError
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.L10n
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class PromptOptimizeTest {
    private class FakeBackend(
        var status: Int = 200,
        var reply: JsonValue = JsonValue.of("prompt" to "Optimized prompt", "model" to "openai:gpt-4o-mini"),
    ) : Backend {
        override val displayName: String = "fake"
        override val isEncrypted: Boolean = true
        var lastMethod: String? = null
        var lastPath: String? = null
        var lastBody: JsonValue? = null

        override suspend fun request(
            method: String,
            path: String,
            headers: Map<String, String>,
            body: ByteArray?,
        ): HttpResponse {
            lastMethod = method
            lastPath = path
            lastBody = body?.let { JsonValue.parse(it) }
            return HttpResponse(status, emptyMap(), reply.encoded())
        }

        override suspend fun stream(
            method: String,
            path: String,
            headers: Map<String, String>,
            body: ByteArray?,
        ): Pair<RelayResponseHead, TunnelBody> = throw RelayError.NotConnected()

        override suspend fun socket(path: String): BackendSocket = throw RelayError.NotConnected()
        override suspend fun shutdown() {}
    }

    @Test fun apiOptimizePromptSendsPayloadAndParsesResponse() = runBlocking {
        val backend = FakeBackend(
            status = 200,
            reply = JsonValue.of("prompt" to "请优化 @[composer.go](alma://file/composer.go) 布局", "model" to "openai:gpt-4o-mini"),
        )
        val api = AlmaApi(backend)
        val res = api.optimizePrompt("优化 @[composer.go](alma://file/composer.go)", model = "openai:gpt-5", threadId = "th-9", mode = "chat")

        assertEquals("POST", backend.lastMethod)
        assertEquals("/api/prompt/optimize", backend.lastPath)
        assertEquals("优化 @[composer.go](alma://file/composer.go)", backend.lastBody?.get("prompt")?.string)
        assertEquals("openai:gpt-5", backend.lastBody?.get("model")?.string)
        assertEquals("th-9", backend.lastBody?.get("threadId")?.string)
        assertEquals("chat", backend.lastBody?.get("mode")?.string)
        assertEquals("请优化 @[composer.go](alma://file/composer.go) 布局", res.prompt)
        assertEquals("openai:gpt-4o-mini", res.model)
    }

    @Test fun apiOptimizePromptThrowsOnErrorStatus() = runBlocking {
        val backend = FakeBackend(status = 400, reply = JsonValue.of("error" to "No model configured."))
        val api = AlmaApi(backend)
        val err = runCatching { api.optimizePrompt("hello") }.exceptionOrNull()
        assertTrue(err is ApiError)
        assertEquals(400, (err as ApiError).status)
        assertEquals("No model configured.", err.message)
    }

    @Test fun optimizerPreservesReferencesSupportsUndoAndClearsOnEdit() = runBlocking {
        val opt = PromptOptimizer()
        val ref = ComposerReferenceToken(label = "Plan", uri = "alma://thread/t9", kind = "thread")
        var draft = "check @Plan"
        var tokens = listOf(ref)
        var sentPrompt = ""
        val done = CompletableDeferred<Unit>()

        opt.toggleOptimize(
            scope = this,
            draft = draft,
            tokens = tokens,
            run = { prompt ->
                sentPrompt = prompt
                AlmaApi.PromptOptimizeResult(
                    prompt = "Please review @[Plan](alma://thread/t9) and summarize edge cases.",
                    model = "openai:gpt-4o-mini",
                )
            },
            currentText = { draft },
            apply = { next, nextTokens ->
                draft = next
                tokens = nextTokens
                done.complete(Unit)
            },
        )
        done.await()

        assertEquals("check @[Plan](alma://thread/t9)", sentPrompt)
        assertEquals("Please review @Plan and summarize edge cases.", draft)
        assertEquals(listOf(ref), tokens)
        assertTrue(opt.canUndo)

        // Manual edit clears Undo.
        opt.syncDraft("$draft!")
        assertFalse(opt.canUndo)

        // Run again and verify Undo restores original draft & tokens.
        draft = "check @Plan"
        tokens = listOf(ref)
        val done2 = CompletableDeferred<Unit>()
        opt.toggleOptimize(
            scope = this,
            draft = draft,
            tokens = tokens,
            run = { AlmaApi.PromptOptimizeResult(prompt = "Better @[Plan](alma://thread/t9)") },
            currentText = { draft },
            apply = { next, nextTokens ->
                draft = next
                tokens = nextTokens
                done2.complete(Unit)
            },
        )
        done2.await()
        assertTrue(opt.canUndo)

        val restored = opt.popUndo()
        assertNotNull(restored)
        assertEquals("check @Plan", restored!!.first)
        assertEquals(listOf(ref), restored.second)
        assertFalse(opt.canUndo)
    }

    @Test fun optimizerSecondTapCancelsAndErrorsPreserveDraft() = runBlocking {
        val opt = PromptOptimizer()
        var draft = "keep my words"

        opt.toggleOptimize(
            scope = this,
            draft = draft,
            run = {
                delay(5_000)
                AlmaApi.PromptOptimizeResult(prompt = "too late")
            },
            currentText = { draft },
            apply = { next, _ -> draft = next },
        )
        assertTrue(opt.isOptimizing)

        // Second tap cancels cleanly.
        opt.toggleOptimize(
            scope = this,
            draft = draft,
            run = { AlmaApi.PromptOptimizeResult(prompt = "unused") },
            currentText = { draft },
            apply = { next, _ -> draft = next },
        )
        assertFalse(opt.isOptimizing)
        assertEquals("keep my words", draft)
        assertNull(opt.errorMessage)

        // Error preserves draft and surfaces message.
        val errSeen = CompletableDeferred<String>()
        opt.toggleOptimize(
            scope = this,
            draft = draft,
            run = { throw ApiError(500, "Backend failed") },
            currentText = { draft },
            apply = { next, _ -> draft = next },
            onError = { errSeen.complete(it) },
        )
        assertEquals("Backend failed", errSeen.await())
        assertFalse(opt.isOptimizing)
        assertEquals("keep my words", draft)
        assertEquals("Backend failed", opt.errorMessage)
        assertFalse(opt.canUndo)
    }

    @Test fun localizedStringsPresentInZhHansTable() {
        val table = L10n.Table().apply {
            for (f in listOf("zh-Hans.strings", "zh-Hans.android.strings")) {
                load(File("src/main/assets/l10n/$f").readText())
            }
        }
        assertEquals("优化提示词", table.lookup("Optimize prompt"))
        assertEquals("撤销优化", table.lookup("Undo optimization"))
        assertEquals("无法优化提示词", table.lookup("Couldn't optimize prompt"))
    }
}
