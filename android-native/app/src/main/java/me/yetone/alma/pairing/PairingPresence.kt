package me.yetone.alma.pairing

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import me.yetone.alma.relay.RelayCrypto
import okhttp3.OkHttpClient
import okhttp3.Request
import java.net.URI
import java.util.concurrent.TimeUnit

/**
 * Port of Pairing/PairingPresence.swift: whether a paired computer the phone
 * is not showing is online, for the dots in Settings → Your Devices (Discord:
 * jjb). The relay answers for a desktop that is away itself, with a 502 that
 * carries `x-alma-tunnel-offline`; any other answer came from the desktop
 * (which turns away a plain request on an E2E pairing with a 403). A LAN
 * pairing is asked for /api/health directly.
 */
enum class PairingPresence { Online, Offline }

object PairingPresenceProbe {
    const val OFFLINE_HEADER = "x-alma-tunnel-offline"
    private const val TIMEOUT_S = 8L

    private val client by lazy {
        OkHttpClient.Builder()
            .connectTimeout(TIMEOUT_S, TimeUnit.SECONDS)
            .readTimeout(TIMEOUT_S, TimeUnit.SECONDS)
            .callTimeout(TIMEOUT_S, TimeUnit.SECONDS)
            .build()
    }

    fun url(link: PairingLink): String? {
        val t = link.target
        if (link.e2e) {
            val scheme = if (t.scheme == "http" || t.scheme == "ws") "http" else "https"
            val host = t.host ?: return null
            val port = if (t.port != -1) ":${t.port}" else ""
            return "$scheme://$host$port/c/${RelayCrypto.routingToken(link.code)}/__alma_presence__"
        }
        return t.toString().trimEnd('/') + "/api/health"
    }

    /** null: no answer (no network, the relay unreachable): nothing is known. */
    fun classify(e2e: Boolean, status: Int?, offlineHeader: Boolean): PairingPresence? {
        if (status == null) return if (e2e) null else PairingPresence.Offline
        if (e2e) return if (offlineHeader) PairingPresence.Offline else PairingPresence.Online
        return if (status in 200..299) PairingPresence.Online else PairingPresence.Offline
    }

    suspend fun probe(link: PairingLink): PairingPresence? = withContext(Dispatchers.IO) {
        val url = url(link) ?: return@withContext null
        try {
            client.newCall(Request.Builder().url(url).get().build()).execute().use { r ->
                classify(link.e2e, r.code, r.header(OFFLINE_HEADER) != null)
            }
        } catch (_: Exception) {
            classify(link.e2e, null, false)
        }
    }
}
