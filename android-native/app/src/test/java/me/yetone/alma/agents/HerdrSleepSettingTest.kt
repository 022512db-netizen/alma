package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Settings → herdr → Put idle agents to sleep: the computer's sleep settings
 *  as a choice, and what each choice sends (X: @Orz_C). As iOS's
 *  HerdrSleepSettingTests. */
class HerdrSleepSettingTest {
    private fun setting(sleep: Boolean, minutes: Int, reap: Boolean = true) = HerdrSleepSetting(sleep, minutes, reap, 10)

    @Test fun readsTheArchiveAnswer() {
        val s = HerdrSleepSetting.from(JsonValue.parse("""{"settings":{"sleep_enabled":true,"sleep_minutes":30,"reap_enabled":true,"reap_minutes":10,"enabled":false},"chats":[]}"""))
        assertEquals(setting(true, 30), s)
        assertEquals(30, s!!.choice)
        // An Alma from before sleeping: nothing to set.
        assertNull(HerdrSleepSetting.from(JsonValue.parse("""{"settings":{"enabled":true,"max_tabs":6},"chats":[]}""")))
        assertNull(HerdrSleepSetting.from(null))
    }

    @Test fun choices() {
        assertEquals(listOf(0, 15, 30, 60, 120, 240), setting(true, 30).choices)
        assertEquals(listOf("Off", "15 min", "30 min", "1 h", "2 h", "4 h"), setting(true, 30).choices.map { HerdrSleepSetting.label(it) })
        // A time Settings doesn't offer shows in its place.
        assertEquals(listOf(0, 15, 30, 45, 60, 120, 240), setting(true, 45).choices)
        assertEquals("24 h", HerdrSleepSetting.label(1440))
        // Off: neither kind of quitting.
        assertEquals(0, setting(false, 30, reap = false).choice)
        assertEquals(HerdrSleepSetting.OFFERED, setting(false, 30, reap = false).choices)
        // Only task chats quit: shown as such, after Off.
        val tasks = setting(false, 30)
        assertEquals(HerdrSleepSetting.TASKS_ONLY, tasks.choice)
        assertEquals(listOf(0, HerdrSleepSetting.TASKS_ONLY, 15, 30, 60, 120, 240), tasks.choices)
        assertEquals("Task chats only", HerdrSleepSetting.label(HerdrSleepSetting.TASKS_ONLY))
    }

    @Test fun whatAChoiceSends() {
        assertEquals(JsonValue.parse("""{"sleep_enabled":false,"reap_enabled":false}"""), HerdrSleepSetting.change(0))
        assertEquals(JsonValue.parse("""{"sleep_enabled":true,"sleep_minutes":120,"reap_enabled":true}"""), HerdrSleepSetting.change(120))
        assertEquals(setting(false, 30, reap = false), setting(true, 30).applying(0))
        assertEquals(setting(true, 60), setting(false, 30, reap = false).applying(60))
    }
}
