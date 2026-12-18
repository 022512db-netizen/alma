package me.yetone.alma.app

import me.yetone.alma.networking.AppSettings
import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Settings → Notifications "Mute Lead child threads" (X: @liukaybee); server lead_mute.go. */
class LeadMuteTest {
    @Test
    fun bothSettingsDefaultOn() {
        val unset = AppSettings.from(JsonValue.parse("""{"ui":{}}"""))
        assertTrue(unset.muteLeadChildNotifications)
        assertTrue(unset.notifyLeadChildNeedsYou)
        assertTrue(AppSettings.from(null).muteLeadChildNotifications)
        val off = AppSettings.from(JsonValue.parse("""{"ui":{"muteLeadChildNotifications":false,"notifyLeadChildNeedsYou":false}}"""))
        assertFalse(off.muteLeadChildNotifications)
        assertFalse(off.notifyLeadChildNeedsYou)
    }

    @Test
    fun matrix() {
        data class C(val mute: Boolean, val keep: Boolean, val child: Boolean, val needsYou: Boolean, val want: Boolean)
        for (c in listOf(
            C(true, true, false, false, false), // the lead itself
            C(true, true, true, false, true), // a child's finished round
            C(true, true, true, true, false), // a child that needs the user
            C(true, false, true, true, true),
            C(false, false, true, false, false),
        )) assertEquals(c.toString(), c.want, leadChildNotifyMuted(c.mute, c.keep, c.child, c.needsYou))
    }
}
