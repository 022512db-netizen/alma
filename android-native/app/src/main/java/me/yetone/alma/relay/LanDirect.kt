// LAN-direct: when the phone shares a network with the Mac, the tunnel skips
// the relay and dials the Mac's own E2E WebSocket (ws://host:port/__alma_e2e__).
// Same handshake, same frames; the pairing code still authenticates. Port of
// Relay/LanDirect.swift.

package me.yetone.alma.relay

import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import me.yetone.alma.support.Defaults
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.Platform
import java.net.InetSocketAddress
import java.net.URI
import java.util.concurrent.atomic.AtomicLong

/** Which road the tunnel is on. */
enum class TunnelRoute { Direct, Relay }

/** Where the Mac's LAN server listens: `<hostname>.local` first, then its
 *  private IPv4s. [tailnet]: its Tailscale addresses, tried only when no
 *  [hosts] entry answers (a proxy app answers TCP for any address, so mixed
 *  in they could win the race at home and fail the handshake). */
data class LanCandidates(val port: Int, val hosts: List<String>, val tailnet: List<String> = emptyList()) {
    fun url(host: String): URI? = try {
        val h = if (host.contains(':') && !host.startsWith("[")) "[$host]" else host
        URI("ws://$h:$port/__alma_e2e__")
    } catch (_: Throwable) {
        null
    }

    fun toJson(): JsonValue =
        if (tailnet.isEmpty()) JsonValue.of("port" to port, "hosts" to hosts)
        else JsonValue.of("port" to port, "hosts" to hosts, "tailnet" to tailnet)

    companion object {
        /** The body of GET /__alma_lan__: an object, or `null` when there's no LAN server. */
        fun from(json: JsonValue?): LanCandidates? {
            val port = json?.get("port")?.int ?: return null
            if (port !in 1..65535) return null
            val hosts = json["hosts"]?.array?.mapNotNull { it.string }?.filter { it.isNotEmpty() } ?: return null
            if (hosts.isEmpty()) return null
            val tailnet = json["tailnet"]?.array?.mapNotNull { it.string }?.filter { it.isNotEmpty() } ?: emptyList()
            return LanCandidates(port, hosts, tailnet)
        }
    }
}

/** The last candidates each pairing's Mac reported, keyed by a hash of its routing token. */
object LanCandidateStore {
    private fun key(code: String): String {
        val digest = RelayCrypto.sha256(RelayCrypto.routingToken(code).toByteArray())
        return "relay.lan." + digest.take(8).joinToString("") { "%02x".format(it) }
    }

    fun load(code: String): LanCandidates? = LanCandidates.from(Defaults.json(key(code)))

    fun save(c: LanCandidates?, code: String) = Defaults.setJson(key(code), c?.toJson())
}

/**
 * The phone's current network, as far as LAN-direct cares.
 *
 * [local]: the Mac may be reachable directly: the default network runs over
 * Wi-Fi or Ethernet, or through a VPN on the phone (Surge, Clash, Tailscale,
 * a WireGuard tunnel). A VPN over Wi-Fi still has the Wi-Fi under it; one
 * over cellular may route to the Mac's network (Surge's Ponte, a home
 * WireGuard), so it is worth a probe too. Cellular alone never is.
 *
 * [tunnelOnly]: through a VPN with no Wi-Fi/Ethernet under it. The direct
 * road, if any, rides the VPN over cellular, so [network] is the VPN itself.
 */
