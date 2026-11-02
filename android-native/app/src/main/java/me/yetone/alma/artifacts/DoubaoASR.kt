// Doubao (Volcengine) streaming speech recognition: the big-model recognizer
// behind the Doubao keyboard, on the reader's own keys. Audio goes up a
// websocket in Volcengine's binary frame protocol as it is heard; the reply
// frames carry the full transcript so far. Mirrors iOS DoubaoASR.swift.

package me.yetone.alma.artifacts

import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.util.UUID
import java.util.concurrent.TimeUnit
import java.util.zip.GZIPInputStream
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.withTimeoutOrNull
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.Keychain
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString

// MARK: - Keys

data class DoubaoKeys(val appID: String, val accessToken: String, val resourceID: String) {
    companion object {
        /** Hourly-billed streaming recognition, the console's default product. */
        const val defaultResource = "volc.bigasr.sauc.duration"
        private const val APP = "doubao.appID"
        private const val TOKEN = "doubao.accessToken"
        private const val RESOURCE = "doubao.resourceID"

        fun field(account: String): String = Keychain.get(account) ?: ""
        fun appID() = field(APP)
        fun accessToken() = field(TOKEN)
        fun resourceID() = field(RESOURCE)

        fun setAppID(v: String) = store(v, APP)
        fun setAccessToken(v: String) = store(v, TOKEN)
        fun setResourceID(v: String) = store(v, RESOURCE)

        private fun store(value: String, account: String) {
            val v = value.trim()
            if (v.isEmpty()) Keychain.remove(account) else Keychain.set(v, account)
        }

        /** Both keys present; the resource falls back to the default. */
        fun load(): DoubaoKeys? {
            val app = appID().trim()
            val token = accessToken().trim()
            if (app.isEmpty() || token.isEmpty()) return null
            return DoubaoKeys(app, token, resourceID().trim().ifEmpty { defaultResource })
        }
    }
}

// MARK: - The pipe

class DoubaoPipe(private val keys: DoubaoKeys) : DictationPipe {
    private companion object {
        const val ENDPOINT = "wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_async"
        /** 200 ms of 16 kHz PCM16, the packet size Volcengine recommends. */
        const val PACKET = 6400
        val client: OkHttpClient by lazy {
            OkHttpClient.Builder().pingInterval(15, TimeUnit.SECONDS).readTimeout(0, TimeUnit.MILLISECONDS).build()
        }

        fun frame(type: Int, flags: Int, serialization: Int, payload: ByteArray): ByteString {
            val b = ByteBuffer.allocate(8 + payload.size)
            b.put(0x11).put(((type shl 4) or flags).toByte()).put((serialization shl 4).toByte()).put(0)
            b.putInt(payload.size)
            b.put(payload)
            return b.array().toByteString()
        }

        val setup = """{"user":{"uid":"alma-android"},"audio":{"format":"pcm","codec":"raw","rate":16000,"bits":16,"channel":1},"request":{"model_name":"bigmodel","enable_itn":true,"enable_punc":true,"enable_ddc":true,"result_type":"full"}}"""

        fun describe(code: Long, message: String): String = when (code) {
            45000001L -> "Doubao didn't accept the request: $message"
            45000002L -> "Doubao heard no speech."
            45000081L -> "Doubao timed out waiting for audio."
            else -> if (message.isNotEmpty()) "Doubao: $message" else "Doubao error $code."
        }
    }

    private sealed class Reply {
        data class Text(val text: String, val last: Boolean) : Reply()
        data class Failure(val message: String) : Reply()
    }

    private val mic = MicTap()
    private var socket: WebSocket? = null
    private val lock = Any()
    private val pending = ByteArrayOutputStream()
    @Volatile private var transcript = ""
    @Volatile private var stopping = false
    @Volatile private var finishing = false
    private val opened = CompletableDeferred<String?>()
    private val settled = CompletableDeferred<String>()

