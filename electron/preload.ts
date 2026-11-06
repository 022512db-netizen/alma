import { ipcRenderer, contextBridge, webUtils, type IpcRendererEvent } from 'electron';
import type { AppInfo, AutoUpdateStatusPayload, ManualUpdateResult, UpdateInfoPayload } from '../src/types/auto-update';

// Main-process watchdog heartbeat. Timer drift is measured in the renderer so
// short event-loop stalls are reported after recovery even when Chromium never
// emits BrowserWindow "unresponsive". Payload is numeric only: no DOM, URL,
// chat, file, or user content crosses this diagnostic channel.
{
    const intervalMs = 1_000;
    let expectedAt = performance.now() + intervalMs;
    setInterval(() => {
        const now = performance.now();
        const lagMs = Math.max(0, Math.round(now - expectedAt));
        expectedAt = now + intervalMs;
        ipcRenderer.send('diagnostics:renderer-heartbeat', {
            lagMs,
            visible: document.visibilityState === 'visible',
            focused: document.hasFocus(),
        });
    }, intervalMs);
}

// Telegram voice audio decoding via Web Audio API (IPC bridge for main process)
// Decodes OGG/Opus buffers to PCM Float32 without requiring ffmpeg.
ipcRenderer.on('telegram-decode-audio', async (_event, { id, buffer }: { id: string; buffer: number[] }) => {
    try {
        const audioCtx = new AudioContext({ sampleRate: 16000 });
        const arrayBuffer = new Uint8Array(buffer).buffer;
        const audioBuffer = await audioCtx.decodeAudioData(arrayBuffer);
        const pcm = audioBuffer.getChannelData(0);
        await audioCtx.close();
        ipcRenderer.send('telegram-decode-audio-result', { id, pcm: Array.from(pcm) });
    } catch (err) {
        ipcRenderer.send('telegram-decode-audio-result', {
            id,
            pcm: null,
            error: err instanceof Error ? err.message : String(err),
        });
    }
});

// --------- Expose some API to the Renderer process ---------
contextBridge.exposeInMainWorld('ipcRenderer', {
    on(...args: Parameters<typeof ipcRenderer.on>) {
        const [channel, listener] = args;
        return ipcRenderer.on(channel, (event, ...args) => listener(event, ...args));
    },
    off(...args: Parameters<typeof ipcRenderer.off>) {
        const [channel, ...omit] = args;
        return ipcRenderer.off(channel, ...omit);
    },
    send(...args: Parameters<typeof ipcRenderer.send>) {
        const [channel, ...omit] = args;
        return ipcRenderer.send(channel, ...omit);
    },
    invoke(...args: Parameters<typeof ipcRenderer.invoke>) {
        const [channel, ...omit] = args;
        return ipcRenderer.invoke(channel, ...omit);
    },

    // You can expose other APTs you need here.
    // ...
});

// Expose window control APIs
contextBridge.exposeInMainWorld('windowControls', {
    minimize: () => ipcRenderer.invoke('window-minimize'),
    maximize: () => ipcRenderer.invoke('window-maximize'),
    fullscreen: () => ipcRenderer.invoke('window-fullscreen'),
    close: () => ipcRenderer.invoke('window-close'),
    isMaximized: () => ipcRenderer.invoke('window-is-maximized'),
    isFullScreen: () => ipcRenderer.invoke('window-is-fullscreen'),
    isFocused: () => ipcRenderer.invoke('window-is-focused'),
    ensureWidth: (requiredWidth: number) => ipcRenderer.invoke('window-ensure-width', requiredWidth) as Promise<boolean>,
    restoreAutoWidth: () => ipcRenderer.invoke('window-restore-auto-width') as Promise<boolean>,
    setTrafficLightsVisible: (visible: boolean) => ipcRenderer.invoke('window-set-traffic-lights-visible', visible),
    getTrafficLightsMode: () => ipcRenderer.invoke('window-traffic-lights-mode'),
    showTilingMenu: (x: number, y: number) => ipcRenderer.invoke('window-show-tiling-menu', x, y),
    reportTrafficLightRects: (rects: Array<{ x: number; y: number; width: number; height: number }>) =>
        ipcRenderer.invoke('window-traffic-lights-rects', rects),
    getTrafficLightFrames: () => ipcRenderer.invoke('window-traffic-lights-frames'),
    onTrafficLightsHover: (callback: (hovered: boolean) => void) => {
        const handler = (_: unknown, hovered: boolean) => callback(hovered);
        ipcRenderer.on('window-traffic-lights-hover', handler);
        return () => ipcRenderer.removeListener('window-traffic-lights-hover', handler);
    },
    syncSquareCorners: () => ipcRenderer.invoke('window-sync-corner-style'),
    onFocusChange: (callback: (focused: boolean) => void) => {
        const handler = (_: unknown, focused: boolean) => callback(focused);
        ipcRenderer.on('window-focus-changed', handler);
        return () => ipcRenderer.removeListener('window-focus-changed', handler);
    },
});

// macOS before 26 rounds windows at 10px, not 26px: tell the page before it
// paints, so its corners follow the window's (src/index.css --window-radius).
if (process.platform === 'darwin') {
    const major = Number.parseInt(process.getSystemVersion?.() ?? '', 10);
    if (major > 0 && major < 26) {
        const stamp = () => document.documentElement?.classList.add('mac-small-window-corners');
        if (document.documentElement) stamp();
        else window.addEventListener('DOMContentLoaded', stamp, { once: true });
    }
}

// Expose platform information API
contextBridge.exposeInMainWorld('platform', {
    get: () => ipcRenderer.invoke('platform-get'),
    windowControlsHidden: () => ipcRenderer.invoke('window-controls-hidden'),
});

// Expose API server information API
contextBridge.exposeInMainWorld('apiServer', {
    getInfo: () => ipcRenderer.invoke('api-server-info'),
});

// Trackpad haptic feedback (macOS Force Touch). Fire-and-forget `send`:
// a detent tick that arrives late is worse than one that is dropped.
contextBridge.exposeInMainWorld('haptics', {
    // sequence: comma-separated pulse names and ms delays, e.g. "weak,30,strong"
    tick: (sequence?: string) => ipcRenderer.send('haptics:tick', sequence),
});