data class NetworkSnapshot(
    val local: Boolean,
    val key: String,
    val network: Network?,
    val tunnelOnly: Boolean = false,
    /** The VPN when one is the default network: Tailscale's tailnet is only
     *  reachable through it, while [network] may be the Wi-Fi under it. The
     *  LAN hosts are tried through it too when the Wi-Fi road fails. */
    val vpn: Network? = null,
) {
    override fun equals(other: Any?): Boolean =
        other is NetworkSnapshot && other.local == local && other.key == key && other.tunnelOnly == tunnelOnly
    override fun hashCode(): Int = (key.hashCode() * 31 + local.hashCode()) * 31 + tunnelOnly.hashCode()
    override fun toString(): String = "${if (local) "local" else "not local"}${if (tunnelOnly) " (VPN on cellular)" else ""} [$key]"

    companion object {
        val offline = NetworkSnapshot(false, "offline", null)

        /** [lanUnderVpn]: a VPN app (Surge, Clash, a WireGuard tunnel) is the
         *  default network, but Wi-Fi or Ethernet is up under it. The phone is
         *  still on the LAN, so it counts as local; the probe keeps cellular
         *  out (iOS d6ff4843). A VPN with no LAN under it counts as local too,
         *  [tunnelOnly] (iOS 8cafc10e5). */
        fun of(network: Network?, caps: NetworkCapabilities?, props: LinkProperties?, lanUnderVpn: Boolean = false): NetworkSnapshot {
            if (network == null || caps == null) return offline
            val gateways = props?.routes?.filter { it.hasGateway() }?.map { it.gateway?.hostAddress ?: "" } ?: emptyList()
            return make(
                network,
                usesLan = caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET),
                usesVpn = caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN),
                lanUnderVpn = lanUnderVpn,
                iface = props?.interfaceName,
                gateways = gateways,
            )
        }

        /** [of] without the Android types, for tests. */
        fun make(network: Network?, usesLan: Boolean, usesVpn: Boolean, lanUnderVpn: Boolean, iface: String?, gateways: List<String>): NetworkSnapshot {
            val tunnelOnly = usesVpn && !usesLan && !lanUnderVpn
            val local = usesLan || usesVpn
            val key = if (tunnelOnly) (listOf("tunnel") + listOfNotNull(iface)).joinToString(",")
            else (listOfNotNull(if (local) iface else null) + "gw" + gateways.sorted()).joinToString(",")
            return NetworkSnapshot(local, key, network, tunnelOnly)
        }
    }
}

/** The default network, readable from anywhere, with changes going to one handler. */
class NetworkWatch {
    private val cm = Platform.context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
    @Volatile var current: NetworkSnapshot? = null
        private set
    @Volatile private var handler: ((NetworkSnapshot) -> Unit)? = null
    private var caps: NetworkCapabilities? = null
    private var props: LinkProperties? = null
    private var network: Network? = null

    private val callback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(n: Network) = synchronized(this@NetworkWatch) {
            network = n; caps = cm.getNetworkCapabilities(n); props = cm.getLinkProperties(n); publish()
        }
        override fun onCapabilitiesChanged(n: Network, c: NetworkCapabilities) = synchronized(this@NetworkWatch) {
            network = n; caps = c; publish()
        }
        override fun onLinkPropertiesChanged(n: Network, lp: LinkProperties) = synchronized(this@NetworkWatch) {
            network = n; props = lp; publish()
        }
        override fun onLost(n: Network) = synchronized(this@NetworkWatch) {
            if (network == n) { network = null; caps = null; props = null }
            publish()
        }
    }

    init {
        runCatching { cm.registerDefaultNetworkCallback(callback) }
    }

    private fun publish() {
        val lan = lanUnderVpn()
        var s = NetworkSnapshot.of(network, caps, props, lan != null)
        // Under a VPN the probe and the direct socket go out on the Wi-Fi
        // itself first: through the VPN a proxy app may send 192.168.x.x to
        // its server, or nowhere. The VPN is the second road (see
        // LanProbe.lanRoads), for one that keeps apps off the Wi-Fi.
        if (lan != null && s.local) s = NetworkSnapshot(true, s.key, lan, vpn = network)
        else if (s.tunnelOnly) s = s.copy(vpn = network)
        val changed = current != s || current?.network != s.network || current?.vpn != s.vpn
        current = s
        if (changed) handler?.invoke(s)
    }

    /** The Wi-Fi or Ethernet network up under a VPN that is the default network. */
    private fun lanUnderVpn(): Network? {
        if (caps?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) != true) return null
        @Suppress("DEPRECATION")
        return runCatching {
            cm.allNetworks.firstOrNull { n ->
                val c = cm.getNetworkCapabilities(n) ?: return@firstOrNull false
                !c.hasTransport(NetworkCapabilities.TRANSPORT_VPN) &&
                    (c.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || c.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET))
            }
        }.getOrNull()
    }

    fun onChange(h: (NetworkSnapshot) -> Unit) {
        handler = h
    }

    suspend fun current(waitingUpToMs: Long): NetworkSnapshot? {
        val deadline = System.currentTimeMillis() + waitingUpToMs
        while (System.currentTimeMillis() < deadline) {
            current?.let { return it }
            delay(20)
        }
        return current
    }

    fun close() = runCatching { cm.unregisterNetworkCallback(callback) }
}

