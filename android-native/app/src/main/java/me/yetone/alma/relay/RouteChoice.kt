package me.yetone.alma.relay

/**
 * LAN hosts always win over the relay. A tailnet address is a road through
 * the internet, often relayed by Tailscale's DERP far from home, and can be
 * slower than Alma's relay: it is taken only when its round trip (the
 * handshake's hi → hi, the same measure the relay's dial gives) is no slower
 * than the relay's, and left again only when the relay is clearly faster, so
 * two close roads don't flap.
 */
object RouteChoice {
    /** The tailnet must be this much slower than the relay before the tunnel leaves it. */
    const val SWITCH_BACK_MARGIN = 1.3

    /** Take the tailnet over the relay? Unmeasured relay: yes, as before (the
     *  check on the tailnet road measures it and moves if it must). */
    fun preferTailnet(tailnetRttMs: Long, relayRttMs: Long?): Boolean =
        relayRttMs == null || tailnetRttMs <= relayRttMs

    /** On the tailnet: is the relay faster by more than the margin? */
    fun relayClearlyFaster(directRttMs: Long, relayRttMs: Long): Boolean =
        directRttMs > relayRttMs * SWITCH_BACK_MARGIN
}

/**
 * The relay failed on a connect that raced no direct dial. The memories
 * that kept the direct road out of the race (the relay was the road last
 * time, direct failed a moment ago, the tailnet was slower than the relay, a
 * VPN on cellular) choose between two roads; with the relay down only one is
 * left, so only the Settings switches count. Before this a relay that
 * failed at once ended the connect without the tailnet ever being tried
 * (X: tokensflow, iOS "relay failed in 28ms").
 */
object RelayFallback {
    data class Plan(val candidates: LanCandidates, val lanOnly: Boolean)

    fun plan(net: NetworkSnapshot?, c: LanCandidates?, allowsDirect: Boolean, allowsTailnet: Boolean): Plan? {
        if (!allowsDirect || net == null || c == null) return null
        // "Skip Tailscale" drops the tailnet; the Mac's public addresses stay.
        val allowed = if (allowsTailnet) c else c.withoutTailnet()
        // Hotspot with no upstream Wi-Fi/VPN: only probe hosts on the hotspot
        // subnet (plus public hosts over the cellular upstream if present).
        if (net.hotspotOnly) {
            val matched = net.hotspotCandidates(allowed)
            if (matched.isNotEmpty()) return Plan(allowed.copy(hosts = matched), lanOnly = false)
            return if ((net.network ?: net.upstream) != null && allowed.publicHosts.isNotEmpty()) Plan(allowed.publicOnly(), lanOnly = false) else null
        }
        // Off Wi-Fi with no VPN the phone reaches neither the LAN nor the
        // tailnet (Tailscale on Android is a VPN): only the public road, over cellular.
        if (!net.local) return if (net.network != null && allowed.publicHosts.isNotEmpty()) Plan(allowed.publicOnly(), lanOnly = false) else null
        if (allowed.hosts.isEmpty() && allowed.remote.isEmpty()) return null
        return Plan(allowed, lanOnly = false)
    }
}
