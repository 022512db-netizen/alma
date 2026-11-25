package me.yetone.alma.relay

import android.content.Context
import android.net.ConnectivityManager
import android.util.Log
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import java.net.Inet4Address
import java.net.InetAddress
import java.net.ServerSocket

/** The LAN probe on Android's own resolver and sockets: the Mac's `.local`
 *  name and a dead address beside the one that answers. */
@RunWith(AndroidJUnit4::class)
class LanProbeDeviceTest {
    private val cm = InstrumentationRegistry.getInstrumentation().targetContext
        .getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager

    @Test fun theAddressThatAnswersWinsBesideASlowNameAndADeadAddress() = runBlocking {
        val n = cm.activeNetwork!!
        val ip = cm.getLinkProperties(n)!!.linkAddresses.map { it.address }.first { it is Inet4Address }.hostAddress!!
        val name = "no-such-mac-${System.nanoTime()}.local"
        val t0 = System.currentTimeMillis()
        val resolved = runCatching { n.getAllByName(name).toList() }
        Log.i("LanProbeDeviceTest", "resolving $name took ${System.currentTimeMillis() - t0}ms: $resolved")
        ServerSocket(0, 50, InetAddress.getByName("0.0.0.0")).use { srv ->
            val c = LanCandidates(srv.localPort, listOf(name, ip, "192.168.64.1"))
            val net = NetworkSnapshot(true, "test", n)
            val t1 = System.currentTimeMillis()
            val why = mutableListOf<String>()
            val r = LanProbe.reach(c, net, 700, failures = why)
            Log.i("LanProbeDeviceTest", "reach: $r in ${System.currentTimeMillis() - t1}ms, why=$why")
            assertEquals(ip, r?.host)
        }
        val why = mutableListOf<String>()
        val dead = LanProbe.reach(LanCandidates(1, listOf(name, ip, "192.168.64.1")), NetworkSnapshot(true, "test", n), 700, failures = why)
        Log.i("LanProbeDeviceTest", "dead: $dead why=$why")
        assertNull(dead)
        assertEquals(3, why.size)
    }
}
