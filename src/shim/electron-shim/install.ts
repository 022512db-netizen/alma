// Builds all the window.* bridges that the existing React renderer expects
// from electron/preload.ts, with iOS-side implementations.
//
// Categories:
//  - REAL: bridges with iOS-meaningful semantics (platform, apiServer,
//    electronClipboard, systemFile, almaApp)
//  - WIRED: bridges routed to the same backend over WebSocket
//    (ipcRenderer — for streaming, push events, etc.)
//  - NOOP: bridges that only make sense in a multi-window desktop
//    (windowControls, settingsWindow, quickChatWindow, ...)
//
// All NOOP bridges still satisfy the TS signatures from electron-env.d.ts
// so existing components do not crash on iOS.

import { ipcRendererShim } from './ipcRenderer';
import { apiServerShim } from './apiServer';
import { platformShim } from './platform';
import { systemFileShim } from './systemFile';
import { clipboardShim } from './electronClipboard';
import { almaAppShim } from './almaApp';
import { almaNotificationsShim } from './notifications';
import { cameraShim } from './camera';
import { hapticsShim } from './haptics';
import { registerPushNotifications } from './push';
import { whisperShim } from './webSpeechWhisper';
import { getRemoteApiBaseURL, setRemoteApiBaseURL } from '../lib/apiBase';
import { getBackendMode, setBackendMode } from '../local-server/mode';
import { applyPairingLink, forgetPairing, getPairingInfo, parsePairingLink } from '../lib/pairing';
import {
    windowControlsNoop,
    settingsWindowNoop,
    promptAppRunnerNoop,
    quickChatWindowNoop,
    moreMenuNoop,
    galleryWindowNoop,
    lightboxWindowNoop,
    liveCodingWindowNoop,
    notificationWindowNoop,
} from './window-noops';
import {
    permissionsNoop,
    accessibilityNoop,
    playwrightNoop,
    copilotNoop,
    claudeSubscriptionNoop,
    mcpOAuthNoop,
    webSearchNoop,
    webFetchNoop,
    snapshotNoop,
    pluginCommandsNoop,
    pluginThemeNoop,
    pluginStatusBarNoop,
    pluginInputBoxNoop,
    pluginQuickPickNoop,
    pluginConfirmDialogNoop,
    pluginNotificationNoop,
    toolApprovalDialogNoop,
    appshotsNoop,
} from './feature-noops';

const SHIM_TAG = '__almaIOSShimInstalled' as const;

declare global {
    interface Window {
        [SHIM_TAG]?: boolean;
    }
}

export function installElectronShim(): void {
    const w = window as unknown as Record<string, unknown>;
    if (w[SHIM_TAG]) return;
    w[SHIM_TAG] = true;

    // — REAL —
    w.ipcRenderer ??= ipcRendererShim;
    w.apiServer ??= apiServerShim;
    w.platform ??= platformShim;
    w.systemFile ??= systemFileShim;
    w.electronClipboard ??= clipboardShim;
    w.almaApp ??= almaAppShim;

    // — Multi-window NOOPs (single-window iOS app) —
    w.windowControls ??= windowControlsNoop;
    w.settingsWindow ??= settingsWindowNoop;
    w.promptAppRunner ??= promptAppRunnerNoop;
    w.quickChatWindow ??= quickChatWindowNoop;
    w.moreMenu ??= moreMenuNoop;
    w.galleryWindow ??= galleryWindowNoop;
    w.lightboxWindow ??= lightboxWindowNoop;
    w.liveCodingWindow ??= liveCodingWindowNoop;
    w.notificationWindow ??= notificationWindowNoop;

    // — Feature NOOPs (degrade on iOS) —
    w.permissions ??= permissionsNoop;
    w.accessibility ??= accessibilityNoop;
    w.playwright ??= playwrightNoop;
    w.copilot ??= copilotNoop;
    w.claudeSubscription ??= claudeSubscriptionNoop;
    w.mcpOAuth ??= mcpOAuthNoop;
    w.whisper ??= whisperShim;
    w.webSearch ??= webSearchNoop;
    w.webFetch ??= webFetchNoop;
    w.snapshot ??= snapshotNoop;
    w.pluginCommands ??= pluginCommandsNoop;
    w.pluginTheme ??= pluginThemeNoop;
    w.pluginStatusBar ??= pluginStatusBarNoop;
    w.pluginInputBox ??= pluginInputBoxNoop;
    w.pluginQuickPick ??= pluginQuickPickNoop;
    w.pluginConfirmDialog ??= pluginConfirmDialogNoop;
    w.pluginNotification ??= pluginNotificationNoop;
    w.toolApprovalDialog ??= toolApprovalDialogNoop;
    w.appshots ??= appshotsNoop;
    w.almaNotifications ??= almaNotificationsShim;

    // — Standalone helpers from preload —
    w.selectDirectory ??= () => Promise.resolve(null);
    w.getPathForFile ??= (_file: File) => '';

    // — iOS-only config surface used by the phone Settings / pairing screens —
    w.almaIOSConfig ??= {
        getApiBaseURL: () => getRemoteApiBaseURL(),
        setApiBaseURL: (url: string | null) => setRemoteApiBaseURL(url),
        getBackendMode: () => getBackendMode(),
        setBackendMode: (mode: 'local' | 'remote') => setBackendMode(mode),
        isPairingLink: (link: string) => parsePairingLink(link) !== null,
        applyPairingLink: (link: string) => applyPairingLink(link),
        getPairingInfo: () => getPairingInfo(),
        forgetPairing: () => forgetPairing(),
    };

    // — iOS-only platform helpers (camera, haptics, push) —
    w.almaCamera ??= cameraShim;
    w.almaHaptics ??= hapticsShim;
    w.almaPush ??= { register: registerPushNotifications };
}
