import { useEffect, useRef, useState } from 'react';
import { useSettings } from '@/hooks/useSettings';
import { useCustomThemes } from '@/hooks/useCustomThemes';
import { usePluginThemes } from '@/hooks/usePluginThemes';
import { ThemeContext, Theme, ThemeContextType } from './theme-context';
import {
    applyBase46Theme,
    applyBase46ThemeForMode,
    setCustomThemesCache,
    applyPluginThemeCSSVariables,
    clearPluginThemeCSSVariables,
} from '@/themes/theme-utils';
import { settingsSyncClient } from '@/lib/settingsSync';
import { UI_FONT_SIZE_DEFAULT, UI_DENSITY_DEFAULT, DENSITY_TOKENS, DENSITY_TOKEN_VARS, clampUIFontSize } from '@/lib/ui-appearance-defaults';

// base46 palette custom properties whose resolved values fully describe the
// active color scheme (light/dark + specific theme).
const PALETTE_CACHE_VARS = [
    '--background',
    '--foreground',
    '--card',
    '--card-foreground',
    '--popover',
    '--popover-foreground',
    '--primary',
    '--primary-foreground',
    '--secondary',
    '--secondary-foreground',
    '--muted',
    '--muted-foreground',
    '--accent',
    '--accent-foreground',
    '--destructive',
    '--destructive-foreground',
    '--border',
    '--ring',
];

// density + font custom properties that describe the layout spacing.
const DENSITY_CACHE_VARS = [...DENSITY_TOKEN_VARS, '--ui-root-font-size'];

// localStorage key shared across every same-origin Alma window. The inline
// bootstrap in each *.html file reads this synchronously to replay the last
// resolved appearance before React's first paint, avoiding the light↔dark and
// comfortable↔compact flash while the async settings fetch is in flight.
// Keep in sync with the bootstrap script in settings.html / index.html.
const APPEARANCE_CACHE_KEY = 'alma:appearance-cache';