// Expose in-app browser (artifact preview <webview>) binding API.
// The renderer reports the guest webContents id of the preview <webview> so the
// main process can attach a CDP debugger to it and let the agent drive it.
contextBridge.exposeInMainWorld('almaIab', {
    register: (workspaceId: string, webContentsId: number, meta?: { userOwned?: boolean }) =>
        ipcRenderer.invoke('iab:register', workspaceId, webContentsId, meta),
    unregister: (workspaceId: string) => ipcRenderer.invoke('iab:unregister', workspaceId),
    // Inspect mode (element picker): toggle the in-page picker overlay and
    // receive the picked-element payload (selector + CSS provenance + shot).
    startInspect: (workspaceId: string) => ipcRenderer.invoke('iab:start-inspect', workspaceId),
    stopInspect: (workspaceId: string) => ipcRenderer.invoke('iab:stop-inspect', workspaceId),
    onElementPicked: (callback: (payload: unknown) => void) => {
        const handler = (_: unknown, payload: unknown) => callback(payload);
        ipcRenderer.on('iab:element-picked', handler);
        return () => ipcRenderer.removeListener('iab:element-picked', handler);
    },
    // Bottom-edge pointer proximity in the guest page — the focus-mode composer
    // reveals itself on it, and pointer moves over a webview never reach here
    // on their own.
    startRevealTracking: (workspaceId: string, bandPx: number, zoneWidthPx?: number) =>
        ipcRenderer.invoke('iab:start-reveal', workspaceId, bandPx, zoneWidthPx),
    stopRevealTracking: (workspaceId: string) => ipcRenderer.invoke('iab:stop-reveal', workspaceId),
    onRevealChange: (callback: (nearBottom: boolean) => void) => {
        const handler = (_: unknown, nearBottom: boolean) => callback(nearBottom);
        ipcRenderer.on('iab:reveal-change', handler);
        return () => ipcRenderer.removeListener('iab:reveal-change', handler);
    },
    // Hover highlight: draw / clear the inspector overlay over an element by
    // selector (driven by hovering rows in the chat's picked-elements card).
    highlightElement: (workspaceId: string, selector: string) => ipcRenderer.invoke('iab:highlight', workspaceId, selector),
    highlightRegion: (workspaceId: string, pageRect: { x: number; y: number; width: number; height: number }) =>
        ipcRenderer.invoke('iab:highlight-rect', workspaceId, pageRect),
    clearHighlight: (workspaceId: string) => ipcRenderer.invoke('iab:clear-highlight', workspaceId),
    // Picture-in-Picture: pop the preview into a floating always-on-top mirror.
    pipShow: (workspaceId?: string) => ipcRenderer.invoke('iab:pip-show', workspaceId),
    pipHide: () => ipcRenderer.invoke('iab:pip-hide'),
    pipStatus: () => ipcRenderer.invoke('iab:pip-status'),
    // Agent-driven "open a new tab": main pushes this when the agent starts
    // browsing with no in-app browser open, so the renderer opens a visible tab.
    onOpenTab: (callback: (payload: { workspaceId: string | null; url: string; threadId?: string | null; envId?: string | null }) => void) => {
        const handler = (_: unknown, payload: { workspaceId: string | null; url: string; threadId?: string | null; envId?: string | null }) =>
            callback(payload);
        ipcRenderer.on('iab:open-tab', handler);
        return () => ipcRenderer.removeListener('iab:open-tab', handler);
    },
    // Main → renderer: the PIP was expanded; show this workspace's browser in
    // the sidebar (main has already navigated to its thread).
    onRevealBrowser: (callback: (payload: { workspaceId: string }) => void) => {
        const handler = (_: unknown, payload: { workspaceId: string }) => callback(payload);
        ipcRenderer.on('iab:reveal-browser', handler);
        return () => ipcRenderer.removeListener('iab:reveal-browser', handler);
    },
    // Main → renderer: a preview <webview> guest asked for a popup
    // (target="_blank" / window.open). Main denied the native window; the
    // renderer opens the URL as a tab next to the opener.
    onGuestOpenUrl: (callback: (payload: { guestId: number; url: string; disposition: string }) => void) => {
        const handler = (_: unknown, payload: { guestId: number; url: string; disposition: string }) => callback(payload);
        ipcRenderer.on('iab:guest-open-url', handler);
        return () => ipcRenderer.removeListener('iab:guest-open-url', handler);
    },
    // Renderer → main: report whether the sidebar Browser panel is currently
    // visible, so main can auto-suppress the PIP when the user can already see it.
    reportBrowserVisible: (workspaceId: string, visible: boolean) => ipcRenderer.send('iab:browser-visible', workspaceId, visible),
    // Renderer → main: the workspace's browser tab strip (phones mirror it);
    // null when the browser unmounts.
    reportTabs: (workspaceId: string, snapshot: unknown) => ipcRenderer.send('iab:tabs', workspaceId, snapshot),
    // Main → renderer: a phone asked for a tab change (view/close/new/navigate);
    // the renderer's tab store applies it like a click on the desktop strip.
    onTabCommand: (callback: (payload: { workspaceId: string; action: string; id?: string; url?: string }) => void) => {
        const handler = (_: unknown, payload: { workspaceId: string; action: string; id?: string; url?: string }) => callback(payload);
        ipcRenderer.on('iab:tab-command', handler);
        return () => ipcRenderer.removeListener('iab:tab-command', handler);
    },
    // Main → renderer: draw this guest's <webview> element `factor` times
    // larger (scaled back down with a CSS transform) so it holds 2x the
    // pixels for a phone on video; factor 1 puts it back.
    onHdRender: (callback: (payload: { webContentsId: number; factor: number }) => void) => {
        const handler = (_: unknown, payload: { webContentsId: number; factor: number }) => callback(payload);
        ipcRenderer.on('iab:hd-render', handler);
        return () => ipcRenderer.removeListener('iab:hd-render', handler);
    },
    // Renderer → main: the enlarged element's CSS box before enlargement (the
    // page's viewport), on enlargement and on every resize.
    reportHdViewport: (webContentsId: number, width: number, height: number) => ipcRenderer.send('iab:hd-viewport', webContentsId, width, height),
    // Renderer → main: a browser environment was deleted; wipe its cookies,
    // storage and cache.
    clearEnvironment: (envId: string) => ipcRenderer.invoke('iab:clear-environment', envId) as Promise<{ success: boolean; error?: string }>,
});

// Expose browser-profile import API. Lists Chromium-family profiles on disk and
// imports a chosen profile's cookies into the preview <webview> session so the
// in-app browser reuses the user's logins (parity with Codex's Chrome-profile
// side panel). macOS-only for now.
contextBridge.exposeInMainWorld('almaBrowserProfile', {
    list: () => ipcRenderer.invoke('browser-profile:list'),
    import: (opts: unknown) => ipcRenderer.invoke('browser-profile:import', opts),
});

// Expose settings window API
contextBridge.exposeInMainWorld('settingsWindow', {
    open: (initialTab?: string) => ipcRenderer.invoke('settings-window-open', initialTab),
    close: () => ipcRenderer.invoke('settings-window-close'),
    getInitialTab: () => ipcRenderer.invoke('settings-window-get-initial-tab'),
    onTabChange: (callback: (tab: string) => void) => {
        ipcRenderer.on('settings-change-tab', (_, tab) => callback(tab));
        return () => ipcRenderer.removeAllListeners('settings-change-tab');
    },
    navigateToThread: (threadId: string) => ipcRenderer.invoke('settings-navigate-to-thread', threadId),
    isOpen: () => ipcRenderer.invoke('settings-window-is-open'),
    onOpenChange: (callback: (open: boolean) => void) => {
        const listener = (_: unknown, open: boolean) => callback(open);
        ipcRenderer.on('settings-window-open-changed', listener);
        return () => ipcRenderer.removeListener('settings-window-open-changed', listener);
    },
});
// `alma://` links handed over by the OS. `pending()` also tells main the
// renderer is listening, so later links arrive through `onOpen`.
contextBridge.exposeInMainWorld('almaDeepLink', {
    pending: (): Promise<string | null> => ipcRenderer.invoke('deep-link-pending'),
    onOpen: (callback: (url: string) => void) => {
        const handler = (_: unknown, url: string) => callback(url);
        ipcRenderer.on('deep-link', handler);
        return () => ipcRenderer.removeListener('deep-link', handler);
    },
});
contextBridge.exposeInMainWorld('almaRemoteHandoff', {
    open: (pairingLink: string, options?: { remember?: boolean; label?: string }) => ipcRenderer.invoke('remote-handoff-open', pairingLink, options),
    canRemember: () => ipcRenderer.invoke('remote-handoff-can-remember'),
    listSaved: () => ipcRenderer.invoke('remote-handoff-saved-list'),
    openSaved: (id: string) => ipcRenderer.invoke('remote-handoff-saved-open', id),
    forget: (id: string) => ipcRenderer.invoke('remote-handoff-saved-forget', id),
});
// Launch target (electron/remoteLaunch.ts): the "couldn't reach <host>, back on this computer" notice.
contextBridge.exposeInMainWorld('almaRemoteLaunch', {
    pendingNotice: () => ipcRenderer.invoke('remote-launch-pending-notice'),
    onFailed: (callback: (notice: { hostId: string; host: string; error: string }) => void) => {
        const handler = (_: unknown, notice: { hostId: string; host: string; error: string }) => callback(notice);
        ipcRenderer.on('remote-launch-failed', handler);
        return () => ipcRenderer.removeListener('remote-launch-failed', handler);
    },
    retry: (hostId: string) => ipcRenderer.invoke('remote-launch-retry', hostId),
    relaunch: () => ipcRenderer.invoke('remote-launch-relaunch'),
});
// An iOS simulator popped out of the agent chat, docked back, or saved (see electron/simulator-window.ts).
contextBridge.exposeInMainWorld('almaSimulator', {
    popOut: (target: { host: string; udid: string; name?: string }) => ipcRenderer.invoke('simulator-window-open', target) as Promise<boolean>,
    dock: (target: { host: string; udid: string; name?: string }) => ipcRenderer.invoke('simulator-window-dock', target) as Promise<boolean>,
    pin: (onTop: boolean) => ipcRenderer.invoke('simulator-window-pin', onTop) as Promise<boolean>,
    shape: (width: number, height: number) => ipcRenderer.invoke('simulator-window-shape', width, height) as Promise<boolean>,
    resizeStart: () => ipcRenderer.invoke('simulator-window-resize-start') as Promise<boolean>,
    resize: (edge: string, dx: number, dy: number) => ipcRenderer.invoke('simulator-window-resize', edge, dx, dy) as Promise<boolean>,
    openLocal: () => ipcRenderer.invoke('simulator-open-local') as Promise<boolean>,
    saveScreenshot: (dataUrl: string, name?: string) => ipcRenderer.invoke('simulator-save-screenshot', dataUrl, name) as Promise<string | null>,
    onDock: (callback: (target: { host: string; udid: string; name?: string }) => void) => {
        const handler = (_: unknown, target: { host: string; udid: string; name?: string }) => callback(target);
        ipcRenderer.on('simulator-dock', handler);
        return () => ipcRenderer.removeListener('simulator-dock', handler);
    },
});
// herdr agents on this computer and on remembered ones (see electron/herdr-remote).
contextBridge.exposeInMainWorld('almaHerdrRemote', {
    info: () => ipcRenderer.invoke('herdr-remote-info'),
    add: (pairingLink: string, label?: string) => ipcRenderer.invoke('herdr-remote-add', pairingLink, label),
    rename: (id: string, label: string) => ipcRenderer.invoke('herdr-remote-rename', id, label),
    forget: (id: string) => ipcRenderer.invoke('herdr-remote-forget', id),
    connect: (id: string) => ipcRenderer.invoke('herdr-remote-connect', id),
    status: (id: string) => ipcRenderer.invoke('herdr-remote-status', id),
    reconnect: (id: string) => ipcRenderer.invoke('herdr-remote-reconnect', id),
    onStatus: (callback: (event: { id: string; status: unknown }) => void) => {
        const handler = (_: unknown, event: { id: string; status: unknown }) => callback(event);
        ipcRenderer.on('herdr-remote-status', handler);
        return () => ipcRenderer.removeListener('herdr-remote-status', handler);
    },
    alert: (alert: {
        key: string;
        title: string;
        subtitle?: string;
        body: string;
        status?: { label: string; tone?: 'attention' | 'done' };
        cta: string;
        path: string;
    }) => ipcRenderer.send('herdr-alert', alert),
    badge: (count: number) => ipcRenderer.send('herdr-badge', count),
});

