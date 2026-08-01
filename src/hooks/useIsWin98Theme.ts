import { useEffect, useState } from 'react';

/** The retro-Windows theme family. They share the win98 chrome structure
 *  (win98.css scopes most rules to all three); per-theme stylesheets repaint. */
export type RetroWindowsTheme = 'win98' | 'winxp' | 'longhorn' | 'longhorn-dark';

const RETRO_THEMES: readonly string[] = ['win98', 'winxp', 'longhorn', 'longhorn-dark'];

function readRetroTheme(): RetroWindowsTheme | null {
    const name = document.documentElement.getAttribute('data-base46-theme');
    return name && RETRO_THEMES.includes(name) ? (name as RetroWindowsTheme) : null;
}

/**
 * The active retro-Windows theme, or null (theme-utils mirrors the active
 * theme name onto <html data-base46-theme>). Attribute-driven so it works
 * identically in every window without threading theme context around.
 */
export function useRetroWindowsTheme(): RetroWindowsTheme | null {
    const [active, setActive] = useState(readRetroTheme);

    useEffect(() => {
        const root = document.documentElement;
        const observer = new MutationObserver(() => {
            setActive(readRetroTheme());
        });
        observer.observe(root, { attributes: true, attributeFilter: ['data-base46-theme'] });
        return () => observer.disconnect();
    }, []);

    return active;
}

/** True while ANY retro-Windows theme is active. Most win98-era component
 *  behaviors (flat docked layout, unified strips, in-app window controls,
 *  property-sheet settings, Explorer tree) apply to the whole family. */
export function useIsWin98Theme(): boolean {
    return useRetroWindowsTheme() !== null;
}