object LanProbe {
    /** Where the direct road goes: the host that answered, and the network to reach it on. */
    data class Reach(val host: String, val network: Network, val tailnet: Boolean = false)

    /**
     * The networks the LAN [LanCandidates.hosts] are tried on, in order: the
     * Wi-Fi under a VPN first, then the VPN itself. A VPN that doesn't allow
     * bypassing it (FlClash, Clash Meta and others, unless set otherwise)
     * lets no app socket onto the Wi-Fi below: binding one fails with EPERM,
     * and Android destroys the ones already bound when the VPN comes up. Set
     * to leave private addresses out of the tunnel, that VPN still sends
     * 192.168.x.x straight onto the LAN, the way the phone's browser
     * reaches the computer; tried only on Wi-Fi alone, the phone settled
     * on the relay at home (Discord: flyingcrp, Xiaomi + FlClash). A proxy
     * that answers TCP for any address only wins the probe here; the
     * handshake, which the pairing code authenticates, turns it away.
     */
    fun <N> lanRoads(network: N?, vpn: N?): List<N> = listOfNotNull(network, vpn?.takeIf { it != network })

    /** The first of [roads] on which [probe] finds a host, in order: a later
     *  road is tried only when every earlier one found none. */
    suspend fun <N> firstOnRoads(roads: List<N>, probe: suspend (N) -> String?): Pair<String, N>? {
        for (n in roads) probe(n)?.let { return it to n }
        return null
    }

    /** The LAN [LanCandidates.hosts] first, over [lanRoads]; when none
     *  answers, the tailnet addresses through the VPN. `lanOnly` leaves the
     *  tailnet out (it was slower than the relay a moment ago). */
    suspend fun reach(c: LanCandidates, net: NetworkSnapshot, timeoutMs: Long, lanOnly: Boolean = false): Reach? {
        firstOnRoads(lanRoads(net.network, net.vpn)) { n -> firstReachable(c, n, timeoutMs) }
            ?.let { (host, n) -> return Reach(host, n) }
        if (lanOnly) return null
        val vpn = net.vpn ?: return null
        if (c.tailnet.isEmpty()) return null
        return firstReachable(c.copy(hosts = c.tailnet), vpn, timeoutMs)?.let { Reach(it, vpn, tailnet = true) }
    }

    /** The first candidate host that accepts a TCP connection within `timeoutMs`,
     *  all tried at once, over the local network only (never cellular). */
    suspend fun firstReachable(c: LanCandidates, network: Network?, timeoutMs: Long): String? {
        if (network == null) return null
        val winner = CompletableDeferred<String?>()
        return withTimeoutOrNull(timeoutMs) {
            coroutineScope {
                val jobs = c.hosts.map { host ->
                    launch(Dispatchers.IO) {
                        if (reachable(host, c.port, network, timeoutMs)) winner.complete(host)
                    }
                }
                launch {
                    jobs.forEach { it.join() }
                    winner.complete(null)
                }
                val r = winner.await()
                coroutineContext.cancelChildren()
                r
            }
        }
    }

    private suspend fun reachable(host: String, port: Int, network: Network, timeoutMs: Long): Boolean = withContext(Dispatchers.IO) {
        try {
            network.socketFactory.createSocket().use { s ->
                val addr = network.getAllByName(host).firstOrNull() ?: return@withContext false
                s.connect(InetSocketAddress(addr, port), timeoutMs.toInt())
                true
            }
        } catch (_: Throwable) {
            false
        }
    }
}

/** A window during which a tunnel close is the tunnel changing roads on purpose. */
class RouteSwitchMarker {
    private val until = AtomicLong(0)
    fun mark(forMs: Long) = until.set(System.currentTimeMillis() + forMs)
    val active: Boolean get() = System.currentTimeMillis() < until.get()
}