// Expose prompt app runner window API
contextBridge.exposeInMainWorld('promptAppRunner', {
    open: (promptApp: unknown) => ipcRenderer.invoke('prompt-app-runner-open', promptApp),
    close: () => ipcRenderer.invoke('prompt-app-runner-close'),
    getPromptApp: () => ipcRenderer.invoke('prompt-app-runner-get-prompt-app'),
    navigateToThread: (threadId: string) => ipcRenderer.invoke('prompt-app-runner-navigate-to-thread', threadId),
    saveWindowSize: (promptAppId: string, width: number, height: number) =>
        ipcRenderer.invoke('prompt-app-save-window-size', promptAppId, width, height) as Promise<boolean>,
    registerShortcut: (promptAppId: string, promptAppData: { name: string; shortcut: string }) =>
        ipcRenderer.invoke('register-prompt-app-shortcut', promptAppId, promptAppData) as Promise<boolean>,
    unregisterShortcut: (promptAppId: string) => ipcRenderer.invoke('unregister-prompt-app-shortcut', promptAppId) as Promise<boolean>,
});

// Expose quick chat window API
contextBridge.exposeInMainWorld('quickChatWindow', {
    toggle: () => ipcRenderer.invoke('quick-chat-window-toggle'),
    close: () => ipcRenderer.invoke('quick-chat-window-close'),
    hide: () => ipcRenderer.invoke('quick-chat-window-hide'),
    expand: (threadId?: string, options?: { selectedMCPServers?: string[]; selectedTools?: string[] | '__auto__' }) =>
        ipcRenderer.invoke('quick-chat-window-expand', threadId, options),
    updateShortcut: (shortcut: string) => ipcRenderer.invoke('update-quick-chat-shortcut', shortcut),
    initializeShortcut: (shortcut?: string) => ipcRenderer.invoke('initialize-quick-chat-shortcut', shortcut),
    onFocusInput: (callback: () => void) => {
        ipcRenderer.on('quick-chat-focus-input', callback);
        return () => ipcRenderer.removeAllListeners('quick-chat-focus-input');
    },
    setClickThrough: (enabled: boolean) => ipcRenderer.invoke('quick-chat-set-clickthrough', enabled) as Promise<boolean>,
    getClickThrough: () => ipcRenderer.invoke('quick-chat-get-clickthrough') as Promise<boolean>,
    onClickThroughChanged: (callback: (enabled: boolean) => void) => {
        const handler = (_event: unknown, enabled: boolean) => callback(enabled);
        ipcRenderer.on('quick-chat-clickthrough-changed', handler);
        return () => ipcRenderer.removeListener('quick-chat-clickthrough-changed', handler);
    },
    onNeedsAccessibilityPermission: (callback: () => void) => {
        const handler = () => callback();
        ipcRenderer.on('quick-chat-needs-ax-permission', handler);
        return () => ipcRenderer.removeListener('quick-chat-needs-ax-permission', handler);
    },
    // Hummingbird-style pre-warmed context. Main kicks off both captures
    // when the window becomes visible and pushes results here; renderer
    // caches them and ships the cache with the next message send.
    onFrontAppContext: (callback: (ctx: unknown) => void) => {
        const handler = (_event: unknown, ctx: unknown) => callback(ctx);
        ipcRenderer.on('quick-chat:front-app-context', handler);
        return () => ipcRenderer.removeListener('quick-chat:front-app-context', handler);
    },
    onTraversedContent: (callback: (result: unknown) => void) => {
        const handler = (_event: unknown, result: unknown) => callback(result);
        ipcRenderer.on('quick-chat:traversed-content', handler);
        return () => ipcRenderer.removeListener('quick-chat:traversed-content', handler);
    },
    onAppIcon: (callback: (payload: unknown) => void) => {
        const handler = (_event: unknown, payload: unknown) => callback(payload);
        ipcRenderer.on('quick-chat:app-icon', handler);
        return () => ipcRenderer.removeListener('quick-chat:app-icon', handler);
    },
    getCachedContext: () => ipcRenderer.invoke('quick-chat:get-cached-context'),
    recaptureContext: () => ipcRenderer.invoke('quick-chat:recapture-context'),
    getFrontAppContext: () => ipcRenderer.invoke('quick-chat:get-front-app-context'),
    traverseApp: (pid: number) => ipcRenderer.invoke('quick-chat:traverse-app', pid),
});

// Appshots — Codex-style "press double-modifier to attach the frontmost
// window as a chat input". The main process (electron/services/appshotService.ts)
// owns state; the renderer just reads/writes here.
contextBridge.exposeInMainWorld('appshots', {
    getState: () =>
        ipcRenderer.invoke('appshot:get-state') as Promise<{
            supported: boolean;
            platform: NodeJS.Platform;
            configuredHotkey: 'DoubleCommand' | 'DoubleOption' | 'DoubleShift' | 'BothCommand' | 'BothOption' | 'BothShift' | null;
            isActive: boolean;
        }>,
    setHotkey: (hotkey: 'DoubleCommand' | 'DoubleOption' | 'DoubleShift' | 'BothCommand' | 'BothOption' | 'BothShift' | null) =>
        ipcRenderer.invoke('appshot:set-hotkey', hotkey),
    captureNow: () => ipcRenderer.invoke('appshot:capture-now') as Promise<boolean>,
    prewarm: () => ipcRenderer.invoke('appshot:prewarm') as Promise<{ ok: boolean; error?: string }>,
    // Main → renderer broadcast for the lifecycle of a capture. The chat
    // composer listens to all three:
    //   starting → draw a pending chip (animation kicks in)
    //   fired   → swap the chip with the real screenshot + AX text
    //   failed  → flash an error toast, drop the chip
    onStarting: (callback: (payload: { requestId: string }) => void) => {
        const handler = (_event: unknown, payload: { requestId: string }) => callback(payload);
        ipcRenderer.on('appshot-shortcut-starting', handler);
        return () => ipcRenderer.removeListener('appshot-shortcut-starting', handler);
    },
    onFired: (
        callback: (payload: {
            requestId: string;
            capture: {
                imagePath: string;
                width: number;
                height: number;
                scaleFactor: number;
                axText: string;
                app: {
                    found: true;
                    bundleIdentifier: string | null;
                    name: string;
                    pid: number;
                    windowId: number | null;
                    windowTitle: string | null;
                    windowFrame: { x: number; y: number; width: number; height: number } | null;
                    iconDataURL: string | null;
                    scaleFactor: number;
                };
            };
        }) => void
    ) => {
        const handler = (_event: unknown, payload: Parameters<typeof callback>[0]) => callback(payload);
        ipcRenderer.on('appshot-shortcut-fired', handler);
        return () => ipcRenderer.removeListener('appshot-shortcut-fired', handler);
    },
    onFailed: (callback: (payload: { requestId: string; reason: string; message?: string }) => void) => {
        const handler = (_event: unknown, payload: Parameters<typeof callback>[0]) => callback(payload);
        ipcRenderer.on('appshot-shortcut-failed', handler);
        return () => ipcRenderer.removeListener('appshot-shortcut-failed', handler);
    },
    // Late update: the screenshot lands within ~50ms but the AX text
    // outline can take 100ms-1s on big apps (Mail, Outlook). Daemon
    // emits this once AX is done so the hidden context map gets
    // backfilled before the user submits the chat message.
    onContextUpdate: (callback: (payload: { imagePath: string; axText: string }) => void) => {
        const handler = (_event: unknown, payload: Parameters<typeof callback>[0]) => callback(payload);
        ipcRenderer.on('appshot-context-update', handler);
        return () => ipcRenderer.removeListener('appshot-context-update', handler);
    },
});

