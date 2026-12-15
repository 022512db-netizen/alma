// Launcher icon switching on Android (Discord: Alex): switches between
// <activity-alias> launcher components while AlmaActivity stays always-enabled
// so deep links, share intents, launcher shortcuts, and notifications keep
// working regardless of which icon is active. The default alias keeps the
// original `.app.MainActivity` component name so existing home-screen icons
// survive upgrades untouched.

package me.yetone.alma.app

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import me.yetone.alma.R
import me.yetone.alma.support.Log
import me.yetone.alma.support.Platform

enum class AppIconChoice(
    val key: String,
    val aliasClassName: String,
    val defaultEnabled: Boolean,
    val title: String,
    val subtitle: String,
) {
    Default(
        key = "default",
        aliasClassName = "me.yetone.alma.app.MainActivity",
        defaultEnabled = true,
        title = "Default",
        subtitle = "Classic line art with themed icon support",
    ),
    Alt1(
        key = "alt1",
        aliasClassName = "me.yetone.alma.app.MainActivityAlt1",
        defaultEnabled = false,
        title = "Colorful",
        subtitle = "Full-color portrait, matching desktop",
    ),
    Dark(
        key = "dark",
        aliasClassName = "me.yetone.alma.app.MainActivityDark",
        defaultEnabled = false,
        title = "Dark",
        subtitle = "White portrait on a dark slate tile",
    );

    /** Fixed preview in Settings → App Icon so Default and Dark stay distinct in Dark Mode. */
    val pickerDrawableRes: Int
        get() = when (this) {
            Default -> R.drawable.app_icon_display
            Alt1 -> R.drawable.app_icon_alt1_display
            Dark -> R.drawable.app_icon_display_dark
        }

    fun displayDrawableRes(dark: Boolean): Int = when (this) {
        Default -> if (dark) R.drawable.app_icon_display_dark else R.drawable.app_icon_display
        Alt1 -> R.drawable.app_icon_alt1_display
        Dark -> R.drawable.app_icon_display_dark
    }

    companion object {
        fun fromKey(key: String?): AppIconChoice =
            entries.firstOrNull { it.key == key } ?: Default
    }
}

internal interface AppIconComponentBackend {
    fun getEnabledSetting(className: String): Int
    fun setEnabledSetting(className: String, newState: Int, flags: Int)
}

internal class PackageManagerIconBackend(private val context: Context) : AppIconComponentBackend {
    private val pm: PackageManager = context.packageManager
    private val pkg: String = context.packageName

    override fun getEnabledSetting(className: String): Int =
        pm.getComponentEnabledSetting(ComponentName(pkg, className))

    override fun setEnabledSetting(className: String, newState: Int, flags: Int) {
        pm.setComponentEnabledSetting(ComponentName(pkg, className), newState, flags)
    }
}

/**
 * Pure controller over [AppIconComponentBackend] so alias resolution and
 * enable-before-disable ordering can be verified in JVM unit tests.
 */
internal class AppIconController(private val backend: AppIconComponentBackend) {
    fun isEffectivelyEnabled(choice: AppIconChoice): Boolean =
        when (backend.getEnabledSetting(choice.aliasClassName)) {
            PackageManager.COMPONENT_ENABLED_STATE_ENABLED -> true
            PackageManager.COMPONENT_ENABLED_STATE_DISABLED,
            PackageManager.COMPONENT_ENABLED_STATE_DISABLED_USER,
            PackageManager.COMPONENT_ENABLED_STATE_DISABLED_UNTIL_USED -> false
            else -> choice.defaultEnabled
        }

    fun activeChoice(): AppIconChoice {
        // Prefer an explicitly enabled alias if one exists (handles any
        // interrupted switch where the default alias stayed in DEFAULT state).
        AppIconChoice.entries.firstOrNull {
            backend.getEnabledSetting(it.aliasClassName) == PackageManager.COMPONENT_ENABLED_STATE_ENABLED
        }?.let { return it }

        return AppIconChoice.entries.firstOrNull { isEffectivelyEnabled(it) } ?: AppIconChoice.Default
    }

    /**
     * Switches the active launcher alias to [target].
     *
     * Always enables [target] BEFORE disabling the remaining aliases so the
     * package never transiently has zero enabled launcher components. Returns
     * `true` if any component setting was changed, `false` on a clean no-op.
     */
    fun apply(target: AppIconChoice): Boolean {
        val targetEnabled = isEffectivelyEnabled(target)
        val othersDisabled = AppIconChoice.entries
            .filter { it != target }
            .all { !isEffectivelyEnabled(it) }
        if (targetEnabled && othersDisabled) return false

        if (!isEffectivelyEnabled(target) || backend.getEnabledSetting(target.aliasClassName) != PackageManager.COMPONENT_ENABLED_STATE_ENABLED) {
            backend.setEnabledSetting(
                target.aliasClassName,
                PackageManager.COMPONENT_ENABLED_STATE_ENABLED,
                PackageManager.DONT_KILL_APP,
            )
        }
        for (other in AppIconChoice.entries) {
            if (other == target) continue
            if (isEffectivelyEnabled(other)) {
                backend.setEnabledSetting(
                    other.aliasClassName,
                    PackageManager.COMPONENT_ENABLED_STATE_DISABLED,
                    PackageManager.DONT_KILL_APP,
                )
            }
        }
        return true
    }
}

object AppIconManager {
    var current by mutableStateOf(AppIconChoice.Default)
        private set

    fun refresh(context: Context = Platform.context) {
        runCatching {
            val actual = AppIconController(PackageManagerIconBackend(context)).activeChoice()
            if (current != actual) current = actual
        }.onFailure {
            Log.app.error("appIcon refresh failed: ${it.message}")
        }
    }

    fun select(choice: AppIconChoice, context: Context = Platform.context): Result<Boolean> =
        runCatching {
            val changed = AppIconController(PackageManagerIconBackend(context)).apply(choice)
            current = choice
            changed
        }.onFailure {
            Log.app.error("appIcon select(${choice.key}) failed: ${it.message}")
            refresh(context)
        }

    fun displayDrawableRes(dark: Boolean): Int = current.displayDrawableRes(dark)
}
