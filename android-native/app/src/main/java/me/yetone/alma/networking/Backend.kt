// The phone talks to exactly one Alma backend at a time. Direct = a URL the
// phone can reach (LAN / dev), Relay = the E2E tunnel. Port of
// Networking/Backend.swift.

package me.yetone.alma.networking

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.ReceiveChannel
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import me.yetone.alma.relay.RelayResponseHead
import me.yetone.alma.relay.RelayTunnel
import me.yetone.alma.relay.SocketMessage
import me.yetone.alma.relay.TunnelBody
import me.yetone.alma.relay.TunneledSocket
import me.yetone.alma.support.JsonValue
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import java.io.IOException
import java.net.URI
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

class HttpResponse(val status: Int, val headers: Map<String, String>, val body: ByteArray) {
    val json: JsonValue? get() = JsonValue.parse(body)
    val isOK: Boolean get() = status in 200..299
}

/**
 * A request through a backend that was shut down (the user switched to
 * another computer). Work that still holds the old backend (a poll
 * mid-flight, a socket redialing, a notification's action) gets this
 * instead of reaching the old computer again: the relay one would redial
 * its tunnel and keep it open for good. A cancellation, so it ends that
 * work quietly (iOS f864e267e).
 */
class BackendShutDown : kotlinx.coroutines.CancellationException("This computer's connection was closed")

interface BackendSocket {
    val messages: ReceiveChannel<SocketMessage>
    suspend fun send(text: String)
    suspend fun close()
}

interface Backend {
    val displayName: String
    val isEncrypted: Boolean
    suspend fun request(method: String, path: String, headers: Map<String, String> = emptyMap(), body: ByteArray? = null): HttpResponse
    suspend fun stream(method: String, path: String, headers: Map<String, String> = emptyMap(), body: ByteArray? = null): Pair<RelayResponseHead, TunnelBody>
    suspend fun socket(path: String): BackendSocket
    suspend fun shutdown()

    suspend fun get(path: String) = request("GET", path)
    suspend fun post(path: String, json: JsonValue) = request("POST", path, mapOf("content-type" to "application/json"), json.encoded())
    suspend fun put(path: String, json: JsonValue) = request("PUT", path, mapOf("content-type" to "application/json"), json.encoded())
    suspend fun delete(path: String) = request("DELETE", path)
}

// MARK: - Direct