// Window Capture — screenshot Alma's own window (no OS permission needed),
// with DOM-level privacy redaction and canvas compositing done in the
// renderer. The main process (electron/services/windowCaptureService.ts)
// supplies raw pixels, clipboard/save-dialog access, and the managed
// custom-wallpaper file.
contextBridge.exposeInMainWorld('windowCapture', {
    begin: () => ipcRenderer.invoke('window-capture:begin') as Promise<{ ok: boolean }>,
    capturePage: (opts?: { preferNative?: boolean }) =>
        ipcRenderer.invoke('window-capture:page', opts) as Promise<{
            ok: boolean;
            dataUrl?: string;
            scaleFactor?: number;
            /** true when the bitmap came from macOS screencapture (native shadow baked in). */
            native?: boolean;
            error?: string;
        }>,
    copyImage: (dataUrl: string) => ipcRenderer.invoke('window-capture:copy', dataUrl) as Promise<{ ok: boolean; error?: string }>,
    saveImage: (dataUrl: string, defaultFileName?: string) =>
        ipcRenderer.invoke('window-capture:save', { dataUrl, defaultFileName }) as Promise<{
            ok: boolean;
            canceled?: boolean;
            filePath?: string;
            error?: string;
        }>,
    pickWallpaper: () => ipcRenderer.invoke('window-capture:pick-wallpaper') as Promise<{ ok: boolean; canceled?: boolean; dataUrl?: string; error?: string }>,
    getWallpaper: () => ipcRenderer.invoke('window-capture:get-wallpaper') as Promise<{ ok: boolean; dataUrl?: string }>,
    clearWallpaper: () => ipcRenderer.invoke('window-capture:clear-wallpaper') as Promise<{ ok: boolean }>,
    // Headless bridge: HTTP API / `alma capture` asks the renderer to run the
    // full pipeline; the renderer answers through sendResult.
    onCaptureRequest: (callback: (payload: { requestId: string; options: Record<string, unknown> }) => void) => {
        const handler = (_event: unknown, payload: Parameters<typeof callback>[0]) => callback(payload);
        ipcRenderer.on('window-capture:request', handler);
        return () => ipcRenderer.removeListener('window-capture:request', handler);
    },
    sendResult: (payload: { requestId: string; ok: boolean; dataUrl?: string; error?: string }) =>
        ipcRenderer.invoke('window-capture:result', payload) as Promise<void>,
});

contextBridge.exposeInMainWorld('moreMenu', {
    open: (payload: { clientRect: { x: number; y: number; width: number; height: number }; showExternalThreads?: boolean }) =>
        ipcRenderer.invoke('more-menu:open', payload),
    close: () => ipcRenderer.invoke('more-menu:close'),
    cancelClose: () => ipcRenderer.invoke('more-menu:cancel-close'),
    scheduleClose: () => ipcRenderer.invoke('more-menu:schedule-close'),
    reportSize: (width: number, height: number) => ipcRenderer.invoke('more-menu:report-size', width, height),
    emit: (action: string, payload?: unknown) => ipcRenderer.invoke('more-menu:emit', action, payload),
    prewarm: () => ipcRenderer.invoke('more-menu:prewarm'),
    onSetAnchor: (callback: (data: { arrowOffsetX: number; showExternalThreads: boolean }) => void) => {
        const handler = (_event: IpcRendererEvent, data: { arrowOffsetX: number; showExternalThreads: boolean }) => callback(data);
        ipcRenderer.on('more-menu:set-anchor', handler);
        return () => ipcRenderer.removeListener('more-menu:set-anchor', handler);
    },
    onHide: (callback: () => void) => {
        const handler = () => callback();
        ipcRenderer.on('more-menu:hide', handler);
        return () => ipcRenderer.removeListener('more-menu:hide', handler);
    },
    // In-app popover path (Linux): the main process cannot position the
    // separate popover window under Wayland, so it asks the requesting
    // window to render the menu in-DOM instead.
    onShowInApp: (callback: (data: { clientRect: { x: number; y: number; width: number; height: number }; showExternalThreads: boolean }) => void) => {
        const handler = (_event: IpcRendererEvent, data: Parameters<typeof callback>[0]) => callback(data);
        ipcRenderer.on('more-menu:show-inapp', handler);
        return () => ipcRenderer.removeListener('more-menu:show-inapp', handler);
    },
    onHideInApp: (callback: () => void) => {
        const handler = () => callback();
        ipcRenderer.on('more-menu:hide-inapp', handler);
        return () => ipcRenderer.removeListener('more-menu:hide-inapp', handler);
    },
    onAction: (callback: (data: { action: string; payload?: unknown }) => void) => {
        const handler = (_event: IpcRendererEvent, data: { action: string; payload?: unknown }) => callback(data);
        ipcRenderer.on('more-menu:action', handler);
        return () => ipcRenderer.removeListener('more-menu:action', handler);
    },
    onState: (callback: (state: 'open' | 'closed') => void) => {
        const handler = (_event: IpcRendererEvent, state: 'open' | 'closed') => callback(state);
        ipcRenderer.on('more-menu:state', handler);
        return () => ipcRenderer.removeListener('more-menu:state', handler);
    },
});

// Unified permissions API (full checklist, used by the onboarding-style
// PermissionsScreen). The narrower `accessibility` API below stays for
// QuickChat's compact Permiso flow.
contextBridge.exposeInMainWorld('permissions', {
    getAll: () => ipcRenderer.invoke('permissions:get-all'),
    request: (key: 'accessibility' | 'screen_recording') => ipcRenderer.invoke('permissions:request', key),
    openSettings: (key: 'accessibility' | 'screen_recording') => ipcRenderer.invoke('permissions:open-settings', key),
    onStatusChanged: (callback: (perms: unknown) => void) => {
        const handler = (_event: IpcRendererEvent, perms: unknown) => callback(perms);
        ipcRenderer.on('permissions:status-changed', handler);
        return () => ipcRenderer.removeListener('permissions:status-changed', handler);
    },
});

// Expose accessibility permission API (Permiso-style flow).
contextBridge.exposeInMainWorld('accessibility', {
    getStatus: () => ipcRenderer.invoke('accessibility:get-status') as Promise<'granted' | 'denied' | 'unsupported'>,
    triggerSystemPrompt: () => ipcRenderer.invoke('accessibility:trigger-system-prompt') as Promise<'granted' | 'denied' | 'unsupported'>,
    openSettings: () => ipcRenderer.invoke('accessibility:open-settings'),
    startFlow: (opts?: { sourceFrame?: { x: number; y: number; width: number; height: number } }) =>
        ipcRenderer.invoke('accessibility:start-flow', opts ?? {}) as Promise<'started' | 'already-granted' | 'unsupported'>,
    closeOverlay: () => ipcRenderer.invoke('accessibility:close-overlay'),
    onStatusChanged: (callback: (status: 'granted' | 'denied' | 'unsupported') => void) => {
        const handler = (_event: unknown, status: 'granted' | 'denied' | 'unsupported') => callback(status);
        ipcRenderer.on('accessibility:status-changed', handler);
        return () => ipcRenderer.removeListener('accessibility:status-changed', handler);
    },
    startDrag: () => {
        // Fire-and-forget — main initiates the native drag from this very
        // event so the OS associates the gesture with the renderer's drag.
        // Main renders the drag image from the real app icon.
        ipcRenderer.send('permission-overlay:start-drag');
    },
    revealInFinder: () => ipcRenderer.invoke('permission-overlay:reveal-in-finder') as Promise<boolean>,
});

// Expose system file operations API
contextBridge.exposeInMainWorld('systemFile', {
    openInPreview: (filePath: string) => ipcRenderer.invoke('open-in-system-preview', filePath),
    openExternal: (url: string) => ipcRenderer.invoke('open-external-url', url),
    showItemInFolder: (filePath: string) => ipcRenderer.invoke('show-item-in-folder', filePath) as Promise<boolean>,
    readAsDataUrl: (fileUrl: string) => ipcRenderer.invoke('read-file-as-data-url', fileUrl) as Promise<{ success: boolean; dataUrl?: string; error?: string }>,
});