    override suspend fun start(onText: (String) -> Unit, onLevel: (Double) -> Unit, onError: (String) -> Unit) {
        val request = Request.Builder().url(ENDPOINT)
            .header("X-Api-App-Key", keys.appID)
            .header("X-Api-Access-Key", keys.accessToken)
            .header("X-Api-Resource-Id", keys.resourceID)
            .header("X-Api-Connect-Id", UUID.randomUUID().toString())
            .build()
        socket = client.newWebSocket(request, object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                webSocket.send(frame(0b0001, 0, 1, setup.toByteArray()))
            }

            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                when (val reply = parse(bytes.toByteArray())) {
                    is Reply.Text -> {
                        opened.complete(null)
                        transcript = reply.text
                        if (!stopping) onText(reply.text)
                        if (reply.last) {
                            settled.complete(reply.text)
                            webSocket.close(1000, null)
                        }
                    }
                    is Reply.Failure -> {
                        if (!opened.complete(reply.message) && !stopping && !finishing) onError(reply.message)
                        settled.complete(transcript)
                    }
                    null -> {}
                }
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                val message = when {
                    response == null -> "Couldn't reach Doubao: ${t.message ?: "no connection"}"
                    response.code == 401 || response.code == 403 -> "Doubao didn't accept these keys. Check them in Settings → Voice Input."
                    else -> "Doubao refused the connection (${response.code})."
                }
                if (!opened.complete(message) && !stopping && !finishing) onError("Lost the connection to Doubao.")
                settled.complete(transcript)
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                opened.complete(null)
                settled.complete(transcript)
            }
        })
        // The first reply (the setup's acknowledgement) or the refusal.
        opened.await()?.let { throw IllegalStateException(it) }
        if (stopping) return
        mic.start(onLevel) { buf, n ->
            val bytes = ByteArray(n * 2)
            for (i in 0 until n) {
                bytes[i * 2] = (buf[i].toInt() and 0xff).toByte()
                bytes[i * 2 + 1] = (buf[i].toInt() shr 8).toByte()
            }
            synchronized(lock) {
                pending.write(bytes)
                if (pending.size() >= PACKET) {
                    socket?.send(frame(0b0010, 0, 0, pending.toByteArray()))
                    pending.reset()
                }
            }
        }
    }

    override suspend fun finish(): String? {
        finishing = true
        mic.stop()
        synchronized(lock) {
            socket?.send(frame(0b0010, 0b0010, 0, pending.toByteArray()))
            pending.reset()
        }
        return withTimeoutOrNull(4000) { settled.await() } ?: transcript
    }

    override fun stop() {
        stopping = true
        mic.stop()
        opened.complete(null)
        socket?.cancel()
        socket = null
    }

    private fun parse(b: ByteArray): Reply? {
        if (b.size < 4) return null
        val headerSize = (b[0].toInt() and 0x0f) * 4
        val type = (b[1].toInt() and 0xff) shr 4
        val flags = b[1].toInt() and 0x0f
        val gzip = (b[2].toInt() and 0x0f) == 1
        val buf = ByteBuffer.wrap(b)
        if (b.size < headerSize) return null
        buf.position(headerSize)
        fun body(size: Int): ByteArray {
            val raw = ByteArray(minOf(size, buf.remaining())).also { buf.get(it) }
            return if (gzip) runCatching { GZIPInputStream(ByteArrayInputStream(raw)).readBytes() }.getOrDefault(raw) else raw
        }
        return when (type) {
            0b1111 -> {
                if (buf.remaining() < 8) return Reply.Failure("Doubao error.")
                val code = buf.int.toLong() and 0xffffffffL
                val size = buf.int
                Reply.Failure(describe(code, String(body(size), Charsets.UTF_8)))
            }
            0b1001 -> {
                if (flags and 1 != 0) { if (buf.remaining() < 4) return null; buf.int }
                if (buf.remaining() < 4) return null
                val size = buf.int
                val json = JsonValue.parse(body(size))
                val text = json?.get("result")?.get("text")?.string ?: transcript
                Reply.Text(text, flags and 2 != 0)
            }
            else -> null
        }
    }
}
