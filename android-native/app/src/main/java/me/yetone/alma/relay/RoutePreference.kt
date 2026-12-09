package me.yetone.alma.relay

import me.yetone.alma.support.Defaults
import java.util.concurrent.CopyOnWriteArrayList

/**
 * Which roads the user lets the tunnel take (Settings → Connection route).
 * Automatic tries the LAN, then Tailscale, then the relay. Away from home a
 * tailnet that reaches the Mac only through a far DERP server (a phone in
 * China, the Mac's tailnet abroad) can hold every connect for seconds and
 * drop mid-turn; people asked to turn it off. Same as iOS.
 */
enum class RoutePreference(val raw: String) {
    Automatic("automatic"),
    /** The LAN, then the relay: the Mac's tailnet addresses are never tried. */
    NoTailnet("noTailnet"),
    /** The relay only. */
    RelayOnly("relayOnly"),
    /** The Mac's tailnet addresses only: never the LAN, never the relay.
     *  With the tailnet down the connect fails instead of falling back
     *  (Discord: wk_apollo). Same as iOS. */
    TailnetOnly("tailnetOnly");

    val allowsDirect: Boolean get() = this != RelayOnly
    val allowsTailnet: Boolean get() = this == Automatic || this == TailnetOnly
    val allowsRelay: Boolean get() = this != TailnetOnly

    companion object {
        const val KEY = "relay.routePreference"
        private val listeners = CopyOnWriteArrayList<() -> Unit>()

        val current: RoutePreference
            get() = Defaults.string(KEY)?.let { s -> entries.firstOrNull { it.raw == s } } ?: Automatic

        fun set(p: RoutePreference) {
            if (p == current) return
            Defaults.set(KEY, p.raw)
            listeners.forEach { it() }
        }

        fun onChange(listener: () -> Unit) { listeners.add(listener) }
        fun removeListener(listener: () -> Unit) { listeners.remove(listener) }
    }
}

/**
 * How long a tailnet road that failed is left out of the direct checks on
 * that network. Each failure in a row waits longer, so a tailnet that keeps
 * dying is not switched back to every minute; one that held up for
 * [HEALTHY_AFTER] before dying starts over. Same as iOS.
 */
class TailnetBench {
    var strikes = 0
        private set
    var until: Long? = null
        private set

    /** `lived`: how long the failed link was up (null: it never came up), ms. */
    fun strike(now: Long, lived: Long? = null) {
        if (lived != null && lived >= HEALTHY_AFTER) strikes = 0
        strikes += 1
        until = now + STEPS[minOf(strikes, STEPS.size) - 1]
    }

    fun benched(now: Long): Boolean = until?.let { now < it } ?: false

    companion object {
        val STEPS = longArrayOf(300_000L, 900_000L, 3_600_000L)
        const val HEALTHY_AFTER = 900_000L
    }
}