// Expose clipboard API (bypasses Web API permission issues in Electron)
contextBridge.exposeInMainWorld('electronClipboard', {
    writeText: (text: string) => ipcRenderer.invoke('clipboard-write-text', text),
    readText: () => ipcRenderer.invoke('clipboard-read-text') as Promise<string>,
    writeImage: (dataURL: string) => ipcRenderer.invoke('clipboard-write-image', dataURL),
    write: (data: { text?: string; html?: string; rtf?: string }) => ipcRenderer.invoke('clipboard-write', data),
});

// Expose gallery window API
contextBridge.exposeInMainWorld('minesweeperWindow', {
    open: () => ipcRenderer.invoke('minesweeper-window-open'),
    minimize: () => ipcRenderer.invoke('minesweeper-window-minimize'),
    openHelp: () => ipcRenderer.invoke('minesweeper-help-open'),
    closeHelp: () => ipcRenderer.invoke('minesweeper-help-close'),
    openScores: () => ipcRenderer.invoke('minesweeper-scores-open'),
    closeScores: () => ipcRenderer.invoke('minesweeper-scores-close'),
    resizeHelp: (width: number, height: number) => ipcRenderer.invoke('minesweeper-help-resize', width, height),
    resizeScores: (width: number, height: number) => ipcRenderer.invoke('minesweeper-scores-resize', width, height),
    openRecord: (level: string, seconds: number) => ipcRenderer.invoke('minesweeper-record-open', level, seconds),
    closeRecord: () => ipcRenderer.invoke('minesweeper-record-close'),
    resizeRecord: (width: number, height: number) => ipcRenderer.invoke('minesweeper-record-resize', width, height),
    close: () => ipcRenderer.invoke('minesweeper-window-close'),
    resize: (width: number, height: number) => ipcRenderer.invoke('minesweeper-window-resize', width, height),
});

contextBridge.exposeInMainWorld('galleryWindow', {
    open: (imageId?: string) => ipcRenderer.invoke('gallery-window-open', imageId),
    close: () => ipcRenderer.invoke('gallery-window-close'),
    navigateToThread: (threadId: string) => ipcRenderer.invoke('gallery-navigate-to-thread', threadId),
    onNavigateToImage: (callback: (imageId: string) => void) => {
        ipcRenderer.on('gallery-navigate-to-image', (_, imageId) => callback(imageId));
        return () => ipcRenderer.removeAllListeners('gallery-navigate-to-image');
    },
});

interface GalleryImageMeta {
    id: string;
    mediaType: string;
    filename?: string;
    threadId?: string;
    threadTitle?: string;
    messageId?: string;
    partIndex?: number;
    createdAt?: string;
    url?: string; // Direct URL - if provided, skip API fetch
    /** Mermaid source of a rasterized diagram — switches annotate-to-edit into "rewrite the mermaid code" mode. */
    mermaidSource?: string;
    /** The herdr agent chat the image came from: annotating hands the marked image back to its composer. */
    herdrChat?: string;
}

interface LightboxParams {
    images: GalleryImageMeta[];
    currentIndex: number;
    totalCount?: number;
    hasMore?: boolean;
    annotate?: boolean;
}

// Expose lightbox window API
contextBridge.exposeInMainWorld('lightboxWindow', {
    open: (params: LightboxParams) => ipcRenderer.invoke('lightbox-window-open', params),
    getInitialParams: () => ipcRenderer.invoke('lightbox-window-get-initial-params') as Promise<LightboxParams | null>,
    close: () => ipcRenderer.invoke('lightbox-window-close'),
    navigateToThread: (threadId: string) => ipcRenderer.invoke('lightbox-navigate-to-thread', threadId),
    editImageInThread: (params: { threadId: string; imageUrl: string; mediaType: string; instruction: string }) =>
        ipcRenderer.invoke('lightbox-edit-image-in-thread', params),
    annotateForHerdr: (params: { chat: string; image: string; draft: string }) => ipcRenderer.invoke('lightbox-herdr-annotated', params),
    onUpdate: (callback: (params: LightboxParams) => void) => {
        const handler = (_: IpcRendererEvent, params: LightboxParams) => callback(params);
        ipcRenderer.on('lightbox-update', handler);
        return () => ipcRenderer.off('lightbox-update', handler);
    },
});

// Expose live coding window API
contextBridge.exposeInMainWorld('liveCodingWindow', {
    open: (code?: string) => ipcRenderer.invoke('livecoding-window-open', code) as Promise<string>,
    close: () => ipcRenderer.invoke('livecoding-window-close') as Promise<void>,
    getPendingCode: () => ipcRenderer.invoke('livecoding-get-pending-code') as Promise<string | null>,
    sendToChat: (code: string) => ipcRenderer.invoke('livecoding-send-to-chat', code) as Promise<string>,
    onCodeReceived: (callback: (code: string) => void) => {
        ipcRenderer.on('livecoding-code', (_, code) => callback(code));
        return () => ipcRenderer.removeAllListeners('livecoding-code');
    },
    onShareCodeReceived: (callback: (code: string) => void) => {
        ipcRenderer.on('livecoding-share-code', (_, code) => callback(code));
        return () => ipcRenderer.removeAllListeners('livecoding-share-code');
    },
});

contextBridge.exposeInMainWorld('almaApp', {
    getInfo: () => ipcRenderer.invoke('app-get-info') as Promise<AppInfo>,
    checkForUpdates: () => ipcRenderer.invoke('app-check-for-updates') as Promise<ManualUpdateResult>,
    getUpdateInfo: () => ipcRenderer.invoke('app-get-update-info') as Promise<UpdateInfoPayload | null>,
    downloadUpdate: () => ipcRenderer.invoke('app-download-update') as Promise<{ success: boolean; error?: string }>,
    quitAndInstall: () => ipcRenderer.invoke('app-quit-and-install') as Promise<void>,
    onAutoUpdateStatus: (callback: (payload: AutoUpdateStatusPayload) => void) => {
        const handler = (_event: Electron.IpcRendererEvent, payload: AutoUpdateStatusPayload) => callback(payload);
        ipcRenderer.on('auto-update-status', handler);
        return () => ipcRenderer.removeListener('auto-update-status', handler);
    },
    setAutoStart: (enabled: boolean) => ipcRenderer.invoke('set-auto-start', enabled) as Promise<boolean>,
    getAutoStart: () => ipcRenderer.invoke('get-auto-start') as Promise<boolean>,
    setDockVisibility: (visible: boolean) => ipcRenderer.invoke('set-dock-visibility', visible) as Promise<boolean>,
    setTrayVisibility: (visible: boolean) => ipcRenderer.invoke('set-tray-visibility', visible) as Promise<boolean>,
    setAppIcon: (iconKey: string) => ipcRenderer.invoke('set-app-icon', iconKey) as Promise<boolean>,
});

// Plugin commands API
export interface PluginCommand {
    id: string;
    pluginId: string;
    title?: string;
    description?: string;
}

contextBridge.exposeInMainWorld('pluginCommands', {
    getAll: () => ipcRenderer.invoke('plugin-get-commands') as Promise<PluginCommand[]>,
    execute: (commandId: string, ...args: unknown[]) => ipcRenderer.invoke('plugin-execute-command', commandId, ...args),
});

// Playwright browser installation status
export type PlaywrightInstallStatus = {
    installed: boolean;
    installing: boolean;
    error?: string;
    progress?: string;
};

contextBridge.exposeInMainWorld('playwright', {
    getStatus: () => ipcRenderer.invoke('playwright-get-status') as Promise<PlaywrightInstallStatus>,
    install: () => ipcRenderer.invoke('playwright-install') as Promise<{ success: boolean; error?: string }>,
    onStatusChange: (callback: (status: PlaywrightInstallStatus) => void) => {
        const handler = (_event: Electron.IpcRendererEvent, status: PlaywrightInstallStatus) => callback(status);
        ipcRenderer.on('playwright-install-status', handler);
        return () => ipcRenderer.removeListener('playwright-install-status', handler);
    },
});

// Expose directory selection API
contextBridge.exposeInMainWorld('selectDirectory', () => ipcRenderer.invoke('select-directory') as Promise<string | null>);

// Expose webUtils.getPathForFile for drag-and-drop file path resolution (File.path removed in Electron 32)
contextBridge.exposeInMainWorld('getPathForFile', (file: File) => webUtils.getPathForFile(file));

// Expose file selection and read API
contextBridge.exposeInMainWorld(
    'selectAndReadFile',
    (options?: { filters?: { name: string; extensions: string[] }[] }) =>
        ipcRenderer.invoke('select-and-read-file', options) as Promise<{ filePath: string; content: string } | null>
);