export function ThemeProvider({ children }: { children: React.ReactNode }) {
    const { settings, updateSettings } = useSettings();
    const { themes: customThemes } = useCustomThemes();
    const { applyTheme: applyPluginTheme, themes: pluginThemes, isLoading: pluginThemesLoading } = usePluginThemes();
    const pluginThemeRestoredRef = useRef(false);

    // Update custom themes cache whenever custom themes change
    useEffect(() => {
        setCustomThemesCache(customThemes);
    }, [customThemes]);

    // Restore plugin theme from settings on app startup
    useEffect(() => {
        const pluginThemeId = settings?.themeConfig?.pluginThemeId;

        // Only restore once, when settings and plugin themes are loaded
        if (pluginThemeRestoredRef.current || pluginThemesLoading || !settings) {
            return;
        }

        // Check if the saved plugin theme still exists
        if (pluginThemeId && pluginThemes.length > 0) {
            const themeExists = pluginThemes.some(t => t.id === pluginThemeId);
            if (themeExists) {
                console.log('[ThemeContext] Restoring plugin theme from settings:', pluginThemeId);
                applyPluginTheme(pluginThemeId).catch(error => {
                    console.error('[ThemeContext] Failed to restore plugin theme:', error);
                });
            } else {
                console.warn('[ThemeContext] Saved plugin theme not found:', pluginThemeId);
            }
        }

        pluginThemeRestoredRef.current = true;
    }, [settings?.themeConfig?.pluginThemeId, pluginThemes, pluginThemesLoading, applyPluginTheme, settings]);

    // Get current theme from settings, default to 'system'
    const theme = settings?.general?.theme ?? 'system';
    const settingsLoaded = !!settings;

    // The OS appearance, tracked live so a 'system' theme follows it.
    const [systemDark, setSystemDark] = useState(() => window.matchMedia('(prefers-color-scheme: dark)').matches);
    useEffect(() => {
        const mediaQuery = window.matchMedia('(prefers-color-scheme: dark)');
        const handleChange = () => setSystemDark(mediaQuery.matches);
        handleChange();
        mediaQuery.addEventListener('change', handleChange);
        return () => mediaQuery.removeEventListener('change', handleChange);
    }, []);

    // The mode the FOUC bootstrap in index.html replayed from the appearance
    // cache, read once at mount. It stands in for the saved theme until the
    // settings fetch resolves.
    const [bootstrapMode] = useState<'light' | 'dark' | null>(() => {
        const classes = document.documentElement.classList;
        if (classes.contains('dark')) return 'dark';
        if (classes.contains('light')) return 'light';
        return null;
    });

    // Derived in render, never through state + effect: the effect version
    // lagged one commit behind the settings, so the commit that delivered
    // `theme: 'dark'` still carried the OS's 'light' and applied the light
    // class + light palette for a moment — on Windows with the OS in light
    // mode, a white window for as long as the main layout took to mount
    // (user report by email).
    const effectiveTheme: 'light' | 'dark' = !settingsLoaded && bootstrapMode ? bootstrapMode : theme === 'system' ? (systemDark ? 'dark' : 'light') : theme;

    const setTheme = async (newTheme: Theme) => {
        if (!settings) return;

        await updateSettings({
            general: {
                ...settings.general,
                theme: newTheme,
            },
        });
    };

    // Apply theme to document
    useEffect(() => {
        // Pre-fetch, `theme` falls back to 'system' — swapping classes now
        // would override the FOUC bootstrap's cached mode until settings load.
        if (!settingsLoaded) return;
        const root = document.documentElement;

        // Remove existing theme classes
        root.classList.remove('light', 'dark');

        // Add current effective theme class
        root.classList.add(effectiveTheme);
    }, [settingsLoaded, effectiveTheme]);

    useEffect(() => {
        if (typeof document === 'undefined' || !settings?.ui) {
            return;
        }

        const root = document.documentElement;
        const { fontFamily, fontSize = UI_FONT_SIZE_DEFAULT, density = UI_DENSITY_DEFAULT } = settings.ui;

        // Apply global font family. The chosen face rarely carries Han glyphs;
        // the per-language stack (index.css `:root:lang(...)`) follows it so
        // CJK text still takes one face instead of the system's glyph-by-glyph
        // fallback (Windows: mixed sizes).
        if (fontFamily) {
            root.style.setProperty('--ui-font-family', fontFamily);
            root.style.fontFamily = `${fontFamily}, var(--font-sans)`;
        } else {
            root.style.removeProperty('--ui-font-family');
            root.style.fontFamily = '';
        }

        const resolvedFontSize = clampUIFontSize(fontSize);
        root.style.setProperty('--ui-root-font-size', `${resolvedFontSize}px`);
        root.setAttribute('data-ui-font-size', resolvedFontSize.toString());

        const densityTokens = DENSITY_TOKENS[density] ?? DENSITY_TOKENS[UI_DENSITY_DEFAULT];
        Object.entries(densityTokens).forEach(([token, value]) => {
            root.style.setProperty(token, value);
        });
        root.setAttribute('data-ui-density', density);
    }, [settings?.ui]);

    // Apply base46 theme when effectiveTheme or themeConfig changes
    // Also depend on customThemes to re-apply when custom themes are loaded
    useEffect(() => {
        // Until the real settings arrive, leave whatever the FOUC bootstrap
        // replayed from the appearance cache in place — running with the
        // pre-fetch undefined config would clear the base46 vars and the
        // data-base46-theme attribute, flashing the default chrome before
        // snapping to the saved theme (visible on every Settings open).
        if (!settingsLoaded) return;
        const darkTheme = settings?.themeConfig?.darkTheme;
        const lightTheme = settings?.themeConfig?.lightTheme;
        const themeName = effectiveTheme === 'dark' ? darkTheme : lightTheme;

        // Apply base46 theme (or clear if null)
        applyBase46Theme(themeName ?? null);
        // macOS corner style (rounded vs win98-square) is a creation-time
        // window option — ask main to rebuild windows whose shape no longer
        // matches the persisted theme (no-op when nothing changed).
        void window.windowControls?.syncSquareCorners?.();
    }, [settingsLoaded, effectiveTheme, settings?.themeConfig?.darkTheme, settings?.themeConfig?.lightTheme, customThemes]);

    // Listen for theme preview messages from other windows (e.g., Settings window)
    useEffect(() => {
        const unsubscribe = settingsSyncClient.addSettingsListener(message => {
            if (message.type === 'theme_preview') {
                // Apply the preview theme immediately
                applyBase46Theme(message.themeName);
            }
        });

        return unsubscribe;
    }, []);

    // Mirror the active theme to the floating notification panel.
    // The panel is its own BrowserWindow with a separate `<html>`, so the
    // `dark` class + base46 CSS variables we mutate here don't reach it.
    // We snapshot the resolved tokens and ship them over IPC; main caches
    // the latest and forwards to the panel on connect / on every change.
    useEffect(() => {
        if (typeof window === 'undefined' || !window.almaNotifications) return;
        // Pre-fetch `theme` is only the 'system' fallback; main turns this
        // snapshot into nativeTheme.themeSource, so sending it would briefly
        // hand the native appearance back to the OS (light glass / light
        // prefers-color-scheme for a dark-theme user on a light OS).
        if (!settingsLoaded) return;
        // Defer one frame so any base46 / plugin / font effects above have
        // finished writing to documentElement before we snapshot.
        const handle = requestAnimationFrame(() => {
            const root = document.documentElement;
            const computed = getComputedStyle(root);
            const cssVars: Record<string, string> = {};
            for (const v of PALETTE_CACHE_VARS) {
                const value = computed.getPropertyValue(v).trim();
                if (value) cssVars[v] = value;
            }
            const fontFamily = computed.getPropertyValue('--ui-font-family').trim() || undefined;
            const fontSizeRaw = computed.getPropertyValue('--ui-root-font-size').trim();
            const fontSize = fontSizeRaw ? parseFloat(fontSizeRaw) : undefined;
            window.almaNotifications?.setTheme({ mode: effectiveTheme, themeSource: theme, cssVars, fontFamily, fontSize });
        });
        return () => cancelAnimationFrame(handle);
    }, [
        settingsLoaded,
        effectiveTheme,
        theme,
        settings?.themeConfig?.darkTheme,
        settings?.themeConfig?.lightTheme,
        settings?.ui?.fontFamily,
        settings?.ui?.fontSize,
        customThemes,
    ]);

    // Persist the resolved appearance (mode + palette + density + font) to
    // localStorage so the next window to open (e.g. Settings) can replay it
    // synchronously before its first paint. Without this, that window renders
    // one frame with the CSS defaults — light theme, compact density — then
    // flips to the saved values once its own async settings fetch resolves,
    // producing the visible theme + layout flash. The inline bootstrap in the
    // *.html files consumes this key. Only cache once real settings are applied,
    // otherwise we'd snapshot the pre-fetch defaults and defeat the purpose.
    useEffect(() => {
        if (typeof window === 'undefined' || typeof document === 'undefined') return;
        if (!settings?.ui) return;
        // Defer one frame so the mode / density / base46 effects above have
        // committed their writes to documentElement before we snapshot.
        const handle = requestAnimationFrame(() => {
            try {
                const root = document.documentElement;
                const computed = getComputedStyle(root);
                const vars: Record<string, string> = {};
                for (const name of PALETTE_CACHE_VARS) {
                    const value = computed.getPropertyValue(name).trim();
                    if (value) vars[name] = value;
                }
                for (const name of DENSITY_CACHE_VARS) {
                    const value = computed.getPropertyValue(name).trim();
                    if (value) vars[name] = value;
                }
                const fontFamily = computed.getPropertyValue('--ui-font-family').trim();
                if (fontFamily) vars['--ui-font-family'] = fontFamily;
                const payload = {
                    mode: effectiveTheme,
                    density: settings.ui?.density ?? UI_DENSITY_DEFAULT,
                    fontFamily: root.style.fontFamily || fontFamily || '',
                    // Structural themes (win98) hang scoped CSS off this root
                    // attribute; without replaying it the next window paints
                    // the palette but not the structure, then visibly snaps.
                    base46Theme: root.getAttribute('data-base46-theme') || '',
                    vars,
                };
                window.localStorage.setItem(APPEARANCE_CACHE_KEY, JSON.stringify(payload));
            } catch {
                // Best-effort — localStorage may be unavailable; the guard degrades
                // to the pre-existing behavior (a single flash on first open).
            }
        });
        return () => cancelAnimationFrame(handle);
    }, [effectiveTheme, settings?.ui, settings?.themeConfig?.darkTheme, settings?.themeConfig?.lightTheme, settings?.themeConfig?.pluginThemeId, customThemes]);

    // Listen for plugin theme events from the main process
    useEffect(() => {
        if (typeof window === 'undefined' || !window.pluginTheme) {
            return;
        }

        const unsubscribeApply = window.pluginTheme.onApply(event => {
            console.log('[ThemeContext] Applying plugin theme:', event.themeName);
            applyPluginThemeCSSVariables(event.cssVariables);
        });

        const unsubscribeClear = window.pluginTheme.onClear(() => {
            console.log('[ThemeContext] Clearing plugin theme');
            clearPluginThemeCSSVariables();
            // Re-apply the current base46 theme after clearing plugin theme
            const darkTheme = settings?.themeConfig?.darkTheme;
            const lightTheme = settings?.themeConfig?.lightTheme;
            const themeName = effectiveTheme === 'dark' ? darkTheme : lightTheme;
            applyBase46Theme(themeName ?? null);
        });

        return () => {
            unsubscribeApply();
            unsubscribeClear();
        };
    }, [effectiveTheme, settings?.themeConfig?.darkTheme, settings?.themeConfig?.lightTheme]);

    // Register and set syntax highlighting themes (for code blocks)
    // Also depend on customThemes to re-apply when custom themes are loaded
    useEffect(() => {
        const darkTheme = settings?.themeConfig?.darkTheme;
        const lightTheme = settings?.themeConfig?.lightTheme;

        // Register themes for syntax highlighting (async, runs in background)
        const registerSyntaxThemes = async () => {
            await applyBase46ThemeForMode(darkTheme ?? null, 'dark');
            await applyBase46ThemeForMode(lightTheme ?? null, 'light');
        };

        registerSyntaxThemes().catch(console.error);
    }, [settings?.themeConfig?.darkTheme, settings?.themeConfig?.lightTheme, customThemes]);

    const value: ThemeContextType = {
        theme,
        effectiveTheme,
        setTheme,
    };

    return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}
