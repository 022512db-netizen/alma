import React from 'react';
import ReactDOM from 'react-dom/client';
import '@/index.css';
import { NotificationsRoot } from '@/components/notifications/NotificationsRoot';

interface ThemeSnapshot {
    mode: 'light' | 'dark';
    cssVars?: Record<string, string>;
    fontFamily?: string;
    fontSize?: number;
}

/**
 * Apply a theme snapshot to this window's `<html>`. The notification panel
 * is a standalone BrowserWindow and can't inherit the main window's
 * mutations on documentElement, so it has to mirror them itself. Snapshot
 * arrives via IPC from any Alma window's ThemeProvider.
 */
function applyThemeSnapshot(snap: ThemeSnapshot) {
    const root = document.documentElement;
    if (snap.mode === 'dark') {
        root.classList.add('dark');
        root.classList.remove('light');
        root.style.colorScheme = 'dark';
    } else {
        root.classList.add('light');
        root.classList.remove('dark');
        root.style.colorScheme = 'light';
    }
    if (snap.cssVars) {
        for (const [name, value] of Object.entries(snap.cssVars)) {
            root.style.setProperty(name, value);
        }
    }
    if (snap.fontFamily) {
        root.style.setProperty('--ui-font-family', snap.fontFamily);
        // The variable alone styles nothing: apply the font the way the main
        // window does (ThemeContext), or the panel stays on the system font.
        root.style.fontFamily = `${snap.fontFamily}, var(--font-sans)`;
    } else {
        root.style.fontFamily = '';
    }
    if (snap.fontSize) root.style.setProperty('--ui-root-font-size', `${snap.fontSize}px`);
}

/**
 * Pre-paint default: follow the OS until main pushes a snapshot. Avoids a
 * white flash when the panel mounts in a dark-themed Alma — the OS scheme
 * is the best guess we have before IPC round-trips.
 */
function applyOSColorScheme() {
    const mq = window.matchMedia?.('(prefers-color-scheme: dark)');
    applyThemeSnapshot({ mode: mq?.matches ? 'dark' : 'light' });
}

applyOSColorScheme();

// Pull the cached snapshot eagerly so the very first paint matches the
// user's chosen theme — covers the case where the panel was just created
// and the post-load push hasn't arrived yet.
window.notificationWindow
    ?.getTheme()
    .then(snap => {
        if (snap && (snap as ThemeSnapshot).mode) applyThemeSnapshot(snap as ThemeSnapshot);
    })
    .catch(() => {
        /* no cached theme yet; OS-scheme fallback above is fine */
    });

// Subscribe to live theme updates so toggling Settings → Appearance
// instantly repaints the panel even when it's already on screen.
window.notificationWindow?.onTheme(snap => {
    if (snap && (snap as ThemeSnapshot).mode) applyThemeSnapshot(snap as ThemeSnapshot);
});

ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
        <NotificationsRoot />
    </React.StrictMode>
);