class DirectBackend(base: URI) : Backend {
    val base: String = base.toString().trimEnd('/')
    private val host = base.host
    private val client = OkHttpClient.Builder()
        .connectTimeout(30, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .callTimeout(600, TimeUnit.SECONDS)
        .build()
    private val socketClient = client.newBuilder().readTimeout(0, TimeUnit.SECONDS).callTimeout(0, TimeUnit.SECONDS).build()
    @Volatile private var closed = false

    private fun enter() {
        if (closed) throw BackendShutDown()
    }

    override val displayName: String get() = host ?: base
    override val isEncrypted: Boolean get() = base.startsWith("https")

    private fun makeRequest(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Request {
        val b = Request.Builder().url(base + path)
        headers.forEach { (k, v) -> b.header(k, v) }
        val m = method.uppercase()
        val rb = when {
            body != null -> body.toRequestBody(headers.entries.firstOrNull { it.key.equals("content-type", true) }?.value?.toMediaTypeOrNull())
            m == "POST" || m == "PUT" || m == "PATCH" -> ByteArray(0).toRequestBody(null)
            else -> null
        }
        return b.method(m, rb).build()
    }

    private suspend fun execute(req: Request): Response = suspendCancellableCoroutine { cont ->
        val call = client.newCall(req)
        cont.invokeOnCancellation { call.cancel() }
        call.enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) = cont.resumeWithException(e)
            override fun onResponse(call: Call, response: Response) = cont.resume(response)
        })
    }

    private fun headersOf(r: Response) = r.headers.toMultimap().mapKeys { it.key.lowercase() }.mapValues { it.value.joinToString(", ") }

    override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
        enter()
        val r = execute(makeRequest(method, path, headers, body))
        return r.use { withContext(Dispatchers.IO) { HttpResponse(it.code, headersOf(it), it.body?.bytes() ?: ByteArray(0)) } }
    }

    override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> {
        enter()
        val r = execute(makeRequest(method, path, headers, body))
        val chunks = Channel<ByteArray>(Channel.UNLIMITED)
        val reader = Thread {
            try {
                r.body?.byteStream()?.use { s ->
                    val buf = ByteArray(4096)
                    while (true) {
                        val n = s.read(buf)
                        if (n < 0) break
                        chunks.trySend(buf.copyOf(n))
                    }
                }
                chunks.close()
            } catch (e: Throwable) {
                chunks.close(e)
            } finally {
                r.close()
            }
        }
        reader.isDaemon = true
        reader.start()
        return RelayResponseHead(r.code, headersOf(r)) to TunnelBody(chunks) { runCatching { r.close() } }
    }

    override suspend fun socket(path: String): BackendSocket {
        enter()
        val wsBase = when {
            base.startsWith("https") -> "wss" + base.removePrefix("https")
            base.startsWith("http") -> "ws" + base.removePrefix("http")
            else -> base
        }
        return DirectSocket(socketClient, wsBase + path)
    }

    override suspend fun shutdown() {
        closed = true
        client.dispatcher.cancelAll()
        socketClient.dispatcher.cancelAll()
    }
}

class DirectSocket(client: OkHttpClient, url: String) : BackendSocket {
    private val channel = Channel<SocketMessage>(Channel.UNLIMITED)
    override val messages: ReceiveChannel<SocketMessage> get() = channel
    private val ws: WebSocket = client.newWebSocket(Request.Builder().url(url).build(), object : WebSocketListener() {
        override fun onMessage(webSocket: WebSocket, text: String) {
            channel.trySend(SocketMessage.Text(text))
        }

        override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
            channel.trySend(SocketMessage.Data(bytes.toByteArray()))
        }

        override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
            webSocket.close(1000, null)
            channel.close()
        }

        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
            channel.close()
        }

        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
            channel.close()
        }
    })

    override suspend fun send(text: String) {
        if (!ws.send(text)) throw IOException("socket closed")
    }

    override suspend fun close() {
        ws.close(1000, null)
        channel.close()
    }
}

// MARK: - Relay

class RelayBackend(origin: URI, code: String) : Backend {
    val tunnel = RelayTunnel(origin, code)
    val host: String = origin.host ?: origin.toString()
    override val displayName: String get() = host
    override val isEncrypted: Boolean get() = true

    @Volatile private var closed = false

    private fun enter() {
        if (closed) throw BackendShutDown()
    }

    override suspend fun request(method: String, path: String, headers: Map<String, String>, body: ByteArray?): HttpResponse {
        enter()
        val (head, stream) = tunnel.request(method, path, headers, body)
        return HttpResponse(head.status, head.headers, stream.readAll())
    }

    override suspend fun stream(method: String, path: String, headers: Map<String, String>, body: ByteArray?): Pair<RelayResponseHead, TunnelBody> {
        enter()
        return tunnel.request(method, path, headers, body)
    }

    override suspend fun socket(path: String): BackendSocket {
        enter()
        return TunnelBackendSocket(tunnel.openSocket(path))
    }

    /** For good: the tunnel refuses to dial again (see BackendShutDown). */
    override suspend fun shutdown() {
        closed = true
        tunnel.close()
    }
}

private class TunnelBackendSocket(private val s: TunneledSocket) : BackendSocket {
    override val messages: ReceiveChannel<SocketMessage> get() = s.messages
    override suspend fun send(text: String) = s.send(text)
    override suspend fun close() = s.close(1000, "")
}