// GitHub Copilot OAuth types
export interface CopilotAuthResponse {
    device_code: string;
    user_code: string;
    verification_uri: string;
    expires_in: number;
    interval: number;
}

export interface CopilotTokenResponse {
    access_token?: string;
    token_type?: string;
    scope?: string;
    error?: string;
    error_description?: string;
}

export interface CopilotApiTokenResponse {
    token: string;
    expires_at: number;
    refresh_in?: number;
    error?: string;
}

export interface CopilotUserResponse {
    login: string;
    avatar: string;
}

// Copilot account info (multi-account support)
export interface CopilotAccountInfo {
    id: string; // GitHub username
    username: string;
    avatar: string;
}

// Expose GitHub Copilot OAuth API
contextBridge.exposeInMainWorld('copilot', {
    getAuthMessage: (headers?: Record<string, string>) => ipcRenderer.invoke('copilot-get-auth-message', headers) as Promise<CopilotAuthResponse>,
    getCopilotToken: (deviceCode: string, headers?: Record<string, string>) =>
        ipcRenderer.invoke('copilot-get-copilot-token', deviceCode, headers) as Promise<CopilotTokenResponse>,
    saveCopilotToken: (accessToken: string) => ipcRenderer.invoke('copilot-save-copilot-token', accessToken) as Promise<CopilotAccountInfo>,
    getToken: (headers?: Record<string, string>) => ipcRenderer.invoke('copilot-get-token', headers) as Promise<CopilotApiTokenResponse>,
    getTokenForAccount: (accountId: string, headers?: Record<string, string>) =>
        ipcRenderer.invoke('copilot-get-token-for-account', accountId, headers) as Promise<CopilotApiTokenResponse>,
    logout: (accountId?: string) => ipcRenderer.invoke('copilot-logout', accountId) as Promise<void>,
    getUser: (accessToken: string) => ipcRenderer.invoke('copilot-get-user', accessToken) as Promise<CopilotUserResponse>,
    isAuthenticated: () => ipcRenderer.invoke('copilot-is-authenticated') as Promise<boolean>,
    listAccounts: () => ipcRenderer.invoke('copilot-list-accounts') as Promise<CopilotAccountInfo[]>,
    removeAccount: (accountId: string) => ipcRenderer.invoke('copilot-remove-account', accountId) as Promise<void>,
});

// Claude Subscribe (Pro/Max) OAuth types
export interface ClaudeSubscriptionAuthUrl {
    authUrl: string;
    codeVerifier: string;
    state: string;
}

export interface ClaudeSubscriptionTokens {
    access_token: string;
    refresh_token: string;
    expires_in: number;
    expires_at: number;
    token_type: string;
    scope?: string;
}

export interface ClaudeSubscriptionModel {
    id: string;
    name: string;
    maxInputTokens?: number;
    maxOutputTokens?: number;
}

export interface ClaudeSubscriptionQuotaWindow {
    utilization: number;
    resetsAt: string | null;
}

export interface ClaudeSubscriptionQuota {
    fiveHour?: ClaudeSubscriptionQuotaWindow;
    sevenDay?: ClaudeSubscriptionQuotaWindow;
    sevenDayOpus?: ClaudeSubscriptionQuotaWindow;
    sevenDaySonnet?: ClaudeSubscriptionQuotaWindow;
    subscriptionType?: string | null;
    extraUsage?: {
        isEnabled: boolean;
        monthlyLimit: number | null;
        usedCredits: number | null;
        utilization: number | null;
        currency: string | null;
    } | null;
}

export interface ClaudeSubscriptionCliStatus {
    installed: boolean;
    binaryPath: string | null;
    loggedIn: boolean;
    version: string | null;
}

// Expose Claude Subscribe (Pro/Max) OAuth API
contextBridge.exposeInMainWorld('claudeSubscription', {
    getAuthUrl: () => ipcRenderer.invoke('claude-subscription-get-auth-url') as Promise<ClaudeSubscriptionAuthUrl>,
    startAuthorization: () => ipcRenderer.invoke('claude-subscription-start-authorization') as Promise<{ codeVerifier: string }>,
    completeAuthorization: (code: string, codeVerifier?: string) =>
        ipcRenderer.invoke('claude-subscription-complete-authorization', code, codeVerifier) as Promise<ClaudeSubscriptionTokens>,
    cancelAuthorization: () => ipcRenderer.invoke('claude-subscription-cancel-authorization') as Promise<void>,
    authorize: () => ipcRenderer.invoke('claude-subscription-authorize') as Promise<ClaudeSubscriptionTokens>,
    getAccessToken: () => ipcRenderer.invoke('claude-subscription-get-access-token') as Promise<string>,
    refreshTokens: () => ipcRenderer.invoke('claude-subscription-refresh-tokens') as Promise<ClaudeSubscriptionTokens>,
    isAuthenticated: () => ipcRenderer.invoke('claude-subscription-is-authenticated') as Promise<boolean>,
    isTokenValid: () => ipcRenderer.invoke('claude-subscription-is-token-valid') as Promise<boolean>,
    logout: () => ipcRenderer.invoke('claude-subscription-logout') as Promise<void>,
    getModels: () => ipcRenderer.invoke('claude-subscription-get-models') as Promise<ClaudeSubscriptionModel[]>,
    getUserProfile: () => ipcRenderer.invoke('claude-subscription-get-user-profile') as Promise<{ email?: string; name?: string }>,
    getQuota: () => ipcRenderer.invoke('claude-subscription-get-quota') as Promise<ClaudeSubscriptionQuota>,
    getCliStatus: () => ipcRenderer.invoke('claude-subscription-get-cli-status') as Promise<ClaudeSubscriptionCliStatus>,
});

// MCP OAuth types
export interface MCPOAuthStatus {
    isAuthorized: boolean;
    needsReauth: boolean;
    expiresAt?: number;
    scope?: string;
    error?: string;
}

// Expose MCP OAuth API
contextBridge.exposeInMainWorld('mcpOAuth', {
    getStatus: (serverId: string) => ipcRenderer.invoke('mcp-oauth-get-status', serverId) as Promise<MCPOAuthStatus>,
    startAuth: (serverId: string, serverUrl: string) =>
        ipcRenderer.invoke('mcp-oauth-start', serverId, serverUrl) as Promise<{ success: boolean; error?: string }>,
    revoke: (serverId: string) => ipcRenderer.invoke('mcp-oauth-revoke', serverId) as Promise<{ success: boolean }>,
    onAuthCallback: (callback: (serverId: string, result: { success: boolean; error?: string }) => void) => {
        const handler = (_: unknown, serverId: string, result: { success: boolean; error?: string }) => callback(serverId, result);
        ipcRenderer.on('mcp-oauth-callback', handler);
        return () => ipcRenderer.removeListener('mcp-oauth-callback', handler);
    },
    // Listen for servers that need re-authorization (token expired or refresh failed)
    onNeedsReauth: (callback: (serverId: string, serverName: string) => void) => {
        const handler = (_: unknown, serverId: string, serverName: string) => callback(serverId, serverName);
        ipcRenderer.on('mcp-oauth-needs-reauth', handler);
        return () => ipcRenderer.removeListener('mcp-oauth-needs-reauth', handler);
    },
});

// Whisper speech-to-text types
export interface WhisperStatus {
    initialized: boolean;
    currentModel: string | null;
    downloadedModels: string[];
}

export interface WhisperTranscribeResult {
    text: string;
    error?: string;
}

// Expose Whisper speech-to-text API
contextBridge.exposeInMainWorld('whisper', {
    getStatus: () => ipcRenderer.invoke('whisper-get-status') as Promise<WhisperStatus>,
    initialize: (modelId: string, language?: string) =>
        ipcRenderer.invoke('whisper-initialize', modelId, language) as Promise<{ success: boolean; error?: string }>,
    transcribe: (audioData: Float32Array, sampleRate: number) => {
        // Convert Float32Array to regular array for IPC serialization
        const audioArray = Array.from(audioData);
        return ipcRenderer.invoke('whisper-transcribe', audioArray, sampleRate) as Promise<WhisperTranscribeResult>;
    },
    dispose: () => ipcRenderer.invoke('whisper-dispose') as Promise<void>,
    getMicrophoneStatus: () => ipcRenderer.invoke('get-microphone-status') as Promise<string>,
    requestMicrophonePermission: () => ipcRenderer.invoke('request-microphone-permission') as Promise<{ granted: boolean; status?: string }>,
    openMicrophoneSettings: () => ipcRenderer.invoke('open-microphone-settings') as Promise<void>,
});

