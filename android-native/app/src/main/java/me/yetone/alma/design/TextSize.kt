package me.yetone.alma.design

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import me.yetone.alma.support.Defaults

/** Settings → Appearance → Text Size: Alma's text a step smaller or larger
 *  than the phone's own size (Discord: Sam, EC), as on iOS (Design/TextSize.swift):
 *  body text 15, 17, 19 or 21 at the phone's standard size. */
enum class TextSize(val key: String, val scale: Float, val title: String) {
    SMALL("small", 15f / 17f, "Small"),
    STANDARD("standard", 1f, "Standard"),
    LARGE("large", 19f / 17f, "Large"),
    XLARGE("xlarge", 21f / 17f, "Extra Large"),
}

object TextSizePref {
    const val KEY = "textSize"
    var current by mutableStateOf(TextSize.entries.firstOrNull { it.key == Defaults.string(KEY) } ?: TextSize.STANDARD)
        private set

    fun set(v: TextSize) { current = v; Defaults.set(KEY, v.key) }
}
