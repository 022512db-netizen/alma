package me.yetone.alma.agents

import me.yetone.alma.support.JsonValue

/**
 * Put idle agents to sleep: when the computer quits the agent of a herdr
 * chat nobody has used for a while, keeping its tab (electron/herdr/sleep.ts).
 * It lives on the computer, in the archive's settings (GET /api/herdr/archive,
 * PUT /api/herdr/archive/settings). Off stops both kinds of quitting: idle
 * chats' and the sooner one of chats opened for a task (X: @Orz_C).
 * Settings → herdr; iOS: Settings → Advanced (HerdrSleepSetting.swift).
 */
data class HerdrSleepSetting(
    val sleepEnabled: Boolean,
    val sleepMinutes: Int,
    /** Chats Alma opened for a task quit their agent sooner, once the task is over. */
    val reapEnabled: Boolean,
    val reapMinutes: Int,
) {
    /** The stored state as a choice: minutes, 0 for Off, or [TASKS_ONLY]. */
    val choice: Int get() = if (sleepEnabled) sleepMinutes else if (reapEnabled) TASKS_ONLY else 0

    /** The menu's choices: Off and the offered times, with a stored time that
     *  isn't offered in its place and "Task chats only" after Off when that
     *  is what is stored. */
    val choices: List<Int>
        get() {
            val mins = OFFERED.toMutableList()
            if (sleepEnabled && sleepMinutes !in mins) { mins += sleepMinutes; mins.sort() }
            if (choice == TASKS_ONLY) mins.add(1, TASKS_ONLY)
            return mins
        }

    /** The settings with a choice applied, shown before the computer answers. */
    fun applying(choice: Int): HerdrSleepSetting = when {
        choice > 0 -> copy(sleepEnabled = true, sleepMinutes = choice, reapEnabled = true)
        choice == 0 -> copy(sleepEnabled = false, reapEnabled = false)
        else -> this
    }

    companion object {
        /** The minutes Settings offers; 0 is Off. */
        val OFFERED = listOf(0, 15, 30, 60, 120, 240)
        /** A stored state that sleeps no idle chat but still quits task chats. */
        const val TASKS_ONLY = -1

        /** Null from an Alma from before sleeping (no sleep_minutes). */
        fun from(j: JsonValue?): HerdrSleepSetting? {
            val s = j?.get("settings") ?: return null
            val m = s["sleep_minutes"]?.int ?: return null
            if (m <= 0) return null
            return HerdrSleepSetting(
                sleepEnabled = s["sleep_enabled"]?.bool ?: true,
                sleepMinutes = m,
                reapEnabled = s["reap_enabled"]?.bool ?: true,
                reapMinutes = s["reap_minutes"]?.int ?: 10,
            )
        }

        /** English, as iOS writes it; `T`/L10n puts it in the UI language. */
        fun label(choice: Int): String = when {
            choice == TASKS_ONLY -> "Task chats only"
            choice <= 0 -> "Off"
            choice % 60 == 0 -> "${choice / 60} h"
            else -> "$choice min"
        }

        /** The PUT body: Off stops idle chats' sleep and task chats' quitting
         *  both; a time turns both on, task chats' own minutes left as they are. */
        fun change(choice: Int): JsonValue =
            if (choice <= 0) JsonValue.of("sleep_enabled" to false, "reap_enabled" to false)
            else JsonValue.of("sleep_enabled" to true, "sleep_minutes" to choice, "reap_enabled" to true)
    }
}