// Xiaohongshu cookie types
export interface XiaohongshuCookie {
    domain: string;
    expirationDate?: number;
    hostOnly?: boolean;
    httpOnly?: boolean;
    name: string;
    path: string;
    sameSite?: string;
    secure?: boolean;
    session?: boolean;
    storeId?: string;
    value: string;
}

export interface XiaohongshuExportResult {
    success: boolean;
    cookies?: XiaohongshuCookie[];
    error?: string;
}

export interface XiaohongshuImportResult {
    success: boolean;
    importedCount?: number;
    error?: string;
}

export interface XiaohongshuClearResult {
    success: boolean;
    clearedCount?: number;
    error?: string;
}

// Expose WebSearch debug API
contextBridge.exposeInMainWorld('webSearch', {
    openDebugWindow: () => ipcRenderer.invoke('websearch-open-debug-window') as Promise<string>,
    openXiaohongshuDebugWindow: () => ipcRenderer.invoke('websearch-open-xiaohongshu-debug-window') as Promise<string>,
    exportXiaohongshuCookies: () => ipcRenderer.invoke('xiaohongshu-export-cookies') as Promise<XiaohongshuExportResult>,
    importXiaohongshuCookies: (cookiesJson: string) => ipcRenderer.invoke('xiaohongshu-import-cookies', cookiesJson) as Promise<XiaohongshuImportResult>,
    clearXiaohongshuCookies: () => ipcRenderer.invoke('xiaohongshu-clear-cookies') as Promise<XiaohongshuClearResult>,
});

// Expose WebFetch debug API
contextBridge.exposeInMainWorld('webFetch', {
    openBrowser: (url?: string) => ipcRenderer.invoke('webfetch-open-debug-window', url) as Promise<string>,
});

// Plugin Theme types
export interface PluginThemeApplyEvent {
    themeId: string;
    themeName: string;
    type: 'dark' | 'light';
    cssVariables: Record<string, string>;
}

// Expose plugin theme API
contextBridge.exposeInMainWorld('pluginTheme', {
    onApply: (callback: (event: PluginThemeApplyEvent) => void) => {
        const handler = (_: Electron.IpcRendererEvent, event: PluginThemeApplyEvent) => callback(event);
        ipcRenderer.on('plugin-theme-apply', handler);
        return () => ipcRenderer.removeListener('plugin-theme-apply', handler);
    },
    onClear: (callback: () => void) => {
        const handler = () => callback();
        ipcRenderer.on('plugin-theme-clear', handler);
        return () => ipcRenderer.removeListener('plugin-theme-clear', handler);
    },
});

// Plugin Status Bar types
export interface StatusBarItemState {
    id: string;
    pluginId: string;
    text: string;
    tooltip?: string;
    command?: string;
    alignment: 'left' | 'right';
    priority: number;
    visible: boolean;
}

export interface PluginStatusBarUpdateEvent {
    items: StatusBarItemState[];
}

// Expose plugin status bar API
contextBridge.exposeInMainWorld('pluginStatusBar', {
    onUpdate: (callback: (event: PluginStatusBarUpdateEvent) => void) => {
        const handler = (_: Electron.IpcRendererEvent, event: PluginStatusBarUpdateEvent) => callback(event);
        ipcRenderer.on('plugin-statusbar-update', handler);
        return () => ipcRenderer.removeListener('plugin-statusbar-update', handler);
    },
    getState: () => ipcRenderer.invoke('plugin-statusbar-get-state') as Promise<PluginStatusBarUpdateEvent>,
    executeCommand: (pluginId: string, command: string) => ipcRenderer.invoke('plugin-statusbar-execute-command', pluginId, command),
});

// Plugin Input Box types
export interface PluginInputBoxRequest {
    requestId: string;
    title?: string;
    prompt?: string;
    placeholder?: string;
    value?: string;
    password?: boolean;
}

// Expose plugin input box API for in-app modal
contextBridge.exposeInMainWorld('pluginInputBox', {
    onShow: (callback: (request: PluginInputBoxRequest) => void) => {
        const handler = (_: Electron.IpcRendererEvent, request: PluginInputBoxRequest) => callback(request);
        ipcRenderer.on('plugin-input-box-show', handler);
        return () => ipcRenderer.removeListener('plugin-input-box-show', handler);
    },
    onDismiss: (callback: (requestId: string) => void) => {
        const handler = (_: Electron.IpcRendererEvent, requestId: string) => callback(requestId);
        ipcRenderer.on('plugin-input-box-dismiss', handler);
        return () => ipcRenderer.removeListener('plugin-input-box-dismiss', handler);
    },
    respond: (requestId: string, value: string | null) => ipcRenderer.invoke('plugin-input-box-respond', requestId, value),
});

// Quick pick item interface
interface PluginQuickPickItem<T = unknown> {
    label: string;
    description?: string;
    detail?: string;
    value: T;
}

// Quick pick request interface
interface PluginQuickPickRequest {
    requestId: string;
    items: PluginQuickPickItem[];
    title?: string;
    placeholder?: string;
    canSelectMany?: boolean;
}

// Expose plugin quick pick API for in-app modal
contextBridge.exposeInMainWorld('pluginQuickPick', {
    onShow: (callback: (request: PluginQuickPickRequest) => void) => {
        const handler = (_: Electron.IpcRendererEvent, request: PluginQuickPickRequest) => callback(request);
        ipcRenderer.on('plugin-quick-pick-show', handler);
        return () => ipcRenderer.removeListener('plugin-quick-pick-show', handler);
    },
    onDismiss: (callback: (requestId: string) => void) => {
        const handler = (_: Electron.IpcRendererEvent, requestId: string) => callback(requestId);
        ipcRenderer.on('plugin-quick-pick-dismiss', handler);
        return () => ipcRenderer.removeListener('plugin-quick-pick-dismiss', handler);
    },
    respond: (requestId: string, value: unknown | null) => ipcRenderer.invoke('plugin-quick-pick-respond', requestId, value),
});

// Confirm dialog request interface
interface PluginConfirmDialogRequest {
    requestId: string;
    message: string;
    title?: string;
    confirmLabel?: string;
    cancelLabel?: string;
    type?: 'info' | 'warning' | 'danger';
}

// Expose plugin confirm dialog API for in-app modal
contextBridge.exposeInMainWorld('pluginConfirmDialog', {
    onShow: (callback: (request: PluginConfirmDialogRequest) => void) => {
        const handler = (_: Electron.IpcRendererEvent, request: PluginConfirmDialogRequest) => callback(request);
        ipcRenderer.on('plugin-confirm-dialog-show', handler);
        return () => ipcRenderer.removeListener('plugin-confirm-dialog-show', handler);
    },
    onDismiss: (callback: (requestId: string) => void) => {
        const handler = (_: Electron.IpcRendererEvent, requestId: string) => callback(requestId);
        ipcRenderer.on('plugin-confirm-dialog-dismiss', handler);
        return () => ipcRenderer.removeListener('plugin-confirm-dialog-dismiss', handler);
    },
    respond: (requestId: string, confirmed: boolean) => ipcRenderer.invoke('plugin-confirm-dialog-respond', requestId, confirmed),
});

interface ToolApprovalDialogRequest {
    requestId: string;
    source: 'bash' | 'acp';
    title: string;
    message: string;
    confirmLabel?: string;
    cancelLabel?: string;
    type?: 'info' | 'warning' | 'danger';
    threadId?: string;
    metadata?: Record<string, unknown>;
}

interface ToolApprovalDialogResolution {
    requestId: string;
    approved: boolean;
    reason: 'approved' | 'rejected' | 'timeout' | 'no-window' | 'aborted';
    action?: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
    denyReason?: string;
}

interface ToolApprovalDialogResponse {
    action: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
    reason?: string;
}

contextBridge.exposeInMainWorld('toolApprovalDialog', {
    onShow: (callback: (request: ToolApprovalDialogRequest) => void) => {
        const handler = (_: Electron.IpcRendererEvent, request: ToolApprovalDialogRequest) => callback(request);
        ipcRenderer.on('tool-approval-dialog-show', handler);
        return () => ipcRenderer.removeListener('tool-approval-dialog-show', handler);
    },
    onResolved: (callback: (resolution: ToolApprovalDialogResolution) => void) => {
        const handler = (_: Electron.IpcRendererEvent, resolution: ToolApprovalDialogResolution) => callback(resolution);
        ipcRenderer.on('tool-approval-dialog-resolved', handler);
        return () => ipcRenderer.removeListener('tool-approval-dialog-resolved', handler);
    },
    respond: (requestId: string, response: boolean | ToolApprovalDialogResponse) => ipcRenderer.invoke('tool-approval-dialog-respond', requestId, response),
    // Pull-sync: fetch every approval still pending in the main process. A
    // (re)loaded window has lost its in-memory pending state — without this,
    // an approval delivered before the reload would wait invisibly forever.
    getPending: (): Promise<ToolApprovalDialogRequest[]> => ipcRenderer.invoke('tool-approval-dialog-pending'),
});

