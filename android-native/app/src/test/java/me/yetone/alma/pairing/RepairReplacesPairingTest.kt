package me.yetone.alma.pairing

import me.yetone.alma.relay.Base64URL
import me.yetone.alma.relay.RelayCrypto
import me.yetone.alma.support.JsonValue
import me.yetone.alma.support.KeyValue
import me.yetone.alma.support.PairingScoped
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test
import java.net.URI
import java.time.Instant

/**
 * Discord (Android 2.1): after pairing the same computer again, the phone
 * kept the old pairing (old code, old tunnel) and sat at "Reconnecting" with
 * "Relay tunnel unresponsive" until its data was cleared. A re-pair must
 * replace the old pairing, and only once the Mac proved the old code dead.
 */
class RepairReplacesPairingTest {
    private val relay = URI("https://relay.alma.now")

    private fun pairing(id: String, code: String, name: String?, target: URI = relay) =
        Pairing(id, PairingLink(target, true, code), Instant.EPOCH, name)

    @Test fun aRepairOfTheSameComputerSupersedesTheOldPairing() {
        val old = pairing("OLD", "old-code", "yetone's Mac")
        val new = pairing("NEW", "new-code", "yetone's Mac")
        assertTrue(new.supersedes(old))
        assertEquals(listOf(old), PairingStore.superseded(new, listOf(old, new)))
    }

    @Test fun anotherComputerOrAnUnnamedPairingIsNeverSuperseded() {
        val new = pairing("NEW", "new-code", "yetone's Mac")
        // Another computer on the same relay.
        assertFalse(new.supersedes(pairing("B", "b-code", "Studio")))
        // Not yet named: nothing to match on.
        assertFalse(new.supersedes(pairing("C", "c-code", null)))
        assertFalse(pairing("N", "n-code", null).supersedes(pairing("C", "c-code", null)))
        // Same name on another relay.
        assertFalse(new.supersedes(pairing("D", "d-code", "yetone's Mac", URI("https://relay.example.com"))))
        // The same code is the same pairing row (PairingStore.save reuses it), not a re-pair.
        assertFalse(new.supersedes(pairing("E", "new-code", "yetone's Mac")))
        // Never itself.
        assertFalse(new.supersedes(new))
    }

    @Test fun replacedProofMatchesTheDesktop() {
        // node: createHmac('sha256', code).update('alma-pairing-replaced' + nonce)
        val nonce = ByteArray(16) { it.toByte() }
        val proof = RelayCrypto.pairingReplacedProof("test-code-123", nonce)
        assertEquals("4pLnIiyEgQnfpHz3WcUQW2O4lTXjbZFyyhKxU7YB5MA", Base64URL.encode(proof))
    }

    @Test fun onlyASignedPairingReplacedErrRetiresTheCode() {
        val nonce = ByteArray(16) { (it * 7).toByte() }
        val good = Base64URL.encode(RelayCrypto.pairingReplacedProof("old-code", nonce))
        fun err(message: String, proof: String?) = JsonValue.of("t" to "err", "message" to message, "proof" to proof)
        assertTrue(RelayCrypto.isPairingReplaced(err("pairing-replaced", good), "old-code", nonce))
        // The relay can't forge it: a proof for another code or nonce, or none, is just an error.
        assertFalse(RelayCrypto.isPairingReplaced(err("pairing-replaced", good), "new-code", nonce))
        assertFalse(RelayCrypto.isPairingReplaced(err("pairing-replaced", good), "old-code", ByteArray(16)))
        assertFalse(RelayCrypto.isPairingReplaced(err("pairing-replaced", null), "old-code", nonce))
        assertFalse(RelayCrypto.isPairingReplaced(err("auth-failed", good), "old-code", nonce))
    }

    private class Memory : KeyValue {
        val map = HashMap<String, String>()
        override fun get(key: String) = map[key]
        override fun set(key: String, value: String?) { if (value == null) map.remove(key) else map[key] = value }
        override fun contains(key: String) = map.containsKey(key)
    }

    private lateinit var mem: Memory
    private lateinit var saved: KeyValue

    @Before fun swap() { saved = PairingScoped.store; mem = Memory(); PairingScoped.store = mem }
    @After fun restore() { PairingScoped.store = saved }

    @Test fun theOldPairingsKeptStateMovesToTheRepair() {
        PairingScoped.set(PairingScoped.OUTBOX, "OLD", "[held]")
        PairingScoped.set(PairingScoped.MODEL, "OLD", "openai:gpt")
        PairingScoped.set(PairingScoped.MODEL, "NEW", "anthropic:claude")
        PairingScoped.adopt("OLD", "NEW")
        assertEquals("[held]", PairingScoped.get(PairingScoped.OUTBOX, "NEW"))
        // What the new pairing already has wins.
        assertEquals("anthropic:claude", PairingScoped.get(PairingScoped.MODEL, "NEW"))
        assertTrue(mem.map.keys.none { it.endsWith(".OLD") })
    }
}