// --- AskUserQuestion interactive question card ---
interface UserQuestionOption {
    label: string;
    description?: string;
    preview?: string;
}
interface UserQuestionItem {
    header: string;
    question: string;
    multiSelect: boolean;
    allowCustomAnswer: boolean;
    isSecret?: boolean;
    options: UserQuestionOption[];
}
interface UserQuestionDialogRequest {
    requestId: string;
    source: 'claude' | 'codex';
    questions: UserQuestionItem[];
    threadId?: string;
    metadata?: Record<string, unknown>;
}
interface UserQuestionDialogResolution {
    requestId: string;
    action: 'accept' | 'decline' | 'cancel';
    reason: 'answered' | 'declined' | 'cancelled' | 'timeout' | 'no-window';
}
interface UserQuestionAnswer {
    selected: string[];
    custom?: string;
}
interface UserQuestionDialogResponse {
    action: 'accept' | 'decline' | 'cancel';
    answers?: UserQuestionAnswer[];
}

contextBridge.exposeInMainWorld('userQuestionDialog', {
    getPending: (): Promise<UserQuestionDialogRequest[]> => ipcRenderer.invoke('user-question-dialog-pending'),
    onShow: (callback: (request: UserQuestionDialogRequest) => void) => {
        const handler = (_: Electron.IpcRendererEvent, request: UserQuestionDialogRequest) => callback(request);
        ipcRenderer.on('user-question-dialog-show', handler);
        return () => ipcRenderer.removeListener('user-question-dialog-show', handler);
    },
    onResolved: (callback: (resolution: UserQuestionDialogResolution) => void) => {
        const handler = (_: Electron.IpcRendererEvent, resolution: UserQuestionDialogResolution) => callback(resolution);
        ipcRenderer.on('user-question-dialog-resolved', handler);
        return () => ipcRenderer.removeListener('user-question-dialog-resolved', handler);
    },
    respond: (requestId: string, response: UserQuestionDialogResponse) => ipcRenderer.invoke('user-question-dialog-respond', requestId, response),
});

// Notification request interface
interface PluginNotificationRequest {
    message: string;
    type: 'info' | 'success' | 'warning' | 'error';
    duration?: number;
}

// Expose plugin notification API
contextBridge.exposeInMainWorld('pluginNotification', {
    onShow: (callback: (request: PluginNotificationRequest) => void) => {
        const handler = (_: Electron.IpcRendererEvent, request: PluginNotificationRequest) => callback(request);
        ipcRenderer.on('plugin-notification-show', handler);
        return () => ipcRenderer.removeListener('plugin-notification-show', handler);
    },
});

// Expose floating-overlay notification trigger. The actual notification
// rendering happens inside the dedicated `notifications.html` window — this
// surface only exists for callers in any other Alma window (main, settings,
// quick-chat) that want to fire a global notification, plus a `test()` helper
// that lets us exercise the panel from devtools without writing a feature.
contextBridge.exposeInMainWorld('almaNotifications', {
    notify: (input: unknown) => ipcRenderer.invoke('alma-notification:public-notify', input) as Promise<string>,
    clearAll: () => ipcRenderer.invoke('alma-notification:public-clear-all') as Promise<void>,
    test: () => ipcRenderer.invoke('alma-notification:public-test') as Promise<string>,
    /**
     * Push the current theme snapshot to the notification panel.
     * Called by every Alma window's ThemeProvider whenever effectiveTheme /
     * base46 vars / font tokens change. The notification panel is its own
     * BrowserWindow so it can't inherit the main window's `<html>` mutations
     * — this is how it stays in sync with theme switches.
     */
    setTheme: (snapshot: {
        mode: 'light' | 'dark';
        themeSource?: 'system' | 'light' | 'dark';
        cssVars?: Record<string, string>;
        fontFamily?: string;
        fontSize?: number;
    }) => ipcRenderer.invoke('alma-notification:set-theme', snapshot) as Promise<void>,
});

// Internal API used by the dedicated `notifications.html` renderer. It needs
// proper subscribe/unsubscribe handles (the generic `window.ipcRenderer.on`
// wrapper above swallows the listener identity and breaks `.off()`), so we
// give it its own surface that returns unsubscribe functions like the rest
// of Alma's window-specific bridges.
contextBridge.exposeInMainWorld('notificationWindow', {
    onShow: (callback: (notification: unknown) => void) => {
        const handler = (_evt: Electron.IpcRendererEvent, notification: unknown) => callback(notification);
        ipcRenderer.on('alma-notification:show', handler);
        return () => ipcRenderer.removeListener('alma-notification:show', handler);
    },
    onQueueChanged: (callback: (count: number) => void) => {
        const handler = (_evt: Electron.IpcRendererEvent, count: number) => callback(count);
        ipcRenderer.on('alma-notification:queue-changed', handler);
        return () => ipcRenderer.removeListener('alma-notification:queue-changed', handler);
    },
    sendDismiss: () => ipcRenderer.send('alma-notification:dismiss'),
    sendClearAll: () => ipcRenderer.send('alma-notification:clear-all'),
    sendClick: (id: string) => ipcRenderer.send('alma-notification:click', { id }),
    sendAction: (id: string, actionId: string) => ipcRenderer.send('alma-notification:action', { id, actionId }),
    sendPresented: (id: string) => ipcRenderer.send('alma-notification:presented', { id }),
    setClickThrough: (enabled: boolean) => ipcRenderer.send('alma-notification:set-clickthrough', enabled),
    setCardRect: (rect: { x: number; y: number; width: number; height: number } | null) => ipcRenderer.send('alma-notification:set-card-rect', rect),
    onTheme: (callback: (snapshot: unknown) => void) => {
        const handler = (_evt: Electron.IpcRendererEvent, snapshot: unknown) => callback(snapshot);
        ipcRenderer.on('alma-notification:theme', handler);
        return () => ipcRenderer.removeListener('alma-notification:theme', handler);
    },
    getTheme: () => ipcRenderer.invoke('alma-notification:get-theme') as Promise<unknown>,
});

// ============================================================================
// Snapshot Service API
// ============================================================================

export interface SnapshotMeta {
    id: string;
    timestamp: string;
    message: string;
    parentId: string | null;
    stats: {
        added: number;
        modified: number;
        deleted: number;
    };
}

export interface Snapshot extends SnapshotMeta {
    index: { [filePath: string]: string };
}

export interface SnapshotDiff {
    added: string[];
    modified: string[];
    deleted: string[];
}

export interface RollbackResult {
    success: boolean;
    restoredFiles: string[];
    backupPath?: string;
    error?: string;
}

// Expose snapshot service API for file rollback functionality
contextBridge.exposeInMainWorld('snapshot', {
    // Create a full workspace snapshot
    create: (workspaceRoot: string, message: string) => ipcRenderer.invoke('snapshot-create', workspaceRoot, message) as Promise<Snapshot>,

    // Snapshot a single file before modification
    snapshotFile: (workspaceRoot: string, filePath: string) => ipcRenderer.invoke('snapshot-file', workspaceRoot, filePath) as Promise<string | null>,

    // List all snapshots
    list: (workspaceRoot: string) => ipcRenderer.invoke('snapshot-list', workspaceRoot) as Promise<SnapshotMeta[]>,

    // Get a specific snapshot by ID
    get: (workspaceRoot: string, snapshotId: string) => ipcRenderer.invoke('snapshot-get', workspaceRoot, snapshotId) as Promise<Snapshot | null>,

    // Get diff between snapshots or current state
    diff: (workspaceRoot: string, fromSnapshotId?: string, toSnapshotId?: string) =>
        ipcRenderer.invoke('snapshot-diff', workspaceRoot, fromSnapshotId, toSnapshotId) as Promise<SnapshotDiff>,

    // Rollback to a specific snapshot
    rollback: (workspaceRoot: string, snapshotId: string, createBackup?: boolean) =>
        ipcRenderer.invoke('snapshot-rollback', workspaceRoot, snapshotId, createBackup) as Promise<RollbackResult>,

    // Rollback a single file
    rollbackFile: (workspaceRoot: string, filePath: string, snapshotId?: string) =>
        ipcRenderer.invoke('snapshot-rollback-file', workspaceRoot, filePath, snapshotId) as Promise<RollbackResult>,

    // Clean up old snapshots (keep last N)
    cleanup: (workspaceRoot: string, keepCount?: number) => ipcRenderer.invoke('snapshot-cleanup', workspaceRoot, keepCount) as Promise<number>,
});
