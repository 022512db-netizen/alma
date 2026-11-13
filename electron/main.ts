// Keep this first: it re-points userData in dev before any module captures it.
import './devUserDataOverride';
import { menuTriggerToScreen, menuSizeToScreen, menuHorizontalPosition } from './moreMenuGeometry';
import {
    app,
    BrowserWindow,
    ipcMain,
    globalShortcut,
    screen,
    shell,
    dialog,
    systemPreferences,
    session,
    clipboard,
    nativeImage,
    desktopCapturer,
    Tray,
    Menu,
    MenuItemConstructorOptions,
    nativeTheme,
    powerMonitor,
    safeStorage,
} from 'electron';
import { planWidenBounds, sameRect } from './window-auto-widen';
import fs from 'fs';
import os from 'os';
import path from 'node:path';
import { execFile, execSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import { promisify } from 'node:util';
import fixPath from 'fix-path';
import { APIServer } from './server';
import { getRecentDigest } from './services/activityContext';
import {
    getAccessibilityStatus,
    openAccessibilitySettings,
    triggerSystemPrompt,
    pipeStatusToWindow,
    watchAccessibilityStatus,
} from './services/accessibilityPermission';
import {
    getPlatformPermissions,
    openPermissionSettings,
    requestScreenRecording,
    pipePermissionsToWindow,
    watchPlatformPermissions,
    type PermissionKey,
} from './services/platformPermissions';
import { findSystemSettingsWindow } from './services/settingsWindowLocator';
import { bundleHasCustomIcon, getOwnBundlePath, setBundleIcon } from './services/bundleIcon';
import { syncLinuxDesktopIcon } from './services/linuxDesktopIcon';
import { openRemoteHandoffWindow } from './remoteHandoffWindow';
import { RemoteHostStore } from './remoteHandoffHosts';
import {
    CLIENT_ONLY_FLAG,
    clientOnlyRequested,
    decideLaunchTarget,
    languageFromSettingsJson,
    remoteLaunchCopy,
    remoteLaunchFromSettingsJson,
    withTimeout,
    type RemoteLaunchSettings,
} from './remoteLaunch';
import { patchRemoteLaunchDirect, readSettingsJsonDirect, settingsDbPath } from './remoteLaunchStore';
import { parseRemoteHandoffPairing } from '../src/lib/remoteHandoff';
import {
    configureHerdrRemote,
    herdrRemoteConnect,
    herdrRemoteForget,
    herdrRemoteReconnect,
    herdrRemoteStatus,
    herdrRemoteToken,
    herdrRemoteWake,
    makeHostTunnel,
} from './herdr-remote';
import { getFrontAppContext, traverseApp, warmProbeBinary, type FrontAppContext, type TraversalResult } from './services/focusedWindowProbe';
import { installLifecycleLog, noteQuitReason } from './lifecycleLog';
import { initializeAutoUpdater, checkForUpdatesManually, getAppInfo, getUpdateInfo, downloadUpdate, quitAndInstall } from './auto-updater';
import { initSentry, captureDiagnosticWarning, captureError, captureWarning } from './observability';
import { installPlaywrightBrowsersIfNeeded, getInstallStatus, onInstallStatusChange, type PlaywrightInstallStatus } from './playwright-installer';
import { databaseService } from './database-sqlite';
import { initContextLimits } from './contextLimits';
import { attachWin98Trail } from './win98-trail';
import { copilotService } from './copilot-service';
import { claudeSubscriptionService } from './claude-subscription-service';
import { mcpOAuthManager, setOAuthServerPort } from './mcp-oauth-service';
import { whisperService } from './whisper-service';
import { acpSessionManager } from './acp-session-manager';
import { applyProxyToSession, TOOL_BROWSER_PARTITION } from './network';
import { clearBrowserEnvironment, onBrowserGuestCreated } from './browser-environments';
import { pluginHooks } from './plugins/hooks';
import { getSnapshotService, type SnapshotMeta, type Snapshot, type SnapshotDiff, type RollbackResult } from './snapshotService';
import { posixCliWrapperContent } from './cli-wrapper';
import { initNotificationsManager } from './notifications-manager';
import { setMainWindow, setSettingsOpener } from './main-window-ref';
import { setHerdrBadge, showHerdrAlert, type HerdrDesktopAlert } from './herdr/desktop-alerts';
import { appshotService, registerAppshotIpc, type AppshotState } from './services/appshotService';
import { registerWindowCaptureIpc } from './services/windowCaptureService';
import { registerSimulatorWindowIpc } from './simulator-window';
import { prewarmShutterSound } from './services/appshotSound';
import { startHeapWatcher } from './services/heapWatcher';
import { armWindowRepaintGuard } from './services/windowRepaintGuard';
import {
    EventLoopLagDetector,
    getResponsivenessDiagnosticTags,
    getResponsivenessDiagnosticSnapshot,
    shouldReportMissingHeartbeat,
    shouldReportRendererLag,
} from './services/responsivenessDiagnostics';
import type { AppshotHotkey } from './tools/computerUseManager';
import { iabManager } from './tools/iabManager';
import { listImportableProfiles, importProfile, type ImportProfileOptions } from './tools/chromeProfileImporter';
import { registerHaptics } from './haptics';
import { shouldHideWindowControls } from './linuxWindowChrome';
import { enableTrafficLightOverlay, isMouseOverTrafficLights, setTrafficLightFrames, showTilingMenu, trafficLightFrames } from './macosWindowNative';

// ESM compatibility shim for __dirname
const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const execFileAsync = promisify(execFile);

// Enable remote debugging for Electron MCP (development only)
if (process.env.ELECTRON_RENDERER_URL) {
    const pickFreePort = (start: number, max = 50): number => {
        const isWin = process.platform === 'win32';
        for (let p = start; p <= start + max; p++) {
            try {
                const cmd = isWin ? `netstat -ano -p tcp | findstr LISTENING | findstr :${p}` : `lsof -nPi :${p} -sTCP:LISTEN -t`;
                const out = execSync(cmd, { stdio: ['ignore', 'pipe', 'ignore'] })
                    .toString()
                    .trim();
                if (!out) return p;
            } catch {
                return p;
            }
        }
        return start;
    };
    // ALMA_DEBUG_PORT pins the port, so a second dev instance can stay clear of 9222.
    const debugPort = Number(process.env.ALMA_DEBUG_PORT) || pickFreePort(9222);
    app.commandLine.appendSwitch('remote-debugging-port', String(debugPort));
    if (debugPort !== 9222 && !process.env.ALMA_DEBUG_PORT) {
        console.log(`[Startup] Remote debugging port 9222 in use, falling back to ${debugPort}`);
    }
}

// The main process cannot be given more than 4 GB of V8 heap. Electron builds
// V8 with pointer compression, whose 4 GB cage is a hard ceiling: measured on
// Electron 38, --max-old-space-size=8192 leaves heap_size_limit at 4096 MB even
// when passed on the launch command line (2048 does lower it, so the flag is
// read). An earlier block here appended that switch at runtime and logged that
// the ceiling had been raised; it never was. Crossing 4 GB is a fatal abort(),
// so the only defence is keeping main from growing — see fileWatcher.ts.

// Startup timing helper
const startupTime = Date.now();
function logStartup(msg: string) {
    const elapsed = Date.now() - startupTime;
    console.log(`[Startup +${elapsed}ms] ${msg}`);
}

// Start the heap watcher first thing — we want growth logs covering the
// entire app lifetime, including Sentry init, IPC setup, and BrowserWindow
// boot. The aggressive diagnostics (250ms ticks, snapshot at 500MB) are
// DEV-ONLY: writing a heap snapshot is stop-the-world for seconds-to-minutes
// right when the process is under memory pressure, and 500MB is a level a
// healthy session crosses under parallel generations — in packaged builds
// that read as "app froze, then died" (the Windows parallel-task reports).
// Set ALMA_HEAP_DIAG=1 to re-arm full diagnostics in a packaged build.
const heapDiagnostics = !app.isPackaged || process.env.ALMA_HEAP_DIAG === '1';
// Packaged builds report which process crossed 1.5GB (once per process per
// session) so memory complaints arrive with data attached, and keep a rotated
// userData/memory.log users can send — stderr goes nowhere when packaged.
const heapReporting = {
    logToFile: app.isPackaged,
    highMemoryThresholdBytes: 1.5 * 1024 * 1024 * 1024,
    onHighMemory: (report: { processType: string; pid: number; bytes: number; snapshot: string }) => {
        captureWarning(`high-memory: ${report.processType} at ${Math.round(report.bytes / 1024 / 1024)}MB`, {
            processType: report.processType,
            pid: report.pid,
            bytes: report.bytes,
            metrics: report.snapshot,
        });
    },
    // The report that names the leak: 30s of allocation sampling, first at
    // 1GB (before the wave crests), re-armed every +500MB, max 3 per process.
    onAllocProfile: (report: { processType: string; bytes: number; profile: string }) => {
        captureWarning(`high-memory-alloc-profile: ${report.processType} at ${Math.round(report.bytes / 1024 / 1024)}MB`, {
            processType: report.processType,
            bytes: report.bytes,
            profile: report.profile,
        });
    },
    // Retained-object evidence for the endgame: one local heap snapshot when
    // main's V8 heap crosses 2.8GB (it dies at 4GB). Never uploaded — the
    // Sentry event just records that the file exists so we can ask for it.
    emergencySnapshotBytes: 2.8 * 1024 * 1024 * 1024,
    onEmergencySnapshot: (report: { bytes: number; path: string }) => {
        captureWarning(`heap-snapshot-written: main at ${Math.round(report.bytes / 1024 / 1024)}MB`, {
            bytes: report.bytes,
            snapshotPath: report.path,
        });
    },
};
startHeapWatcher(
    heapDiagnostics
        ? {
              // 250ms produced four multi-process metric dumps per second and
              // materially distorted large-profile development runs. Two
              // seconds still catches growth waves without becoming one.
              pollMs: 2_000,
              snapshotThresholdBytes: 500 * 1024 * 1024,
              maxSnapshots: 1,
              snapshotCooldownMs: 30 * 60 * 1000,
              ...heapReporting,
          }
        : { pollMs: 30_000, autoSnapshot: false, ...heapReporting }
);
logStartup(`Heap watcher armed (diagnostics=${heapDiagnostics})`);

// Initialize Sentry as early as possible
initSentry();
logStartup('Post-Sentry initialization');

function currentProcessMetrics() {
    return app.getAppMetrics().map(metric => ({
        type: metric.type,
        pid: metric.pid,
        cpu: Math.round(metric.cpu.percentCPUUsage),
        workingSetKb: metric.memory.workingSetSize,
    }));
}

function currentMainWindowState(): { windowVisible: boolean; windowFocused: boolean; windowMinimized: boolean } {
    const current = win;
    if (!current || current.isDestroyed()) {
        return { windowVisible: false, windowFocused: false, windowMinimized: false };
    }
    try {
        return {
            windowVisible: current.isVisible(),
            windowFocused: current.isFocused(),
            windowMinimized: current.isMinimized(),
        };
    } catch {
        return { windowVisible: false, windowFocused: false, windowMinimized: false };
    }
}

/**
 * Proactive, privacy-safe freeze report. The diagnostic timeline deliberately
 * contains only operation names, durations, status codes, and byte counts —
 * never chat text, request bodies, URLs, selectors, file names, or paths.
 */
function reportResponsivenessProblem(kind: string, evidence: Record<string, unknown>): void {
    const windowState = currentMainWindowState();
    const operations = getResponsivenessDiagnosticSnapshot();
    const payload = {
        ...windowState,
        ...evidence,
        processes: currentProcessMetrics(),
        operations,
    };
    captureDiagnosticWarning(`responsiveness:${kind}`, payload, {
        diagnostic_kind: kind,
        window_visible: String(payload.windowVisible),
        window_focused: String(payload.windowFocused),
        window_minimized: String(payload.windowMinimized),
        ...getResponsivenessDiagnosticTags(operations),
    });
    const logPath = path.join(app.getPath('userData'), 'responsiveness.log');
    const line = `${new Date().toISOString()} ${kind} ${JSON.stringify(payload)}\n`;
    // Local fallback is capped rather than rotated/deleted: diagnostics must
    // never become their own disk-growth incident, and existing evidence is
    // not destroyed behind the user's back.
    void fs.promises
        .stat(logPath)
        .then(stat => (stat.size + Buffer.byteLength(line) <= 2 * 1024 * 1024 ? fs.promises.appendFile(logPath, line) : undefined))
        .catch(error => (error && typeof error === 'object' && 'code' in error && error.code === 'ENOENT' ? fs.promises.appendFile(logPath, line) : undefined))
        .catch(() => {});
}

// A main-process synchronous stall cannot report while it is blocked, but the
// first timer turn after recovery measures the missing time and uploads the
// recent/active operation timeline. This catches long freezes below an OS-level
// crash and identifies whether a tool or local API operation was in flight.
let lastMainLoopTickAt = Date.now();
let lastMainLoopStallAt = 0;
let powerSuspended = false;
let lastPowerResumeAt = 0;
void app.whenReady().then(() => {
    // Windows toasts (update-installing, Rearview milestones) are dropped unless
    // the process carries the same AppUserModelID the NSIS Start-menu shortcut
    // was given — electron-builder's appId.
    if (process.platform === 'win32') app.setAppUserModelId('com.yetone.alma');
    powerMonitor.on('suspend', () => {
        powerSuspended = true;
    });
    powerMonitor.on('resume', () => {
        powerSuspended = false;
        lastPowerResumeAt = Date.now();
        herdrRemoteWake();
    });
});
{
    const detector = new EventLoopLagDetector(1_000, 2_000, 60_000);
    const timer = setInterval(() => {
        lastMainLoopTickAt = Date.now();
        const lagMs = detector.observe(performance.now());
        if (lagMs !== null && !powerSuspended && Date.now() - lastPowerResumeAt >= 5_000) {
            lastMainLoopStallAt = lastMainLoopTickAt;
            reportResponsivenessProblem('main-event-loop-stall', { lagMs });
        }
    }, 1_000);
    timer.unref();
}

// Fix PATH for GUI apps on macOS - deferred to not block startup
// (can take 9+ seconds with slow shell configs like nvm/rbenv)
let pathFixed = false;
function ensurePathFixed() {
    if (pathFixed) return;
    pathFixed = true;
    const pathBefore = process.env.PATH || '';
    const pathFixStart = Date.now();
    fixPath();
    const pathAfter = process.env.PATH || '';
    const elapsed = Date.now() - pathFixStart;
    if (pathBefore === pathAfter) {
        console.warn(`[Startup] fixPath() did NOT change PATH (${elapsed}ms). This may cause 'command not found' errors.`);
        console.warn(`[Startup] Current PATH: ${pathAfter}`);
    } else {
        console.log(`[Startup] PATH fixed in ${elapsed}ms`);
        // Log new entries for diagnostic purposes
        const newEntries = pathAfter.split(path.delimiter).filter(p => !pathBefore.split(path.delimiter).includes(p));
        if (newEntries.length > 0) {
            console.log(`[Startup] New PATH entries: ${newEntries.join(', ')}`);
        }
    }
}

// `alma://` deep links — the OS hands them to us as `open-url` (macOS) or as
// an argv entry of a second instance (Windows/Linux, and macOS when launched
// from a shell). The renderer routes them (`DeepLinkHost` in App.tsx); until
// it has said it is listening, the newest link waits here.
const DEEP_LINK_SCHEME = 'alma';
let pendingDeepLink: string | null = null;
let deepLinkListenerReady = false;

function deepLinkIn(argv: string[]): string | null {
    return argv.find(a => a.toLowerCase().startsWith(`${DEEP_LINK_SCHEME}://`)) ?? null;
}

function deliverDeepLink(url: string): void {
    if (deepLinkListenerReady && win && !win.isDestroyed()) {
        pendingDeepLink = null;
        win.webContents.send('deep-link', url);
    } else {
        pendingDeepLink = url;
    }
    // A hidden dev instance (ALMA_START_HIDDEN=1) stays hidden even for this.
    if (win && !win.isDestroyed() && (app.isPackaged || process.env.ALMA_START_HIDDEN !== '1')) {
        if (win.isMinimized()) win.restore();
        win.show();
        win.focus();
    }
}

if (app.isPackaged) {
    app.setAsDefaultProtocolClient(DEEP_LINK_SCHEME);
}
app.on('open-url', (event, url) => {
    event.preventDefault();
    deliverDeepLink(url);
});
ipcMain.handle('deep-link-pending', () => {
    deepLinkListenerReady = true;
    const url = pendingDeepLink;
    pendingDeepLink = null;
    return url;
});

// Single instance lock - prevent multiple instances of the app
const gotTheLock = app.requestSingleInstanceLock();

if (!gotTheLock) {
    // Another instance is already running, quit this one
    app.quit();
} else {
    installLifecycleLog();
    pendingDeepLink = deepLinkIn(process.argv);
    app.on('second-instance', (_event, argv) => {
        // When a second instance is launched, focus the existing window —
        // and take the deep link it was launched with, if any.
        const url = deepLinkIn(argv);
        if (url) {
            deliverDeepLink(url);
            return;
        }
        if (win && !win.isDestroyed()) {
            if (win.isMinimized()) {
                win.restore();
            }
            win.show();
            win.focus();
            return;
        }
        // No local window (a host window instead, or nothing): same as a Dock click.
        const hostWindow = [...remoteHostWindows.values()].find(w => !w.isDestroyed());
        if (hostWindow) focusWindow(hostWindow);
        else if (apiServerReady || clientOnlyMode) void openLaunchTarget();
    });
}

logStartup('Waiting for app.whenReady()...');

// Use createRequire for CommonJS modules that need require()
const _require = createRequire(import.meta.url);

type LiquidGlassInstance = (typeof import('electron-liquid-glass'))['default'];
let cachedLiquidGlass: LiquidGlassInstance | null | undefined;

function getLiquidGlass(): LiquidGlassInstance | null {
    if (process.platform !== 'darwin') {
        return null;
    }

    if (cachedLiquidGlass !== undefined) {
        return cachedLiquidGlass;
    }

    try {
        const moduleExports = _require('electron-liquid-glass') as { default: LiquidGlassInstance } | LiquidGlassInstance;
        cachedLiquidGlass = 'default' in moduleExports ? moduleExports.default : moduleExports;
        return cachedLiquidGlass;
    } catch (error) {
        console.warn('electron-liquid-glass is unavailable. Falling back to a standard window.', error);
        cachedLiquidGlass = null;
        return null;
    }
}

function applyLiquidGlassEffect(targetWindow: BrowserWindow) {
    // Retro-Windows themes paint their own window chrome on a borderless
    // transparent rectangle. The native Liquid Glass layer (cornerRadius 26)
    // would fill the wedge outside the theme's painted corner arc with glass
    // material — on screen that reads as a square/bitten corner no CSS can
    // fix, because the material sits BEHIND the page's transparency.
    if (isWin98ConfiguredAnywhere()) {
        return;
    }
    const glass = getLiquidGlass();
    if (!glass) {
        return;
    }

    try {
        const supported = typeof glass.isGlassSupported === 'function' ? glass.isGlassSupported() : true;
        if (!supported) {
            console.warn('Liquid glass is not supported on this system. Skipping effect.');
            return;
        }

        console.log('Applying liquid glass effect');
        glass.addView(targetWindow.getNativeWindowHandle(), {
            cornerRadius: 26,
        });
        console.log('Liquid glass added');
    } catch (error) {
        console.warn('Failed to apply liquid glass. Continuing without it.', error);
    }
}

// The built directory structure for electron-vite
//
// ├─┬ out
// │ ├─┬ main
// │ │ └── index.js
// │ ├─┬ preload
// │ │ └── index.js
// │ └─┬ renderer
// │   └── index.html
process.env.APP_ROOT = app.isPackaged ? path.join(__dirname, '../..') : path.join(__dirname, '..');

export const VITE_DEV_SERVER_URL = process.env.ELECTRON_RENDERER_URL;
export const RENDERER_DIST = path.join(process.env.APP_ROOT, app.isPackaged ? 'out/renderer' : '../out/renderer');

process.env.VITE_PUBLIC = VITE_DEV_SERVER_URL ? path.join(process.env.APP_ROOT, app.isPackaged ? '' : '..', 'public') : RENDERER_DIST;

const APP_ICON_FILES: Partial<Record<NodeJS.Platform, string[]>> = {
    darwin: ['.png', '.icns'],
    win32: ['.ico', '.png'],
};

// Track current icon name for runtime changes
let currentAppIconName = 'alma';

function getAppIconPath(targetPlatform: NodeJS.Platform = process.platform, iconName?: string): string {
    const name = iconName ?? currentAppIconName;
    const extensions = APP_ICON_FILES[targetPlatform] ?? ['.png'];
    const iconDirs = new Set<string>();

    if (app.isPackaged) {
        // In packaged app, icons are in resources/AppIcons
        iconDirs.add(path.join(process.resourcesPath, 'AppIcons'));
    } else {
        // In development, icons are in public/AppIcons
        iconDirs.add(path.join(__dirname, '../../public/AppIcons'));
    }

    if (process.env.VITE_PUBLIC) {
        iconDirs.add(path.join(process.env.VITE_PUBLIC, 'AppIcons'));
    }

    const candidates = Array.from(iconDirs)
        .flatMap(dir => extensions.map(ext => path.join(dir, `${name}${ext}`)))
        .concat(Array.from(iconDirs).map(dir => path.join(dir, `${name}.png`)));

    for (const candidate of candidates) {
        if (fs.existsSync(candidate)) {
            return candidate;
        }
    }

    return app.isPackaged ? path.join(process.resourcesPath, 'AppIcons', `${name}.png`) : path.join(__dirname, `../../public/AppIcons/${name}.png`);
}

function getTrayIconPath(): string {
    // macOS menu-bar icons should be template images so the system can tint
    // them correctly for light, dark, inactive, and highlighted appearances.
    // Other platforms keep the existing two-tone portrait asset.
    const fileName = process.platform === 'darwin' ? 'almaTrayTemplate.png' : 'almaTray.png';
    const iconDir = app.isPackaged ? path.join(process.resourcesPath, 'AppIcons') : path.join(__dirname, '../../public/AppIcons');
    return path.join(iconDir, fileName);
}

function loadTrayIcon() {
    const trayIconPath = getTrayIconPath();
    const trayIcon = nativeImage.createFromPath(trayIconPath);

    if (!trayIcon.isEmpty()) {
        if (process.platform === 'darwin') trayIcon.setTemplateImage(true);
        return trayIcon;
    }

    // Keep startup resilient for development checkouts or incomplete packages.
    console.error('[Tray] Failed to load dedicated tray icon from:', trayIconPath);
    const fallbackIcon = nativeImage.createFromPath(getAppIconPath());
    const fallbackSize = 20;
    return fallbackIcon.isEmpty() ? fallbackIcon : fallbackIcon.resize({ width: fallbackSize, height: fallbackSize });
}

let win: BrowserWindow | null;
let mainWebContentsId: number | null = null;
const rendererHeartbeats = new Map<number, { lastSeenAt: number; lastLagReportAt: number; visible: boolean }>();

ipcMain.on('diagnostics:renderer-heartbeat', (event, payload: { lagMs?: unknown; visible?: unknown; focused?: unknown } | undefined) => {
    const now = Date.now();
    const senderId = event.sender.id;
    // Every Alma window uses this preload. Ignore secondary windows before
    // touching state so closing/reopening them cannot leak heartbeat entries.
    if (senderId !== mainWebContentsId) return;
    const lagMs = typeof payload?.lagMs === 'number' && Number.isFinite(payload.lagMs) ? Math.max(0, Math.round(payload.lagMs)) : 0;
    const visible = payload?.visible === true;
    const focused = payload?.focused === true;
    const previous = rendererHeartbeats.get(senderId);
    const state = {
        lastSeenAt: now,
        lastLagReportAt: previous?.lastLagReportAt ?? 0,
        visible,
    };
    rendererHeartbeats.set(senderId, state);

    // Report a renderer event-loop block as soon as it recovers, even when it
    // was too short for Electron's BrowserWindow "unresponsive" event.
    const mainAlsoStalled = powerSuspended || now - lastPowerResumeAt < 5_000 || now - lastMainLoopStallAt < 5_000 || now - lastMainLoopTickAt >= 2_500;
    if (
        shouldReportRendererLag({
            senderId,
            mainWebContentsId,
            lagMs,
            visible,
            focused,
            mainAlsoStalled,
            nowMs: now,
            lastReportedAt: state.lastLagReportAt,
        })
    ) {
        state.lastLagReportAt = now;
        reportResponsivenessProblem('renderer-event-loop-stall', { lagMs, windowVisible: visible, windowFocused: focused });
    }
});
let settingsWin: BrowserWindow | null = null;
let quickChatWin: BrowserWindow | null = null;
let galleryWin: BrowserWindow | null = null;
let minesweeperWin: BrowserWindow | null = null;
let minesweeperHelpWin: BrowserWindow | null = null;
let minesweeperScoresWin: BrowserWindow | null = null;
let minesweeperRecordWin: BrowserWindow | null = null;
let lightboxWin: BrowserWindow | null = null;
let liveCodingWin: BrowserWindow | null = null;
let shareWin: BrowserWindow | null = null;
let moreMenuWin: BrowserWindow | null = null;
let moreMenuTriggerScreenRect: Electron.Rectangle | null = null;
let permissionOverlayWin: BrowserWindow | null = null;
let permissionOverlayTracker: NodeJS.Timeout | null = null;
let permissionOverlayDisposers: Array<() => void> = [];
let permissionOverlayLaunchAnim: { stop: () => void } | null = null;
let permissionOverlayLaunchActive = false;
let pendingShareData: { messages: unknown[]; title?: string; threadId?: string } | null = null;
let tray: Tray | null = null;
// The 10s label-refresh timer started by createTray(); cleared when the icon
// is removed so re-enabling the icon does not stack a second timer.
let trayRefreshTimer: NodeJS.Timeout | null = null;

function destroyTray() {
    if (trayRefreshTimer) {
        clearInterval(trayRefreshTimer);
        trayRefreshTimer = null;
    }
    if (tray) {
        if (!tray.isDestroyed()) tray.destroy();
        tray = null;
    }
}

// `general.hideTrayIcon` as persisted in the settings row — read before the
// renderer is up so startup can skip the icon entirely. On macOS a hidden
// menu bar icon plus a hidden Dock icon would leave no way back to the
// window, so the pair is refused here as well as in the settings UI.
function readTrayIconHiddenSetting(): boolean {
    try {
        const savedSettings = databaseService.getSettings();
        if (!savedSettings?.settingsData) return false;
        const general = JSON.parse(savedSettings.settingsData)?.general;
        if (!general?.hideTrayIcon) return false;
        if (process.platform === 'darwin' && general.hideDockIcon) return false;
        return true;
    } catch (error) {
        console.error('Failed to read hideTrayIcon setting:', error);
        return false;
    }
}
const promptAppRunnerWindows: Map<string, BrowserWindow> = new Map();
const pendingPromptApps: Map<number, unknown> = new Map(); // webContentsId -> promptApp
let apiServer: APIServer;
let currentQuickChatShortcut: string | null = null;
let pendingSettingsTab: string | null = null;
// Map of promptAppId -> registered shortcut for prompt app global shortcuts
const promptAppShortcuts: Map<string, string> = new Map();

// Window state management
interface WindowState {
    width: number;
    height: number;
    x?: number;
    y?: number;
    isMaximized?: boolean;
}

const WINDOW_STATE_FILE = 'window-state.json';

function getWindowStatePath(): string {
    return path.join(app.getPath('userData'), WINDOW_STATE_FILE);
}

function loadWindowState(): WindowState | null {
    try {
        const statePath = getWindowStatePath();
        if (fs.existsSync(statePath)) {
            const data = fs.readFileSync(statePath, 'utf-8');
            return JSON.parse(data) as WindowState;
        }
    } catch (error) {
        console.error('Failed to load window state:', error);
    }
    return null;
}

function saveWindowState(window: BrowserWindow): void {
    try {
        const bounds = window.getBounds();
        const state: WindowState = {
            width: bounds.width,
            height: bounds.height,
            x: bounds.x,
            y: bounds.y,
            isMaximized: window.isMaximized(),
        };
        fs.writeFileSync(getWindowStatePath(), JSON.stringify(state, null, 2));
    } catch (error) {
        console.error('Failed to save window state:', error);
    }
}

// Quick Chat window state management
const QUICK_CHAT_WINDOW_STATE_FILE = 'quick-chat-window-state.json';

function getQuickChatWindowStatePath(): string {
    return path.join(app.getPath('userData'), QUICK_CHAT_WINDOW_STATE_FILE);
}

interface QuickChatWindowState {
    width: number;
    height: number;
}

function loadQuickChatWindowState(): QuickChatWindowState | null {
    try {
        const statePath = getQuickChatWindowStatePath();
        if (fs.existsSync(statePath)) {
            const data = fs.readFileSync(statePath, 'utf-8');
            return JSON.parse(data) as QuickChatWindowState;
        }
    } catch (error) {
        console.error('Failed to load quick chat window state:', error);
    }
    return null;
}

function saveQuickChatWindowState(window: BrowserWindow): void {
    try {
        const bounds = window.getBounds();
        const state: QuickChatWindowState = {
            width: bounds.width,
            height: bounds.height,
        };
        fs.writeFileSync(getQuickChatWindowStatePath(), JSON.stringify(state, null, 2));
    } catch (error) {
        console.error('Failed to save quick chat window state:', error);
    }
}

// A hidden dev instance (ALMA_START_HIDDEN=1) never puts a window on screen.
function devStartHidden(): boolean {
    return !app.isPackaged && process.env.ALMA_START_HIDDEN === '1';
}

// The main window shows a way back to Settings while it is open, because the
// separate Settings window easily ends up behind the main one.
function notifySettingsWindowOpen(open: boolean): void {
    if (win && !win.isDestroyed()) win.webContents.send('settings-window-open-changed', open);
}

async function openSettingsWindow(initialTab?: string): Promise<string> {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();
    // Load what previous runs learned about real context windows, so a model
    // that already hit its ceiling does not have to hit it again after a restart.
    initContextLimits(app.getPath('userData'));

    // Track the latest requested tab regardless of whether the window is
    // already up — the renderer's StrictMode double-fires its initial-tab
    // effect, and HMR can cause remounts; both rely on this surviving past
    // the first read.
    if (initialTab) pendingSettingsTab = initialTab;

    if (settingsWin && !settingsWin.isDestroyed()) {
        // Restore if minimized, then show and focus
        if (settingsWin.isMinimized()) {
            settingsWin.restore();
        }
        if (!devStartHidden()) {
            settingsWin.show();
            settingsWin.focus();
        }
        if (initialTab) {
            settingsWin.webContents.send('settings-change-tab', initialTab);
        }
        return 'focused';
    }

    const settingsWidth = 980;
    const settingsHeight = 740;
    let x: number | undefined;
    let y: number | undefined;

    if (win && !win.isDestroyed()) {
        const winBounds = win.getBounds();
        const display = screen.getDisplayMatching(winBounds);
        x = Math.round(display.bounds.x + (display.bounds.width - settingsWidth) / 2);
        y = Math.round(display.bounds.y + (display.bounds.height - settingsHeight) / 2);
    }

    const isMacSettings = process.platform === 'darwin';

    // Loose check, same as the main window: borderless whenever win98 is
    // configured anywhere so mode switches flip the corner shape via CSS
    // with no rebuild. Native traffic lights don't exist on borderless
    // windows — SettingsWindow renders the DOM ones (WindowControls) then.
    settingsWinSquareCorners = isWin98ConfiguredAnywhere();
    settingsWin = new BrowserWindow({
        width: settingsWidth,
        height: settingsHeight,
        x,
        y,
        minWidth: 600,
        minHeight: 640,
        title: 'Settings',
        show: false, // Don't show immediately to prevent white flash in dark mode
        transparent: isMacSettings,
        backgroundColor: isMacSettings ? undefined : '#1a1a2e',
        modal: false,
        resizable: true,
        autoHideMenuBar: true,
        // `hidden` without `titleBarOverlay` leaves Windows/Linux with no
        // caption buttons at all, so the renderer draws Alma's own controls on
        // every desktop platform (WindowControls / the win98 strip).
        titleBarStyle: isMacSettings ? 'hiddenInset' : 'hidden',
        trafficLightPosition: isMacSettings ? { x: 20, y: 20 } : undefined,
        roundedCorners: !settingsWinSquareCorners, // win98 theme: sharp rectangular window
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    settingsWin.once('ready-to-show', () => {
        if (settingsWin && !settingsWin.isDestroyed()) {
            // The settings UI always draws its own window controls (DOM ones, or
            // the win98 theme's). Hide the native traffic lights HERE, at
            // creation, so there is never a frame where both sets are on screen —
            // users reported two overlapping rows of buttons in the corner.
            // Doing it in the renderer alone is too late and is lost whenever the
            // window is recreated (theme switches rebuild it).
            if (process.platform === 'darwin') {
                try {
                    settingsWin.setWindowButtonVisibility(false);
                } catch {
                    // Not supported for this window style — the DOM controls stand alone.
                }
            }
            if (!devStartHidden()) settingsWin.show();
        }
    });

    // Window-level focus events, same as the main window: the win98 theme's
    // inactive-title-bar state must track BrowserWindow focus, not DOM focus.
    settingsWin.on('focus', () => {
        if (settingsWin && !settingsWin.isDestroyed()) {
            settingsWin.webContents.send('window-focus-changed', true);
        }
    });
    settingsWin.on('blur', () => {
        if (settingsWin && !settingsWin.isDestroyed()) {
            settingsWin.webContents.send('window-focus-changed', false);
        }
    });

    if (VITE_DEV_SERVER_URL) {
        settingsWin.loadURL(VITE_DEV_SERVER_URL + '/settings.html');
    } else {
        settingsWin.loadFile(path.join(RENDERER_DIST, 'settings.html'));
    }

    settingsWin.webContents.once('did-finish-load', () => {
        if (settingsWin && !settingsWin.isDestroyed()) {
            applyLiquidGlassEffect(settingsWin);
        }
    });

    settingsWin.on('closed', () => {
        settingsWin = null;
        pendingSettingsTab = null;
        notifySettingsWindowOpen(false);
    });
    notifySettingsWindowOpen(true);

    // Setup context menu for text selection
    setupContextMenu(settingsWin);

    return 'opened';
}

async function openShareWindow(data: { messages: unknown[]; title?: string; threadId?: string }): Promise<string> {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    if (shareWin && !shareWin.isDestroyed()) {
        // Update the data and focus the window
        shareWin.webContents.send('share-data', data);
        if (shareWin.isMinimized()) {
            shareWin.restore();
        }
        shareWin.show();
        shareWin.focus();
        return 'focused';
    }

    pendingShareData = data;

    const shareWidth = 900;
    const shareHeight = 700;
    let x: number | undefined;
    let y: number | undefined;

    if (win && !win.isDestroyed()) {
        const winBounds = win.getBounds();
        const display = screen.getDisplayMatching(winBounds);
        x = Math.round(display.bounds.x + (display.bounds.width - shareWidth) / 2);
        y = Math.round(display.bounds.y + (display.bounds.height - shareHeight) / 2);
    }

    const isMacShare = process.platform === 'darwin';

    shareWin = new BrowserWindow({
        width: shareWidth,
        height: shareHeight,
        x,
        y,
        minWidth: 600,
        minHeight: 500,
        title: 'Share Conversation',
        show: false,
        transparent: isMacShare,
        backgroundColor: isMacShare ? undefined : '#1a1a2e',
        modal: false,
        resizable: true,
        autoHideMenuBar: true,
        titleBarStyle: isMacShare ? 'hiddenInset' : 'hidden',
        trafficLightPosition: isMacShare ? { x: 20, y: 18 } : undefined,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    shareWin.once('ready-to-show', () => {
        if (shareWin && !shareWin.isDestroyed()) {
            shareWin.show();
        }
    });

    if (VITE_DEV_SERVER_URL) {
        shareWin.loadURL(VITE_DEV_SERVER_URL + '/share.html');
    } else {
        shareWin.loadFile(path.join(RENDERER_DIST, 'share.html'));
    }

    shareWin.webContents.once('did-finish-load', () => {
        if (shareWin && !shareWin.isDestroyed()) {
            applyLiquidGlassEffect(shareWin);
        }
    });

    shareWin.on('closed', () => {
        shareWin = null;
        pendingShareData = null;
    });

    setupContextMenu(shareWin);

    return 'opened';
}

// Setup context menu for text selection (copy, cut, paste, etc.)
function setupContextMenu(targetWindow: BrowserWindow) {
    targetWindow.webContents.on('context-menu', (_, params) => {
        const menuTemplate: MenuItemConstructorOptions[] = [];
        const { editFlags, selectionText, isEditable, linkURL } = params;

        // Add link-related options if there's a link
        if (linkURL) {
            menuTemplate.push(
                {
                    label: 'Open Link',
                    click: () => shell.openExternal(linkURL),
                },
                {
                    label: 'Copy Link',
                    click: () => clipboard.writeText(linkURL),
                },
                { type: 'separator' }
            );
        }

        // Add selection-related options if there's selected text
        if (selectionText) {
            menuTemplate.push({
                label: 'Copy',
                accelerator: 'CmdOrCtrl+C',
                enabled: editFlags.canCopy,
                click: () => targetWindow.webContents.copy(),
            });
        }

        // Add edit-related options for editable fields
        if (isEditable) {
            if (selectionText) {
                menuTemplate.push({
                    label: 'Cut',
                    accelerator: 'CmdOrCtrl+X',
                    enabled: editFlags.canCut,
                    click: () => targetWindow.webContents.cut(),
                });
            }
            menuTemplate.push(
                {
                    label: 'Paste',
                    accelerator: 'CmdOrCtrl+V',
                    enabled: editFlags.canPaste,
                    click: () => targetWindow.webContents.paste(),
                },
                {
                    label: 'Select All',
                    accelerator: 'CmdOrCtrl+A',
                    enabled: editFlags.canSelectAll,
                    click: () => targetWindow.webContents.selectAll(),
                }
            );
        }

        // Only show menu if there are items
        if (menuTemplate.length > 0) {
            const menu = Menu.buildFromTemplate(menuTemplate);
            menu.popup({ window: targetWindow });
        }
    });
}

function createTray() {
    if (tray && !tray.isDestroyed()) return;
    const trayIcon = loadTrayIcon();

    if (trayIcon.isEmpty()) {
        console.error('[Tray] Failed to load tray icon');
        return;
    }

    // loadTrayIcon() returns a native macOS template image on Darwin and the
    // dedicated two-tone portrait asset on Windows/Linux.
    tray = new Tray(trayIcon);
    tray.setToolTip('Alma');

    // Build tray menu — rebuilt when activity recorder state changes so the labels
    // ("Start recording" / "Stop recording") stay accurate.
    const buildMenu = () => {
        const recorder = apiServer?.getActivityRecorderService?.() ?? null;
        const isRecording = !!recorder && recorder.isActive();
        const store = apiServer?.getActivityStore?.() ?? null;
        return Menu.buildFromTemplate([
            {
                label: 'Show Alma',
                click: () => {
                    if (win && !win.isDestroyed()) {
                        win.show();
                        win.focus();
                    } else {
                        createWindow();
                    }
                },
            },
            {
                label: 'Quick Chat',
                click: () => {
                    void showQuickChatWindow();
                },
            },
            { type: 'separator' },
            {
                label: `Activity Recorder${isRecording ? ' • recording' : ''}`,
                submenu: [
                    {
                        label: isRecording ? 'Stop recording' : 'Start recording',
                        click: () => {
                            try {
                                apiServer?.ensureActivityRecorderStack?.();
                                const svc = apiServer?.getActivityRecorderService?.() ?? null;
                                if (!svc) return;
                                if (svc.isActive()) svc.stop();
                                else svc.start();
                                tray?.setContextMenu(buildMenu());
                            } catch (err) {
                                console.error('[Tray] toggle recording failed:', err);
                            }
                        },
                    },
                    {
                        label: 'Show recent activity digest',
                        enabled: !!store,
                        click: () => {
                            try {
                                if (!store) return;
                                const digest = getRecentDigest(store, { lookbackMs: 60 * 60 * 1000, maxAnalyzed: 6 });
                                const msg = digest || 'No recent activity recorded yet.';
                                dialog.showMessageBox({
                                    type: 'info',
                                    title: 'Activity Digest',
                                    message: 'Recent activity',
                                    detail: msg,
                                    buttons: ['OK'],
                                    noLink: true,
                                });
                            } catch (err) {
                                console.error('[Tray] digest failed:', err);
                            }
                        },
                    },
                    {
                        label: 'Open recorder settings…',
                        click: () => openSettingsWindow(),
                    },
                ],
            },
            { type: 'separator' },
            {
                label: 'Settings',
                click: () => {
                    openSettingsWindow();
                },
            },
            { type: 'separator' },
            {
                label: 'Quit Alma',
                click: () => {
                    // Force quit - close all windows and quit app
                    noteQuitReason('tray-menu');
                    isIntentionalQuit = true;
                    if (win && !win.isDestroyed()) {
                        win.destroy();
                    }
                    app.quit();
                },
            },
        ]);
    };

    tray.setContextMenu(buildMenu());

    // Refresh menu every 10s so labels & recording indicator stay in sync
    if (trayRefreshTimer) clearInterval(trayRefreshTimer);
    trayRefreshTimer = setInterval(() => {
        if (tray && !tray.isDestroyed()) {
            try {
                const recorder = apiServer?.getActivityRecorderService?.() ?? null;
                const recording = !!recorder && recorder.isActive();
                tray.setToolTip(recording ? 'Alma • recording' : 'Alma');
                tray.setContextMenu(buildMenu());
            } catch {
                /* ignore */
            }
        }
    }, 10_000);

    // Double-click on tray icon shows main window (Windows behavior)
    tray.on('double-click', () => {
        if (win && !win.isDestroyed()) {
            win.show();
            win.focus();
        } else {
            createWindow();
        }
    });
}

/**
 * Windows 98 theme: macOS masks transparent hidden-titlebar windows to the
 * system corner radius, which CSS cannot undo — sharp rectangular windows
 * need roundedCorners: false at CREATION time. Only disabled when the user
 * has a retro-Windows theme selected (either appearance mode), so every other
 * theme keeps the stock window shape. A theme switch takes effect for newly
 * created windows (settings recreates per open; the main window on relaunch).
 */
function readThemeConfig(): { themeConfig: { darkTheme?: string | null; lightTheme?: string | null } | null; mode: string | undefined } {
    try {
        const savedSettings = databaseService.getSettings();
        if (!savedSettings) return { themeConfig: null, mode: undefined };
        const parsed = JSON.parse(savedSettings.settingsData);
        return { themeConfig: parsed?.themeConfig ?? null, mode: parsed?.general?.theme };
    } catch {
        return { themeConfig: null, mode: undefined };
    }
}

/**
 * A retro theme present in EITHER mode slot. Used by the SETTINGS window's
 * shape decision. (The MAIN window used to share this looser gate so mode
 * flips never rebuilt it; since it now carries native traffic lights, which
 * only a titled window has, it follows the strict active-mode check below.)
 */
const RETRO_BORDERLESS_THEMES = ['win98', 'winxp', 'longhorn', 'longhorn-dark'];

function isWin98ConfiguredAnywhere(): boolean {
    const { themeConfig } = readThemeConfig();
    return RETRO_BORDERLESS_THEMES.includes(themeConfig?.lightTheme ?? '') || RETRO_BORDERLESS_THEMES.includes(themeConfig?.darkTheme ?? '');
}

/**
 * a retro-Windows theme as the ACTIVE mode's theme. The SETTINGS window needs the strict
 * check: it keeps native traffic lights, which only exist on titled windows,
 * so it may only go borderless when the win98 UI is actually showing.
 */
/**
 * A retro (borderless) theme is the ACTIVE mode's theme. The MAIN window's
 * shape follows this strict check: native traffic lights only exist on a
 * titled window, so going borderless because win98 merely sits in the OTHER
 * mode slot silently downgrades a normal dark/light theme to the DOM-drawn
 * buttons (user report: "right-clicking the zoom button shows nothing" —
 * lightTheme=win98 while running dark). Flipping modes with only one retro
 * slot now rebuilds the window (window-sync-corner-style), same as adding or
 * removing a retro theme already did.
 */
function isRetroThemeActiveMode(): boolean {
    const { themeConfig, mode } = readThemeConfig();
    if (!themeConfig) return false;
    const dark = mode === 'dark' || (mode !== 'light' && nativeTheme.shouldUseDarkColors);
    return RETRO_BORDERLESS_THEMES.includes((dark ? themeConfig.darkTheme : themeConfig.lightTheme) ?? '');
}

/**
 * Before any window paints, hand the saved light/dark choice to nativeTheme.
 * The renderer does the same once its settings fetch resolves
 * (alma-notification:set-theme), but until then `prefers-color-scheme` — and
 * with it the renderer's fallback appearance when it has no cached one, plus
 * native scrollbars, menus and the macOS glass material — would follow the
 * OS, so a dark-theme user on a light OS started out light.
 */
function applySavedNativeTheme(): void {
    const { mode } = readThemeConfig();
    if (mode !== 'dark' && mode !== 'light' && mode !== 'system') return;
    if (nativeTheme.themeSource !== mode) nativeTheme.themeSource = mode;
}

/** Window background for the frames before the page paints (Windows/Linux; macOS is transparent). */
function launchBackgroundColor(): string {
    const { mode } = readThemeConfig();
    const dark = mode === 'dark' || (mode !== 'light' && nativeTheme.shouldUseDarkColors);
    return dark ? '#1a1a2e' : '#ffffff';
}

/** The named theme is the ACTIVE mode's theme (exact match, not the family). */
function isThemeActiveMode(name: string): boolean {
    const { themeConfig, mode } = readThemeConfig();
    if (!themeConfig) return false;
    const dark = mode === 'dark' || (mode !== 'light' && nativeTheme.shouldUseDarkColors);
    return (dark ? themeConfig.darkTheme : themeConfig.lightTheme) === name;
}

/**
 * macOS app menu. Mostly the standard roles, except Window > Minimize: the
 * default 'minimize' role goes through performMiniaturize:, which AppKit
 * ignores for borderless windows (roundedCorners:false — the win98 theme),
 * silently killing Cmd+M. A direct minimize() works on any window.
 */
/**
 * Move & Resize for a transparent (borderless-feeling) window. macOS's own
 * tiling menu (green-button hover, Window menu items) only exists for titled
 * windows with native controls — the main window is transparent for the
 * vibrancy/rounded-card look, so AppKit will never offer it. These reproduce
 * the same layouts through setBounds against the display's work area.
 */
function tileFocusedWindow(kind: 'left' | 'right' | 'top' | 'bottom' | 'fill' | 'center'): void {
    const w = BrowserWindow.getFocusedWindow();
    if (!w) return;
    const area = screen.getDisplayMatching(w.getBounds()).workArea;
    const halfW = Math.floor(area.width / 2);
    const halfH = Math.floor(area.height / 2);
    let rect: Electron.Rectangle;
    switch (kind) {
        case 'left':
            rect = { x: area.x, y: area.y, width: halfW, height: area.height };
            break;
        case 'right':
            rect = { x: area.x + area.width - halfW, y: area.y, width: halfW, height: area.height };
            break;
        case 'top':
            rect = { x: area.x, y: area.y, width: area.width, height: halfH };
            break;
        case 'bottom':
            rect = { x: area.x, y: area.y + area.height - halfH, width: area.width, height: halfH };
            break;
        case 'fill':
            rect = area;
            break;
        case 'center': {
            const b = w.getBounds();
            rect = {
                x: area.x + Math.round((area.width - b.width) / 2),
                y: area.y + Math.round((area.height - b.height) / 2),
                width: b.width,
                height: b.height,
            };
            break;
        }
    }
    if (w.isMaximized()) w.unmaximize();
    w.setBounds(rect, true);
}

/** Move the focused window to the next display, preserving its relative position and size ratio. */
function moveFocusedWindowToNextDisplay(direction: 1 | -1): void {
    const w = BrowserWindow.getFocusedWindow();
    if (!w) return;
    const displays = screen.getAllDisplays();
    if (displays.length < 2) return;
    const bounds = w.getBounds();
    const cur = screen.getDisplayMatching(bounds);
    const idx = displays.findIndex(d => d.id === cur.id);
    const next = displays[(idx + direction + displays.length) % displays.length];
    const from = cur.workArea;
    const to = next.workArea;
    // Map the window's relative placement onto the target work area; clamp the
    // size so it always fits.
    const width = Math.min(bounds.width, to.width);
    const height = Math.min(bounds.height, to.height);
    const relX = from.width > bounds.width ? (bounds.x - from.x) / (from.width - bounds.width) : 0;
    const relY = from.height > bounds.height ? (bounds.y - from.y) / (from.height - bounds.height) : 0;
    const x = to.x + Math.round(Math.max(0, to.width - width) * Math.min(1, Math.max(0, relX)));
    const y = to.y + Math.round(Math.max(0, to.height - height) * Math.min(1, Math.max(0, relY)));
    if (w.isMaximized()) w.unmaximize();
    w.setBounds({ x, y, width, height }, true);
}

function installApplicationMenu() {
    if (process.platform !== 'darwin') return;
    const template: MenuItemConstructorOptions[] = [
        { role: 'appMenu' },
        { role: 'fileMenu' },
        { role: 'editMenu' },
        { role: 'viewMenu' },
        {
            label: 'Window',
            submenu: [
                {
                    label: 'Minimize',
                    accelerator: 'CmdOrCtrl+M',
                    click: () => BrowserWindow.getFocusedWindow()?.minimize(),
                },
                { role: 'zoom' },
                { type: 'separator' },
                // Move & Resize — the transparent main window gets no native
                // tiling menu, so provide the same layouts here (Rectangle-style
                // accelerators, deliberately matching muscle memory).
                { label: 'Fill', accelerator: 'Ctrl+Alt+Return', click: () => tileFocusedWindow('fill') },
                { label: 'Center', accelerator: 'Ctrl+Alt+C', click: () => tileFocusedWindow('center') },
                { label: 'Left Half', accelerator: 'Ctrl+Alt+Left', click: () => tileFocusedWindow('left') },
                { label: 'Right Half', accelerator: 'Ctrl+Alt+Right', click: () => tileFocusedWindow('right') },
                { label: 'Top Half', accelerator: 'Ctrl+Alt+Up', click: () => tileFocusedWindow('top') },
                { label: 'Bottom Half', accelerator: 'Ctrl+Alt+Down', click: () => tileFocusedWindow('bottom') },
                { type: 'separator' },
                { label: 'Move to Next Display', accelerator: 'Ctrl+Alt+Cmd+Right', click: () => moveFocusedWindowToNextDisplay(1) },
                { label: 'Move to Previous Display', accelerator: 'Ctrl+Alt+Cmd+Left', click: () => moveFocusedWindowToNextDisplay(-1) },
                { type: 'separator' },
                { label: 'Alma on This Computer', click: () => void showLocalWindow() },
                { type: 'separator' },
                { role: 'front' },
            ],
        },
    ];
    Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}

async function createWindow(options: { hidden?: boolean } = {}) {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();
    installApplicationMenu();

    // Load saved window state
    const savedState = loadWindowState();
    const defaultWidth = 1200;
    const defaultHeight = 800;

    const isMac = process.platform === 'darwin';

    applySavedNativeTheme();
    mainWinSquareCorners = isRetroThemeActiveMode();
    // A theme swap builds the replacement window hidden and shows it only once
    // it has painted, so the old window is never visibly gone.
    const startHidden = (!app.isPackaged && process.env.ALMA_START_HIDDEN === '1') || options.hidden === true;
    win = new BrowserWindow({
        width: savedState?.width || defaultWidth,
        height: savedState?.height || defaultHeight,
        x: savedState?.x,
        y: savedState?.y,
        minWidth: 800,
        minHeight: 600,
        title: 'Alma',
        transparent: isMac, // Only macOS uses transparent window for vibrancy effects
        backgroundColor: isMac ? undefined : launchBackgroundColor(), // Solid background for Windows/Linux (enables native shadow)
        // Defer first paint on Windows/Linux to avoid the white frame between
        // window creation and first React paint. macOS keeps the original
        // path: vibrancy/Liquid Glass already covers the gap, and
        // electron-liquid-glass needs the NSWindow on-screen before
        // addView()/cornerRadius will stick.
        // ALMA_START_HIDDEN=1 (dev only): create the window without showing it,
        // so automated verification (CDP-driven) never puts a window over
        // whatever the user is doing on screen.
        show: isMac && !startHidden,
        paintWhenInitiallyHidden: !isMac || startHidden,
        frame: false,
        icon: getAppIconPath(),
        titleBarStyle: isMac ? 'hiddenInset' : 'hidden', // macOS uses hiddenInset, Windows/Linux use hidden with custom controls
        // Traffic lights: Alma draws its own (WindowControls.tsx, 12px balls
        // at 20,22) and keeps the NATIVE buttons underneath at alpha≈0 so the
        // system contract still applies to them — the zoom button's hover
        // tiling popover, right-click → arrangement menu, native
        // close/minimize/zoom. With a retro theme active the window is
        // borderless (roundedCorners:false), AppKit has no buttons, and the
        // DOM controls are fully interactive on their own.
        // The REAL buttons stay under the DOM balls as an invisible overlay
        // (see setupTrafficLightOverlay): AppKit's 14×14 button frames at
        // (19,21) are centred exactly on the 12px DOM balls at (20,22).
        trafficLightPosition: isMac ? (mainWinSquareCorners ? { x: -100, y: -100 } : { x: 19, y: 21 }) : undefined,
        roundedCorners: !mainWinSquareCorners, // win98 theme: sharp rectangular window
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
            webviewTag: true, // Enable webview tag for preview browser
            // The main window is a live app shell, not a page: streaming
            // WebSocket writes, typewriter/flush timers and CSS-transition state
            // machines all keep running while it is behind something else. Only
            // macOS occlusion tracking is switched off (the
            // MacWebContentsOcclusion command-line switch), so on Windows and
            // Linux an occluded window otherwise gets its rAF suspended and its
            // timers coalesced, and anything mid-animation freezes half-done.
            backgroundThrottling: false,
        },
    });
    const targetWebContentsId = win.webContents.id;
    mainWebContentsId = targetWebContentsId;

    if (isMac) {
        // macOS path — preserve original behavior so Liquid Glass corner
        // radius applies to an on-screen NSWindow.
        if (savedState?.isMaximized && !startHidden) {
            win.maximize();
        }
    } else if (!options.hidden) {
        win.once('ready-to-show', () => {
            if (!win || win.isDestroyed()) return;
            // Restore maximized BEFORE show to avoid a visible resize.
            if (savedState?.isMaximized) {
                win.maximize();
            }
            win.show();
        });

        // Fallback: if ready-to-show never fires (rare — e.g. blank
        // navigation failures), still surface the window once content
        // finishes loading so the app doesn't appear hung.
        win.webContents.once('did-finish-load', () => {
            if (win && !win.isDestroyed() && !win.isVisible()) {
                if (savedState?.isMaximized) win.maximize();
                win.show();
            }
        });
    }

    const targetMainWindow = win;

    // Register the main window so other main-process modules (server.ts,
    // notifications-manager.ts) can focus/navigate it without relying on
    // the title heuristic — every window that loads `index.html` shares
    // the same `<title>Alma</title>` and would otherwise be ambiguous.
    setMainWindow(targetMainWindow);
    targetMainWindow.on('closed', () => {
        if (mainWebContentsId === targetWebContentsId) mainWebContentsId = null;
        if (win === targetMainWindow) {
            setMainWindow(null);
            win = null;
        }
    });

    // Renderer hangs are different from renderer crashes: Electron does not
    // emit render-process-gone and the window can stay frozen forever. Keep a
    // native (main-process) escape hatch available even when React cannot
    // paint or receive clicks. Waiting is the safe default; reload is explicit
    // so an unsent draft is never discarded behind the user's back.
    {
        const target = targetMainWindow;
        let promptOpen = false;
        let stillUnresponsive = false;
        let unresponsiveAt = 0;
        const heartbeatStartedAt = Date.now();
        let missingHeartbeatReported = false;
        let lastHeartbeatCheckAt = Date.now();
        const heartbeatWatchdog = setInterval(() => {
            if (target.isDestroyed()) return;
            const now = Date.now();
            const mainLoopDriftMs = Math.max(0, now - lastHeartbeatCheckAt - 1_000);
            lastHeartbeatCheckAt = now;
            const visible = target.isVisible();
            const focused = target.isFocused();
            const minimized = target.isMinimized();
            const lastSeenAt = rendererHeartbeats.get(targetWebContentsId)?.lastSeenAt ?? heartbeatStartedAt;
            const silenceMs = now - lastSeenAt;
            // Avoid blaming the renderer after machine sleep, a main-process
            // stall, or background timer throttling. A freeze alert must be
            // backed by a foreground, focused main window.
            if (
                shouldReportMissingHeartbeat({
                    mainLoopDriftMs,
                    visible,
                    focused,
                    minimized,
                    silenceMs,
                    alreadyReported: missingHeartbeatReported,
                })
            ) {
                missingHeartbeatReported = true;
                reportResponsivenessProblem('renderer-heartbeat-missed', {
                    silenceMs,
                    windowVisible: visible,
                    windowFocused: focused,
                    windowMinimized: minimized,
                });
            } else if (!visible || !focused || minimized || silenceMs < 3_000) {
                missingHeartbeatReported = false;
            }
        }, 1_000);
        heartbeatWatchdog.unref();
        target.once('closed', () => {
            clearInterval(heartbeatWatchdog);
            rendererHeartbeats.delete(targetWebContentsId);
        });
        target.on('unresponsive', () => {
            if (target.isDestroyed()) return;
            stillUnresponsive = true;
            unresponsiveAt = Date.now();
            const metrics = currentProcessMetrics();
            console.error('[RendererWatchdog] Main window became unresponsive', metrics);
            reportResponsivenessProblem('renderer-unresponsive', { metrics });
            void fs.promises
                .appendFile(path.join(app.getPath('userData'), 'renderer-hang.log'), `${new Date().toISOString()} unresponsive ${JSON.stringify(metrics)}\n`)
                .catch(() => {});

            if (promptOpen) return;
            promptOpen = true;
            void dialog
                .showMessageBox(target, {
                    type: 'warning',
                    title: 'Alma is not responding',
                    message: 'The Alma interface has stopped responding.',
                    detail: 'You can keep waiting, or reload only the interface. Messages already saved by Alma will remain in the conversation.',
                    buttons: ['Reload interface', 'Keep waiting'],
                    defaultId: 1,
                    cancelId: 1,
                    noLink: true,
                })
                .then(result => {
                    if (result.response === 0 && stillUnresponsive && !target.isDestroyed()) {
                        target.webContents.reload();
                    }
                })
                .finally(() => {
                    promptOpen = false;
                });
        });
        target.on('responsive', () => {
            if (!stillUnresponsive) return;
            stillUnresponsive = false;
            const durationMs = unresponsiveAt > 0 ? Date.now() - unresponsiveAt : 0;
            console.warn(`[RendererWatchdog] Main window responsive again after ${durationMs}ms`);
            reportResponsivenessProblem('renderer-responsive-again', { durationMs });
        });
    }

    // The transparent macOS window has a failure the watchdog above cannot
    // see: the renderer is fine (or merely slow) but its composited frame is
    // gone — after sleep/wake, a GPU process restart — and the user looks at
    // a frosted-glass rectangle with nothing in it. Repaint on those events
    // and probe the compositor for a blank frame (windowRepaintGuard.ts).
    if (isMac) {
        const target = targetMainWindow;
        armWindowRepaintGuard(target, {
            rendererAlive: () => Date.now() - (rendererHeartbeats.get(targetWebContentsId)?.lastSeenAt ?? 0) < 3_000,
            rendererVisible: () => rendererHeartbeats.get(targetWebContentsId)?.visible === true,
            report: reportResponsivenessProblem,
        });
    }

    if (isMac && !mainWinSquareCorners) {
        setupTrafficLightOverlay(win);
    }

    // Win98 easter egg: dragging the window leaves the classic frozen-frame
    // ghost trail. No-op unless the win98 theme is configured; the
    // themeConfig.win98Trail switch (default on) can turn it off.
    attachWin98Trail(win, () => {
        // The drag-trail easter egg belongs to win98 alone — not the whole
        // retro family that shares the borderless window machinery.
        if (!isThemeActiveMode('win98')) return false;
        try {
            const saved = databaseService.getSettings();
            if (!saved) return true;
            return JSON.parse(saved.settingsData)?.themeConfig?.win98Trail !== false;
        } catch {
            return true;
        }
    });

    // Test active push message to Renderer-process.
    win.webContents.on('did-finish-load', () => {
        // A reload drops the renderer's deep-link listener; it re-registers on mount.
        deepLinkListenerReady = false;
        if (win && !win.isDestroyed()) {
            applyLiquidGlassEffect(win);
            win.webContents.send('main-process-message', new Date().toLocaleString());
        }
    });

    if (VITE_DEV_SERVER_URL) {
        // loadURL can fail with ERR_FAILED (-2) if the network service isn't fully ready
        // after a long API server startup; retry a few times with backoff
        const loadWithRetry = async (url: string, maxRetries = 3) => {
            for (let attempt = 0; attempt <= maxRetries; attempt++) {
                try {
                    await win!.loadURL(url);
                    return;
                } catch (err) {
                    if (attempt < maxRetries && win && !win.isDestroyed()) {
                        const delay = 1000 * (attempt + 1);
                        console.warn(`[createWindow] loadURL failed (attempt ${attempt + 1}/${maxRetries + 1}), retrying in ${delay}ms...`, err);
                        await new Promise(resolve => setTimeout(resolve, delay));
                    } else {
                        console.error('[createWindow] loadURL failed after all retries:', err);
                    }
                }
            }
        };
        loadWithRetry(VITE_DEV_SERVER_URL);
    } else {
        // win.loadFile('dist/index.html')
        win.loadFile(path.join(RENDERER_DIST, 'index.html'));
    }

    // Open DevTools automatically in development mode
    // if (VITE_DEV_SERVER_URL) {
    //     win.webContents.openDevTools();
    // }

    // Listen to window focus change events
    win.on('focus', () => {
        if (win && !win.isDestroyed()) {
            win.webContents.send('window-focus-changed', true);
        }
        noteFocusedWindow('local');
    });

    win.on('blur', () => {
        if (win && !win.isDestroyed()) {
            win.webContents.send('window-focus-changed', false);
        }
    });

    // Save window state before closing
    win.on('close', event => {
        if (win && !win.isDestroyed()) {
            saveWindowState(win);
        }
        // On tiling compositors the in-app × (which hides to the tray) is not
        // rendered, so the compositor's close keybind is the only way to close
        // the window. Treat it like the × instead of letting window-all-closed
        // quit the app (Discord: Kano on Omarchy). Real quits set
        // isIntentionalQuit in before-quit first.
        if (!isIntentionalQuit && tray && process.platform === 'linux' && shouldHideWindowControls() && win && !win.isDestroyed()) {
            event.preventDefault();
            win.hide();
        }
    });

    // Pipe live OS-permission status into the main window so the
    // PermissionsScreen / Settings UI reacts the moment the user flips a
    // toggle in System Settings — no manual refresh, no polling in renderer.
    pipePermissionsToWindow(win);

    // Set main window reference for MCP OAuth manager
    mcpOAuthManager.setMainWindow(win);

    // Start periodic OAuth token refresh to prevent token expiration
    mcpOAuthManager.startPeriodicRefresh();

    // Setup context menu for text selection
    setupContextMenu(win);
}

// Quit when all windows are closed, except on macOS. There, it's common
// for applications and their menu bar to stay active until the user quits
// explicitly with Cmd + Q.
app.on('window-all-closed', async () => {
    // A renderer crash can momentarily leave zero windows while CrashRecovery
    // is about to recreate one — quitting here would race it and turn the
    // crash into a full app exit (the Windows "unresponsive then auto-exit"
    // report). Recovery clears the flag and brings a window back.
    if (pendingRendererRecovery) return;
    if (process.platform !== 'darwin') {
        // Unregister all global shortcuts
        globalShortcut.unregisterAll();

        // Stop API server
        if (apiServer) {
            await apiServer.stop();
        }
        noteQuitReason('window-all-closed');
        app.quit();
        win = null;
    }
});

app.on('activate', () => {
    // On OS X it's common to re-create a window in the app when the
    // dock icon is clicked and there are no other windows open.
    if (win && !win.isDestroyed()) {
        win.show();
        win.focus();
        return;
    }
    // A host window already open: the Dock click brings it forward.
    const hostWindow = [...remoteHostWindows.values()].find(w => !w.isDestroyed());
    if (hostWindow) {
        focusWindow(hostWindow);
        return;
    }
    // Nothing open: the launch target again (the last host, the local window, or ask).
    if (app.isReady() && (apiServerReady || clientOnlyMode)) void openLaunchTarget();
});

// Window control IPC handlers - use sender's window so they work for all windows
ipcMain.handle('window-minimize', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow && !senderWindow.isDestroyed()) {
        senderWindow.minimize();
    }
});

ipcMain.handle('window-maximize', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow && !senderWindow.isDestroyed()) {
        if (senderWindow.isMaximized()) {
            senderWindow.unmaximize();
            return false;
        } else {
            senderWindow.maximize();
            return true;
        }
    }
    return false;
});

ipcMain.handle('window-fullscreen', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow && !senderWindow.isDestroyed()) {
        const isFullScreen = senderWindow.isFullScreen();
        senderWindow.setFullScreen(!isFullScreen);
        return !isFullScreen;
    }
    return false;
});

ipcMain.handle('window-is-fullscreen', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    return senderWindow && !senderWindow.isDestroyed() ? senderWindow.isFullScreen() : false;
});

// Corner style is a CREATION-TIME BrowserWindow option on macOS (there is no
// runtime setter), so when a theme change flips the active-mode win98 state
// the affected windows must be rebuilt to change shape. Tracks what each
// window was created with; the renderer pings after applying a theme.
let mainWinSquareCorners = false;
let settingsWinSquareCorners = false;
// Guards against a second swap starting from a rapid light/dark toggle.
let cornerSwapInFlight = false;

ipcMain.handle('window-sync-corner-style', async () => {
    if (process.platform !== 'darwin') return;

    if (settingsWin && !settingsWin.isDestroyed() && settingsWinSquareCorners !== isWin98ConfiguredAnywhere()) {
        const wasVisible = settingsWin.isVisible();
        settingsWin.destroy();
        settingsWin = null;
        if (wasVisible) await openSettingsWindow();
    }

    // The main window keeps native traffic lights for modern themes and a
    // sharp silhouette for retro ones; `roundedCorners` is a creation-time
    // option, so crossing that line still needs a new window. What it must NOT
    // do is show the user a close followed by an open: build the replacement
    // hidden, let it paint, then drop the old one.
    //
    // (A live AppKit corner swap was tried and measured first: setting the
    // theme frame's layer radius to 0 clips the layer but does NOT remove the
    // window's rounded silhouette — only creating it with roundedCorners:false
    // does. Hence the swap stays.)
    const target = win;
    if (!target || target.isDestroyed() || mainWinSquareCorners === isRetroThemeActiveMode()) return;
    if (target.isFullScreen()) return;
    if (cornerSwapInFlight) return;
    cornerSwapInFlight = true;
    try {
        const url = target.webContents.getURL();
        const wasMaximized = target.isMaximized();
        saveWindowState(target);
        if (!app.isPackaged) console.log(`[CornerStyle] swapping window hidden -> ${isRetroThemeActiveMode() ? 'square' : 'rounded'}`);
        // Build the replacement FIRST, hidden, and only then drop the old one.
        await createWindow({ hidden: true });
        const revived = win;
        if (!revived || revived.isDestroyed()) {
            // Creation failed outright — keep the old window rather than
            // leaving the app windowless.
            if (!target.isDestroyed()) target.show();
            return;
        }
        await new Promise<void>(resolve => {
            if (revived.isVisible()) return resolve();
            const done = () => resolve();
            revived.once('ready-to-show', done);
            // Never hang the swap on a renderer that fails to paint.
            setTimeout(done, 4000);
        });
        if (!revived.isDestroyed()) {
            // createWindow() skips the maximize step for hidden windows.
            if (wasMaximized) revived.maximize();
            revived.show();
            revived.focus();
        }
        // Restore the route the user was on (hash routing — client side).
        const hash = url?.includes('#') ? url.slice(url.indexOf('#')) : '';
        if (hash) {
            revived.webContents.once('did-finish-load', () => {
                if (!revived.isDestroyed()) {
                    revived.webContents.executeJavaScript(`location.hash = ${JSON.stringify(hash.slice(1))}`).catch(() => {});
                }
            });
        }
        if (!target.isDestroyed()) target.destroy();
    } finally {
        cornerSwapInFlight = false;
    }
});

// Show/hide the macOS native traffic lights of the SENDER's window. Used by
// windows that keep native controls (e.g. settings, hiddenInset) when a theme
// draws its own window controls instead (the Windows 98 theme).
ipcMain.handle('window-set-traffic-lights-visible', (event, visible: boolean) => {
    if (process.platform !== 'darwin') return;
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow && !senderWindow.isDestroyed()) {
        try {
            senderWindow.setWindowButtonVisibility(!!visible);
        } catch {
            // Not all window styles support this — ignore.
        }
    }
});

ipcMain.handle('window-close', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow && !senderWindow.isDestroyed()) {
        // Hide main window instead of closing (standard behavior on macOS and Windows)
        // Other windows (settings, gallery, etc.) should close normally
        if (senderWindow === win) {
            // Exit fullscreen first before hiding to prevent black screen on macOS
            if (senderWindow.isFullScreen()) {
                senderWindow.once('leave-full-screen', () => {
                    if (senderWindow && !senderWindow.isDestroyed()) {
                        senderWindow.hide();
                    }
                });
                senderWindow.setFullScreen(false);
            } else {
                senderWindow.hide();
            }
        } else {
            senderWindow.close();
        }
    }
});

ipcMain.handle('window-hide', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    if (senderWindow && !senderWindow.isDestroyed()) {
        senderWindow.hide();
    }
});

ipcMain.handle('window-is-maximized', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    return senderWindow && !senderWindow.isDestroyed() ? senderWindow.isMaximized() : false;
});

// Side panels that need more room than the window has (see window-auto-widen.ts).
// Keyed by window id: the bounds we grew from and the bounds we grew to.
const autoWidened = new Map<number, { from: Electron.Rectangle; to: Electron.Rectangle }>();

ipcMain.handle('window-ensure-width', (event, requiredWidth: number) => {
    const win = BrowserWindow.fromWebContents(event.sender);
    if (!win || win.isDestroyed() || win.isMaximized() || win.isFullScreen() || !win.isResizable()) return false;
    const bounds = win.getBounds();
    const { workArea } = screen.getDisplayMatching(bounds);
    const next = planWidenBounds(bounds, workArea, requiredWidth);
    if (!next) return false;
    win.setBounds(next, process.platform === 'darwin');
    // A second widen (panel opened wider) keeps the ORIGINAL size to return to.
    const prev = autoWidened.get(win.id);
    if (!prev) {
        const id = win.id;
        win.once('closed', () => autoWidened.delete(id));
    }
    autoWidened.set(win.id, { from: prev && sameRect(prev.to, bounds) ? prev.from : bounds, to: win.getBounds() });
    return true;
});

ipcMain.handle('window-restore-auto-width', event => {
    const win = BrowserWindow.fromWebContents(event.sender);
    if (!win || win.isDestroyed()) return false;
    const record = autoWidened.get(win.id);
    autoWidened.delete(win.id);
    if (!record || win.isMaximized() || win.isFullScreen() || !sameRect(win.getBounds(), record.to)) return false;
    win.setBounds(record.from, process.platform === 'darwin');
    return true;
});

// Platform information IPC handler
ipcMain.handle('platform-get', () => {
    return process.platform;
});

// Tiling compositors: the renderer drops its min/max/close cluster.
ipcMain.handle('window-controls-hidden', () => shouldHideWindowControls());

// Trackpad haptic feedback (macOS Force Touch; silent no-op elsewhere)
registerHaptics();

// Window focus state IPC handler
// ── Traffic-light overlay ────────────────────────────────────────────────
// 'overlay': the DOM balls are decorative; the real (transparent) buttons on
//            top handle the mouse — hover glyphs are mirrored from AppKit's
//            own hit rects and pushed to the renderer.
// 'dom':     no native buttons under the balls (retro borderless window, or
//            the addon is unavailable) — the DOM balls do everything.
let mainTrafficLightMode: 'overlay' | 'dom' = 'dom';
let mainTrafficLightRects: Array<{ x: number; y: number; width: number; height: number }> | null = null;

function setupTrafficLightOverlay(target: BrowserWindow): void {
    if (!enableTrafficLightOverlay(target)) {
        mainTrafficLightMode = 'dom';
        try {
            target.setWindowButtonVisibility(false);
        } catch {
            /* borderless */
        }
        return;
    }
    mainTrafficLightMode = 'overlay';
    if (!app.isPackaged) console.log('[TrafficLights] overlay active; native frames:', JSON.stringify(trafficLightFrames(target)));

    // Geometry follows the DOM: the renderer reports its balls' rects (they
    // are rem-sized, so the UI-density setting changes them) and the native
    // buttons are moved onto them. Electron re-lays the buttons out on
    // resize/fullscreen transitions, so re-apply after those.
    const reapply = () => {
        if (target.isDestroyed() || !mainTrafficLightRects) return;
        setTrafficLightFrames(target, mainTrafficLightRects);
    };
    const reapplyLater = () => {
        setTimeout(reapply, 0);
        setTimeout(reapply, 80);
    };
    for (const ev of ['resize', 'show', 'restore', 'enter-full-screen', 'leave-full-screen', 'maximize', 'unmaximize'] as const) {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        (target as any).on(ev, reapplyLater);
    }

    // Mirror AppKit's group-hover (glyphs appear when the cursor is over any
    // button) so the DOM balls behave like the real ones they cover. Cheap
    // poll: one AppKit call per tick, faster only while the cursor is near.
    let hovered = false;
    let timer: NodeJS.Timeout | null = null;
    const tick = () => {
        if (target.isDestroyed()) return;
        let near = false;
        let over = false;
        if (target.isVisible() && !target.isMinimized()) {
            try {
                const cursor = screen.getCursorScreenPoint();
                const b = target.getBounds();
                near = cursor.x >= b.x - 20 && cursor.x <= b.x + 160 && cursor.y >= b.y - 20 && cursor.y <= b.y + 80;
                over = near && isMouseOverTrafficLights(target);
            } catch {
                /* window going away */
            }
        }
        if (over !== hovered) {
            hovered = over;
            if (!target.webContents.isDestroyed()) target.webContents.send('window-traffic-lights-hover', hovered);
        }
        timer = setTimeout(tick, near ? 40 : 250);
    };
    timer = setTimeout(tick, 250);
    target.once('closed', () => {
        if (timer) clearTimeout(timer);
    });
}

// Renderer → main: where the DOM balls are (content CSS px == DIP; density is
// rem-based, not zoom). Native buttons are moved onto them.
ipcMain.handle('window-traffic-lights-rects', (event, rects: Array<{ x: number; y: number; width: number; height: number }>) => {
    if (process.platform !== 'darwin' || mainTrafficLightMode !== 'overlay') return false;
    const w = BrowserWindow.fromWebContents(event.sender);
    if (!w || w !== win || w.isDestroyed() || !Array.isArray(rects) || rects.length !== 3) return false;
    const clean = rects.map(r => ({ x: Number(r.x) || 0, y: Number(r.y) || 0, width: Number(r.width) || 0, height: Number(r.height) || 0 }));
    if (clean.some(r => r.width <= 0 || r.height <= 0 || r.width > 64 || r.height > 64)) return false;
    mainTrafficLightRects = clean;
    const ok = setTrafficLightFrames(w, clean);
    if (!app.isPackaged) console.log('[TrafficLights] rects from renderer:', JSON.stringify(clean), '→ native frames:', JSON.stringify(trafficLightFrames(w)));
    return ok;
});

ipcMain.handle('window-traffic-lights-frames', event => {
    if (process.platform !== 'darwin') return [];
    const w = BrowserWindow.fromWebContents(event.sender);
    return w && !w.isDestroyed() ? trafficLightFrames(w) : [];
});

ipcMain.handle('window-traffic-lights-mode', event => {
    if (process.platform !== 'darwin' || mainWinSquareCorners) return 'dom';
    const w = BrowserWindow.fromWebContents(event.sender);
    return w && w === win ? mainTrafficLightMode : 'dom';
});

// DOM-mode right-click on the green ball (or any caller): pop the system
// tiling menu at content coordinates. Fails soft when AppKit has none.
ipcMain.handle('window-show-tiling-menu', (event, x: number, y: number) => {
    if (process.platform !== 'darwin') return false;
    const w = BrowserWindow.fromWebContents(event.sender);
    if (!w || w.isDestroyed()) return false;
    return showTilingMenu(w, Number(x) || 0, Number(y) || 0);
});

ipcMain.handle('window-is-focused', event => {
    const senderWindow = BrowserWindow.fromWebContents(event.sender);
    return senderWindow && !senderWindow.isDestroyed() ? senderWindow.isFocused() : false;
});

// API server information IPC handler
ipcMain.handle('api-server-info', () => {
    return {
        port: apiServer ? apiServer.getPort() : null,
        baseURL: apiServer ? `http://localhost:${apiServer.getPort()}` : null,
    };
});

// In-app browser (artifact preview <webview>) binding. The renderer reports the
// guest webContents id once the preview <webview> is ready; we attach a CDP
// debugger so the agent can drive it via `alma iab` / the browser skill.
const WEBVIEW_GUEST_PRELOAD = path.join(__dirname, '../preload/webview.js');
// Popups from a preview <webview> guest (target="_blank", window.open) used
// to become detached native BrowserWindows — a bare popup with no address bar
// next to a tabbed browser (Been). Route them back to the embedder as a
// "guest wants a new tab" push; the renderer opens the URL as a tab beside the
// opener. Registered app-wide so every host window's guests are covered.
app.on('web-contents-created', (_event, contents) => {
    // Every preview <webview> guest gets Alma's guest preload
    // (electron/webview-preload.ts): it reports the page's text selection so
    // the host can draw the selection strip over it. Set here rather than as
    // a `preload` attribute — the renderer has no path to the bundle.
    contents.on('will-attach-webview', (_e, webPreferences) => {
        webPreferences.preload = WEBVIEW_GUEST_PRELOAD;
    });
    // A page's beforeunload handler silently cancels closing its window, and
    // on macOS that cancels the whole app.quit() — so a site the agent browser
    // had interacted with (forms, editors) kept Alma alive at Cmd+Q and
    // blocked system restart/shutdown (Discord: Alex). Once a quit is
    // underway, always let pages unload.
    contents.on('will-prevent-unload', e => {
        if (isIntentionalQuit) e.preventDefault();
    });
    if (contents.getType() !== 'webview') return;
    // Browser environments each have their own session; keep the proxy on all of them.
    onBrowserGuestCreated(contents);
    contents.setWindowOpenHandler(({ url, disposition }) => {
        const host = contents.hostWebContents;
        if (host && !host.isDestroyed() && /^(https?|file):/i.test(url)) {
            host.send('iab:guest-open-url', { guestId: contents.id, url, disposition });
        }
        return { action: 'deny' };
    });
});
ipcMain.handle('iab:register', (_event, workspaceId: string, webContentsId: number, meta?: { userOwned?: boolean }) => {
    return iabManager.bindGuest(workspaceId, webContentsId, meta);
});
ipcMain.handle('iab:clear-environment', async (_event, envId: string) => {
    try {
        await clearBrowserEnvironment(String(envId));
        return { success: true };
    } catch (err) {
        // Reported to the renderer, which tells the user.
        return { success: false, error: err instanceof Error ? err.message : String(err) };
    }
});
ipcMain.handle('iab:unregister', (_event, workspaceId: string) => {
    iabManager.unbindGuest(workspaceId);
    return { success: true };
});
// Renderer → main: the sidebar browser's tab strip for a workspace (null when
// its browser unmounts), mirrored to phones watching the thread (iab-live.ts).
ipcMain.on('iab:tabs', async (_event, workspaceId: string, snapshot: unknown) => {
    if (typeof workspaceId !== 'string') return;
    const { setIabTabs } = await import('./iab-tabs');
    setIabTabs(workspaceId, snapshot);
});
// Renderer → main: the CSS box of a <webview> the main process asked to be
// drawn enlarged (iab:hd-render), so the guest can be told its viewport.
ipcMain.on('iab:hd-viewport', (_event, webContentsId: number, width: number, height: number) => {
    if (typeof webContentsId === 'number' && typeof width === 'number' && typeof height === 'number') {
        iabManager.setHdViewport(webContentsId, width, height);
    }
});
// Inspect mode (review mode): the renderer toggles a picker overlay in the
// preview <webview>; the user marks one or more elements, describing a change
// for each in an in-page panel. On Send the enriched batch payload
// ({ items: [{ selector + CSS provenance + viewport box + message }] }) is
// pushed back to the renderer window that started the session.
ipcMain.handle('iab:start-inspect', (event, workspaceId?: string) => {
    const sender = event.sender;
    return iabManager.startInspect(workspaceId, payload => {
        if (!sender.isDestroyed()) {
            sender.send('iab:element-picked', payload);
        }
    });
});
ipcMain.handle('iab:stop-inspect', (_event, workspaceId?: string) => {
    return iabManager.stopInspect(workspaceId);
});

// Pointer proximity to the bottom of the guest page, for the focus-mode
// floating composer. The page is its own WebContents, so the renderer cannot
// see these moves itself — this is the only way that reveal can be honest.
ipcMain.handle('iab:start-reveal', (event, workspaceId: string | undefined, bandPx: number, zoneWidthPx: number) => {
    const sender = event.sender;
    return iabManager.startRevealTracking(workspaceId, bandPx, zoneWidthPx ?? 720, nearBottom => {
        if (!sender.isDestroyed()) {
            sender.send('iab:reveal-change', nearBottom);
        }
    });
});
ipcMain.handle('iab:stop-reveal', (_event, workspaceId?: string) => {
    return iabManager.stopRevealTracking(workspaceId);
});
// Hover highlight: the chat's picked-elements card asks the preview to draw the
// inspector overlay over an element when the user hovers its row.
ipcMain.handle('iab:highlight', (_event, workspaceId: string | undefined, selector: string) => {
    return iabManager.highlightSelector(workspaceId, selector);
});
ipcMain.handle('iab:highlight-rect', (_event, workspaceId: string | undefined, pageRect: { x: number; y: number; width: number; height: number }) => {
    return iabManager.highlightRect(workspaceId, pageRect);
});
ipcMain.handle('iab:clear-highlight', (_event, workspaceId?: string) => {
    return iabManager.clearHighlight(workspaceId);
});
// Picture-in-Picture: floating always-on-top window mirroring the in-app browser
// (Codex Computer Use "Picture in Picture" parity).
ipcMain.handle('iab:pip-show', async (_event, workspaceId?: string) => {
    const { showPreviewPip, isPreviewPipOpen, getPreviewPipWorkspace } = await import('./preview-pip');
    showPreviewPip(workspaceId || iabManager.soleWorkspaceId());
    return { open: isPreviewPipOpen(), workspace: getPreviewPipWorkspace() };
});
ipcMain.handle('iab:pip-hide', async () => {
    const { hidePreviewPip } = await import('./preview-pip');
    hidePreviewPip();
    return { open: false };
});
ipcMain.handle('iab:pip-status', async () => {
    const { isPreviewPipOpen, getPreviewPipWorkspace } = await import('./preview-pip');
    return { open: isPreviewPipOpen(), workspace: getPreviewPipWorkspace() };
});
// Renderer reports whether the Browser panel is visible. When it becomes visible
// the user can see the page directly, so auto-hide the floating PIP mirror (and
// stop its screencast). The auto-SHOW happens in iabManager when the agent
// browses while the panel is hidden.
ipcMain.on('iab:browser-visible', async (_event, workspaceId: string, visible: boolean) => {
    const { setBrowserPanelVisible } = await import('./browser-panel-state');
    setBrowserPanelVisible(workspaceId, visible);
    if (visible) {
        // Only this workspace's mirror: an agent browsing in another thread
        // keeps its PIP while the user reads this one's browser.
        const { hidePreviewPipFor } = await import('./preview-pip');
        hidePreviewPipFor(workspaceId);
        iabManager.stopPipStreamFor(workspaceId);
    }
});

// Browser profile import: list Chromium-family profiles on disk and import a
// chosen profile's cookies into the preview <webview>'s session partition so
// the in-app browser reuses the user's logins (mirrors Codex's "open browser"
// side panel that loads a Chrome profile). macOS-only for now.
ipcMain.handle('browser-profile:list', async () => {
    try {
        return { success: true, profiles: await listImportableProfiles() };
    } catch (error) {
        return { success: false, error: error instanceof Error ? error.message : String(error), profiles: [] };
    }
});
ipcMain.handle('browser-profile:import', async (_event, opts: ImportProfileOptions) => {
    return importProfile(opts);
});

ipcMain.handle('app-get-info', () => {
    return getAppInfo();
});

ipcMain.handle('app-check-for-updates', async () => {
    return checkForUpdatesManually();
});

ipcMain.handle('app-get-update-info', () => {
    return getUpdateInfo();
});

ipcMain.handle('app-download-update', async () => {
    return downloadUpdate();
});

ipcMain.handle('app-quit-and-install', () => {
    // Only the renderer's own "Restart to update" buttons send this.
    noteQuitReason('update-install:user-button');
    quitAndInstall();
});

// Settings window management IPC handlers
const openHandoff = (pairingLink: string, label?: string) =>
    openRemoteHandoffWindow(pairingLink, path.join(__dirname, '../renderer'), process.env.ELECTRON_RENDERER_URL, label);
let remoteHostStore: RemoteHostStore | null = null;
const getRemoteHostStore = () => {
    if (remoteHostStore) return remoteHostStore;
    const file = path.join(app.getPath('userData'), 'remote-handoff-hosts.json');
    remoteHostStore = new RemoteHostStore(
        {
            read: () => {
                try {
                    return fs.readFileSync(file, 'utf8');
                } catch {
                    // No file yet: nothing remembered.
                    return null;
                }
            },
            write: text => fs.writeFileSync(file, text, { mode: 0o600 }),
        },
        {
            available: () => safeStorage.isEncryptionAvailable(),
            seal: text => safeStorage.encryptString(text).toString('base64'),
            unseal: sealed => safeStorage.decryptString(Buffer.from(sealed, 'base64')),
        }
    );
    return remoteHostStore;
};
ipcMain.handle('remote-handoff-open', async (_event, pairingLink: string, options?: { remember?: boolean; label?: string }) => {
    const target = await openHandoff(pairingLink, options?.remember ? options.label?.trim() || undefined : undefined);
    // Remember only after the window opened, so a broken link is never saved.
    if (options?.remember) trackRemoteHostWindow(getRemoteHostStore().remember(pairingLink, options.label).id, target);
});
ipcMain.handle('remote-handoff-can-remember', () => getRemoteHostStore().canRemember());
ipcMain.handle('remote-handoff-saved-list', () => getRemoteHostStore().list());
ipcMain.handle('remote-handoff-saved-open', async (_event, id: string) => {
    const existing = remoteHostWindows.get(id);
    if (existing && !existing.isDestroyed()) {
        focusWindow(existing);
        return;
    }
    const label = getRemoteHostStore()
        .list()
        .find(h => h.id === id)?.label;
    trackRemoteHostWindow(id, await openHandoff(getRemoteHostStore().open(id), label));
});

// ── Launch target: this computer's Alma, a remembered host, or (client-only) only hosts ──
// See electron/remoteLaunch.ts. A host window is opened only after its host answered,
// so a launch never shows an empty window; an unreachable host falls back to the
// local window with a notice (or, client-only, to a dialog that can always leave).
let clientOnlyMode = false;
let apiServerReady = false;
const remoteHostWindows = new Map<string, BrowserWindow>();
const REMOTE_LAUNCH_PROBE_MS = 10_000;

function focusWindow(target: BrowserWindow): void {
    if (target.isMinimized()) target.restore();
    target.show();
    target.focus();
}

function readStoredSettingsJson(): string | null {
    if (apiServerReady) {
        try {
            return databaseService.getSettings()?.settingsData ?? null;
        } catch {
            // Fall through to a direct read.
        }
    }
    return readSettingsJsonDirect(settingsDbPath(app.getPath('userData')));
}

function readRemoteLaunch(): RemoteLaunchSettings {
    return remoteLaunchFromSettingsJson(readStoredSettingsJson());
}

function launchCopy() {
    return remoteLaunchCopy(languageFromSettingsJson(readStoredSettingsJson()) || app.getLocale());
}

let lastNotedWindow: string | null = null;
function saveRemoteLaunch(patch: Partial<RemoteLaunchSettings>): void {
    if (apiServerReady && apiServer) {
        void apiServer.patchRemoteLaunch(patch).catch(error => console.warn('[RemoteLaunch] save failed:', error));
    } else {
        // Client-only: a small write to an existing settings row; never creates a database.
        patchRemoteLaunchDirect(settingsDbPath(app.getPath('userData')), patch);
    }
}

/** Remembers which window the user is in, so the next launch / Dock click reopens it. */
function noteFocusedWindow(kind: 'local' | 'remote', hostId?: string): void {
    if (isIntentionalQuit) return; // windows closing on quit move focus around
    if (kind === 'local' && clientOnlyMode) return;
    const key = kind === 'remote' ? `remote:${hostId}` : 'local';
    if (key === lastNotedWindow) return;
    lastNotedWindow = key;
    saveRemoteLaunch(kind === 'remote' ? { lastWindow: 'remote', lastHostId: hostId ?? null } : { lastWindow: 'local' });
}

function trackRemoteHostWindow(hostId: string, target: BrowserWindow): void {
    remoteHostWindows.set(hostId, target);
    target.on('focus', () => noteFocusedWindow('remote', hostId));
    target.once('closed', () => {
        if (remoteHostWindows.get(hostId) === target) remoteHostWindows.delete(hostId);
    });
    noteFocusedWindow('remote', hostId);
}

/** Proves the host's Alma answers through its pairing link before a window is shown for it. */
async function probeRemoteHost(link: string): Promise<void> {
    const tunnel = makeHostTunnel(link, 'launch');
    try {
        const res = await withTimeout(tunnel.fetch('/api/health', { signal: AbortSignal.timeout(REMOTE_LAUNCH_PROBE_MS) }), REMOTE_LAUNCH_PROBE_MS);
        if (!res.ok) throw new Error(`The host answered ${res.status}`);
    } finally {
        tunnel.close();
    }
}

/** Opens (or focuses) a remembered host's window, only once the host is reachable. */
async function openRemoteHost(hostId: string): Promise<void> {
    const existing = remoteHostWindows.get(hostId);
    if (existing && !existing.isDestroyed()) {
        focusWindow(existing);
        return;
    }
    const store = getRemoteHostStore();
    const label = store.list().find(h => h.id === hostId)?.label;
    const link = store.link(hostId);
    await probeRemoteHost(link);
    store.open(hostId);
    trackRemoteHostWindow(hostId, await openHandoff(link, label));
}

interface RemoteLaunchNotice {
    hostId: string;
    host: string;
    error: string;
}
let pendingRemoteLaunchNotice: RemoteLaunchNotice | null = null;
let remoteLaunchNoticeListening = false;
function showRemoteLaunchNotice(notice: RemoteLaunchNotice): void {
    if (remoteLaunchNoticeListening && win && !win.isDestroyed()) {
        pendingRemoteLaunchNotice = null;
        win.webContents.send('remote-launch-failed', notice);
    } else {
        pendingRemoteLaunchNotice = notice;
    }
}
ipcMain.handle('remote-launch-pending-notice', () => {
    remoteLaunchNoticeListening = true;
    const notice = pendingRemoteLaunchNotice;
    pendingRemoteLaunchNotice = null;
    return notice;
});
ipcMain.handle('remote-launch-retry', (_event, hostId: string) => openRemoteHost(hostId));
ipcMain.handle('remote-launch-state', () => ({ clientOnly: clientOnlyMode }));
ipcMain.handle('remote-launch-relaunch', () => relaunchAlma(process.argv.slice(1)));

function relaunchAlma(args: string[]): void {
    noteQuitReason('relaunch:remote-launch');
    app.relaunch({ args });
    app.quit();
}

/** Leaves client-only mode for good: the setting goes off and Alma restarts with its own backend. */
function runAlmaLocally(): void {
    patchRemoteLaunchDirect(settingsDbPath(app.getPath('userData')), { clientOnly: false });
    relaunchAlma(process.argv.slice(1).filter(arg => arg !== CLIENT_ONLY_FLAG));
}

async function showLocalWindow(): Promise<void> {
    if (win && !win.isDestroyed()) {
        focusWindow(win);
        return;
    }
    await createWindow();
}

/** A pairing link the user copied, remembered as a host (client-only setup without the local Settings). */
function hostFromClipboard(): string | null {
    const link = clipboard.readText().trim();
    const store = getRemoteHostStore();
    if (!parseRemoteHandoffPairing(link) || !store.canRemember()) return null;
    return store.remember(link).id;
}

/** Native host picker; null when cancelled. */
async function pickHost(message: string, includeLocal: boolean): Promise<string | 'local' | null> {
    const copy = launchCopy();
    const hosts = getRemoteHostStore().list().slice(0, 8);
    const buttons = [...hosts.map(h => h.label), ...(includeLocal ? [copy.thisComputer] : []), copy.cancel];
    const { response } = await dialog.showMessageBox({ type: 'question', title: copy.askTitle, message, buttons, cancelId: buttons.length - 1, defaultId: 0 });
    if (response < hosts.length) return hosts[response].id;
    if (includeLocal && response === hosts.length) return 'local';
    return null;
}

/**
 * Client-only: keep trying hosts until one opens, the user chooses to run Alma
 * locally, or quits. Never a dead end — every dialog can leave client-only mode.
 */
async function connectClientOnly(firstHostId: string | null, firstError?: string): Promise<void> {
    let hostId = firstHostId;
    let error = firstError;
    for (;;) {
        const copy = launchCopy();
        if (hostId && !error) {
            try {
                await openRemoteHost(hostId);
                return;
            } catch (err) {
                error = err instanceof Error ? err.message : String(err);
            }
        }
        const hosts = getRemoteHostStore().list();
        const clipboardOk = !!parseRemoteHandoffPairing(clipboard.readText().trim()) && getRemoteHostStore().canRemember();
        const label = hosts.find(h => h.id === hostId)?.label;
        const actions: Array<{ label: string; run: () => Promise<'retry' | 'done'> | 'retry' | 'done' }> = [];
        if (hostId) actions.push({ label: copy.retry, run: () => 'retry' });
        if (hosts.length > (hostId ? 1 : 0))
            actions.push({
                label: copy.otherHost,
                run: async (): Promise<'retry'> => {
                    const picked = await pickHost(copy.chooseHost, false);
                    if (picked && picked !== 'local') hostId = picked;
                    return 'retry';
                },
            });
        if (clipboardOk)
            actions.push({
                label: copy.useClipboardLink,
                run: () => {
                    hostId = hostFromClipboard() ?? hostId;
                    return 'retry';
                },
            });
        actions.push({
            label: copy.runLocally,
            run: () => {
                runAlmaLocally();
                return 'done';
            },
        });
        actions.push({
            label: copy.quit,
            run: () => {
                noteQuitReason('remote-launch-notice:quit');
                app.quit();
                return 'done';
            },
        });
        const { response } = await dialog.showMessageBox({
            type: hostId ? 'warning' : 'info',
            title: 'Alma',
            message: hostId ? copy.cannotReach(label ?? hostId) : copy.noHostMessage,
            detail: hostId ? `${error ?? ''}\n\n${copy.clientOnlyDetail}`.trim() : copy.noHostDetail,
            buttons: actions.map(a => a.label),
            defaultId: 0,
            cancelId: actions.length - 1,
            noLink: true,
        });
        if ((await actions[response].run()) === 'done') return;
        error = undefined;
    }
}

let launching: Promise<void> | null = null;
/** What opens on launch, and on a Dock click / second launch with no window open. */
function openLaunchTarget(): Promise<void> {
    if (launching) return launching;
    launching = (async () => {
        const settings = readRemoteLaunch();
        const store = getRemoteHostStore();
        const hosts = store.list().map(h => ({ id: h.id, label: h.label }));
        const target = decideLaunchTarget(settings, hosts, clientOnlyMode);
        if (clientOnlyMode) {
            await connectClientOnly(target.kind === 'remote' ? target.hostId : null);
            return;
        }
        let hostId: string | null = null;
        if (target.kind === 'remote') hostId = target.hostId;
        else if (target.kind === 'ask') {
            const picked = await pickHost(launchCopy().askMessage, true);
            if (picked && picked !== 'local') hostId = picked;
        }
        if (!hostId) {
            await showLocalWindow();
            return;
        }
        try {
            await openRemoteHost(hostId);
        } catch (err) {
            const error = err instanceof Error ? err.message : String(err);
            console.warn(`[RemoteLaunch] ${hostId} unreachable, opening this computer's Alma:`, error);
            await showLocalWindow();
            showRemoteLaunchNotice({ hostId, host: hosts.find(h => h.id === hostId)?.label ?? hostId, error });
        }
    })().finally(() => {
        launching = null;
    });
    return launching;
}

/** Client-only menu: the remembered hosts, and the way back to running Alma locally. */
function installClientOnlyMenu(): void {
    const copy = launchCopy();
    const hostItems: MenuItemConstructorOptions[] = getRemoteHostStore()
        .list()
        .map(h => ({ label: h.label, click: () => void connectClientOnly(h.id) }));
    const hostsMenu: MenuItemConstructorOptions = {
        label: copy.hostsMenu,
        submenu: [...hostItems, ...(hostItems.length ? [{ type: 'separator' as const }] : []), { label: copy.runLocally, click: runAlmaLocally }],
    };
    const template: MenuItemConstructorOptions[] =
        process.platform === 'darwin'
            ? [{ role: 'appMenu' }, { role: 'editMenu' }, { role: 'viewMenu' }, hostsMenu, { role: 'windowMenu' }]
            : [{ role: 'fileMenu' }, { role: 'editMenu' }, { role: 'viewMenu' }, hostsMenu];
    Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}
ipcMain.handle('remote-handoff-saved-forget', (_event, id: string) => {
    herdrRemoteForget(id);
    getRemoteHostStore().forget(id);
});

// herdr on remembered computers (electron/herdr-remote): the same list of
// hosts as the handoff window, each reached LAN-direct or through the relay.
configureHerdrRemote({
    resolveLink: id => getRemoteHostStore().link(id),
    dataDir: app.getPath('userData'),
    onStatus: (id, status) => {
        for (const win of BrowserWindow.getAllWindows()) {
            if (!win.isDestroyed()) win.webContents.send('herdr-remote-status', { id, status });
        }
    },
});
ipcMain.handle('herdr-remote-info', () => {
    const store = getRemoteHostStore();
    return { token: herdrRemoteToken(), canRemember: store.canRemember(), hosts: store.list() };
});
ipcMain.handle('herdr-remote-add', async (_event, pairingLink: string, label?: string) => {
    // Prove the link reaches an Alma with herdr before keeping it.
    const tunnel = makeHostTunnel(pairingLink, 'new');
    try {
        const res = await tunnel.fetch('/api/herdr/info', { signal: AbortSignal.timeout(30_000) });
        const info = (await res.json().catch(() => null)) as { online?: unknown; host?: unknown } | null;
        if (!res.ok || typeof info?.online !== 'boolean') throw new Error('That computer’s Alma is too old for agents. Update it first.');
        const host = getRemoteHostStore().remember(pairingLink, label?.trim() || (typeof info.host === 'string' ? info.host : undefined));
        return host;
    } finally {
        tunnel.close();
    }
});
ipcMain.handle('herdr-remote-rename', (_event, id: string, label: string) => getRemoteHostStore().rename(id, label));
ipcMain.handle('herdr-remote-forget', (_event, id: string) => {
    herdrRemoteForget(id);
    getRemoteHostStore().forget(id);
});
ipcMain.handle('herdr-remote-connect', (_event, id: string) => herdrRemoteConnect(id));
ipcMain.handle('herdr-remote-status', (_event, id: string) => herdrRemoteStatus(id));
ipcMain.handle('herdr-remote-reconnect', (_event, id: string) => herdrRemoteReconnect(id));
ipcMain.on('herdr-alert', (_event, alert: HerdrDesktopAlert) => showHerdrAlert(alert));
ipcMain.on('herdr-badge', (event, count: number) => setHerdrBadge(event.sender, count));

setSettingsOpener(openSettingsWindow);

ipcMain.handle('settings-window-open', (_, initialTab?: string) => {
    return openSettingsWindow(initialTab);
});

// Allow renderer to fetch the initial tab when React is ready. Do NOT
// clear here: StrictMode double-invokes the renderer's effect, and the
// second read otherwise gets null. The settings window's `closed` listener
// nulls this, which is the right lifetime.
ipcMain.handle('settings-window-is-open', () => !!settingsWin && !settingsWin.isDestroyed());

ipcMain.handle('settings-window-get-initial-tab', () => {
    return pendingSettingsTab;
});

ipcMain.handle('settings-window-close', () => {
    if (settingsWin && !settingsWin.isDestroyed()) {
        settingsWin.close();
    }
});

ipcMain.handle('settings-navigate-to-thread', (_, threadId: string) => {
    // Close settings window
    if (settingsWin && !settingsWin.isDestroyed()) {
        settingsWin.close();
    }

    // Show or focus main window and navigate to thread
    if (win && !win.isDestroyed()) {
        if (win.isMinimized()) {
            win.restore();
        }
        win.show();
        win.focus();
        win.webContents.send('navigate-to-thread', threadId);
        return 'navigated';
    }
    return 'failed';
});

// Prompt app runner window management
ipcMain.handle('prompt-app-runner-open', async (_, promptApp: unknown) => {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    const appData = promptApp as { id: string; name: string; windowWidth?: number | null; windowHeight?: number | null };

    // Generate unique window ID to allow multiple instances of the same prompt app
    const windowId = `${appData.id}-${Date.now()}`;

    // Use stored window size or defaults
    const windowWidth = appData.windowWidth || 520;
    const windowHeight = appData.windowHeight || 680;

    const isMacPromptApp = process.platform === 'darwin';

    const promptAppWin = new BrowserWindow({
        width: windowWidth,
        height: windowHeight,
        minWidth: 400,
        minHeight: 500,
        title: appData.name || 'Prompt App',
        transparent: isMacPromptApp,
        backgroundColor: isMacPromptApp ? undefined : '#1a1a2e',
        // On macOS, show immediately so electron-liquid-glass's addView()
        // attaches to an on-screen NSWindow and the rounded corners stick.
        show: isMacPromptApp,
        paintWhenInitiallyHidden: !isMacPromptApp,
        resizable: true,
        autoHideMenuBar: true,
        titleBarStyle: isMacPromptApp ? 'hiddenInset' : 'hidden',
        trafficLightPosition: isMacPromptApp ? { x: -100, y: -100 } : undefined,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    if (!isMacPromptApp) {
        promptAppWin.once('ready-to-show', () => {
            if (!promptAppWin.isDestroyed()) promptAppWin.show();
        });
    }

    // Store the prompt app keyed by webContentsId for the renderer to fetch
    const webContentsId = promptAppWin.webContents.id;
    pendingPromptApps.set(webContentsId, promptApp);

    promptAppRunnerWindows.set(windowId, promptAppWin);

    // Load prompt app runner page
    if (VITE_DEV_SERVER_URL) {
        promptAppWin.loadURL(VITE_DEV_SERVER_URL + '/prompt-app-runner.html');
    } else {
        promptAppWin.loadFile(path.join(RENDERER_DIST, 'prompt-app-runner.html'));
    }

    // Apply liquid glass effect after page loads
    promptAppWin.webContents.once('did-finish-load', () => {
        if (promptAppWin && !promptAppWin.isDestroyed()) {
            applyLiquidGlassEffect(promptAppWin);
        }
    });

    // Clean up reference when window is closed
    promptAppWin.on('closed', () => {
        promptAppRunnerWindows.delete(windowId);
        pendingPromptApps.delete(webContentsId);
    });

    // Setup context menu for text selection
    setupContextMenu(promptAppWin);

    return 'opened';
});

ipcMain.handle('prompt-app-runner-get-prompt-app', event => {
    const webContentsId = event.sender.id;
    const app = pendingPromptApps.get(webContentsId);
    return app || null;
});

ipcMain.handle('prompt-app-runner-close', event => {
    const webContents = event.sender;
    const promptAppWin = BrowserWindow.fromWebContents(webContents);
    if (promptAppWin && !promptAppWin.isDestroyed()) {
        promptAppWin.close();
    }
});

ipcMain.handle('prompt-app-runner-navigate-to-thread', (_, threadId: string) => {
    // Show or focus main window and navigate to thread (keep runner window open)
    if (win && !win.isDestroyed()) {
        if (win.isMinimized()) {
            win.restore();
        }
        win.show();
        win.focus();
        win.webContents.send('navigate-to-thread', threadId);
        return 'navigated';
    }
    return 'failed';
});

// Save prompt app window size
ipcMain.handle('prompt-app-save-window-size', async (_, promptAppId: string, width: number, height: number) => {
    try {
        await apiServer?.updatePromptAppWindowSize(promptAppId, width, height);
        return true;
    } catch (error) {
        console.error('Failed to save prompt app window size:', error);
        return false;
    }
});

// Quick chat window management
async function createQuickChatWindow() {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    if (quickChatWin && !quickChatWin.isDestroyed()) {
        quickChatWin.focus();
        return;
    }

    const primaryDisplay = screen.getPrimaryDisplay();
    const { width: screenWidth, height: screenHeight } = primaryDisplay.workAreaSize;

    // Load saved window state or use defaults
    const savedState = loadQuickChatWindowState();
    const windowWidth = savedState?.width ?? 600;
    const windowHeight = savedState?.height ?? 400;

    // Position near bottom of screen (50px from bottom)
    const x = Math.round((screenWidth - windowWidth) / 2);
    const y = screenHeight - windowHeight - 50;

    const isMacQuickChat = process.platform === 'darwin';

    quickChatWin = new BrowserWindow({
        width: windowWidth,
        height: windowHeight,
        x,
        y,
        resizable: true,
        movable: true,
        minimizable: false,
        maximizable: false,
        closable: true,
        alwaysOnTop: true,
        skipTaskbar: true,
        frame: false,
        transparent: isMacQuickChat,
        backgroundColor: isMacQuickChat ? undefined : '#1a1a2e',
        hasShadow: true,
        roundedCorners: true,
        fullscreenable: false,
        type: isMacQuickChat ? 'panel' : undefined,
        // Prevents focus stealing on macOS and Windows
        focusable: true,
        show: false, // Don't show immediately
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    // Load the quick chat page
    if (VITE_DEV_SERVER_URL) {
        quickChatWin.loadURL(VITE_DEV_SERVER_URL + '#/quick-chat');
    } else {
        quickChatWin.loadFile(path.join(RENDERER_DIST, 'index.html'), {
            hash: '#/quick-chat',
        });
    }

    // Show window after load to prevent flashing. Capture the frontmost
    // app FIRST (while it's still the user's app) before show() steals
    // focus — otherwise the chip stays empty on first-open.
    quickChatWin.once('ready-to-show', async () => {
        if (!quickChatWin || quickChatWin.isDestroyed()) return;
        try {
            await kickoffQuickChatCapture();
        } catch {
            /* non-fatal */
        }
        if (!quickChatWin || quickChatWin.isDestroyed()) return;
        quickChatWin.show();
        quickChatWin.webContents.send('quick-chat-focus-input');
    });

    // Note: blur handling is controlled by the renderer process based on settings
    // (settings.general.quickChatHideOnBlur). Do not add a blur handler here.

    // Save window state before closing
    quickChatWin.on('close', () => {
        if (quickChatWin && !quickChatWin.isDestroyed()) {
            saveQuickChatWindowState(quickChatWin);
        }
    });

    // Clean up reference when window is closed
    quickChatWin.on('closed', () => {
        quickChatWin = null;
    });

    // Open DevTools in development mode
    // if (VITE_DEV_SERVER_URL) {
    //     quickChatWin.webContents.openDevTools({ mode: 'detach' });
    // }

    // Debug: log when navigation completes
    quickChatWin.webContents.on('did-finish-load', () => {
        console.log('Quick chat window finished loading');
    });

    quickChatWin.webContents.on('did-fail-load', (_event, errorCode, errorDescription) => {
        console.error('Quick chat window failed to load:', errorCode, errorDescription);
    });

    // Setup context menu for text selection
    setupContextMenu(quickChatWin);
}

// ── QuickChat Hummingbird pre-warm capture ─────────────────────────────
//
// Mirror LittleBird Hummingbird's model: the moment QuickChat appears,
// synchronously capture frontmost-app metadata (before the window steals
// focus!) and asynchronously walk its AX tree. Both results are pushed to
// the renderer via IPC. The renderer caches them; at send time the
// pre-warmed context is shipped through the WebSocket alongside the user's
// message. This makes the send path zero-cost — no spawn, no wait.

let lastQuickChatFront: FrontAppContext | null = null;
let lastQuickChatTraversal: TraversalResult | null = null;
let lastQuickChatAppIconDataUrl: string | null = null;
let quickChatCaptureSeq = 0;

// Icon cache: bundle path → data URL. App bundles rarely move, so path is
// a fine cache key and values live for the app's lifetime.
const APP_ICON_CACHE = new Map<string, string>();
const APP_ICON_CACHE_MAX = 32;

async function fetchAppIcon(appPath: string | null): Promise<string | null> {
    if (!appPath) return null;
    const cached = APP_ICON_CACHE.get(appPath);
    if (cached) return cached;
    try {
        const nativeImage = await app.getFileIcon(appPath, { size: 'normal' });
        const dataUrl = nativeImage.toDataURL();
        if (APP_ICON_CACHE.size >= APP_ICON_CACHE_MAX) {
            const first = APP_ICON_CACHE.keys().next().value;
            if (first) APP_ICON_CACHE.delete(first);
        }
        APP_ICON_CACHE.set(appPath, dataUrl);
        return dataUrl;
    } catch (err) {
        console.warn('[QuickChat] getFileIcon failed for', appPath, err);
        return null;
    }
}

// Only guard against the exact bundleIds / app names we know Alma
// actually ships as. A loose `/electron/i` match here was overeager and
// would drop captures any time the user's frontmost happened to be
// another Electron app.
const OWN_APP_BUNDLE_IDS = new Set([
    'com.yetone.alma', // packaged
    'com.github.Electron', // dev mode (electron-prebuilt default)
    'com.electron.electron', // dev mode alt
]);

function isOwnApp(ctx: FrontAppContext | null): boolean {
    if (!ctx) return false;
    if (ctx.bundleId && OWN_APP_BUNDLE_IDS.has(ctx.bundleId)) return true;
    if (ctx.pid != null && ctx.pid === process.pid) return true;
    if (ctx.appName && /^alma$/i.test(ctx.appName)) return true;
    return false;
}

async function kickoffQuickChatCapture(): Promise<void> {
    if (process.platform !== 'darwin') return;
    const seq = ++quickChatCaptureSeq;

    let front: FrontAppContext | null = null;
    try {
        front = await getFrontAppContext({ timeoutMs: 250 });
    } catch (err) {
        console.error('[QuickChat] front-app capture failed:', err);
    }

    // A newer capture has superseded us — drop this result on the floor.
    if (seq !== quickChatCaptureSeq) return;

    if (isOwnApp(front)) {
        // Don't capture ourselves. Reset cache.
        lastQuickChatFront = null;
        lastQuickChatTraversal = null;
        lastQuickChatAppIconDataUrl = null;
        if (quickChatWin && !quickChatWin.isDestroyed()) {
            try {
                quickChatWin.webContents.send('quick-chat:front-app-context', null);
            } catch {
                /* window gone */
            }
        }
        return;
    }

    lastQuickChatFront = front;
    lastQuickChatTraversal = null;

    // Fire the icon fetch in parallel with the upcoming traverseApp.
    // When it resolves we push a refresh so the chip populates seamlessly.
    const iconP = fetchAppIcon(front?.appPath ?? null);
    iconP.then(icon => {
        if (seq !== quickChatCaptureSeq) return;
        lastQuickChatAppIconDataUrl = icon;
        if (quickChatWin && !quickChatWin.isDestroyed() && icon) {
            try {
                quickChatWin.webContents.send('quick-chat:app-icon', { pid: front?.pid ?? null, dataUrl: icon });
            } catch {
                /* window gone */
            }
        }
    });

    if (quickChatWin && !quickChatWin.isDestroyed()) {
        try {
            quickChatWin.webContents.send('quick-chat:front-app-context', front);
        } catch {
            /* window gone */
        }
    }

    if (!front?.pid) return;

    const pid = front.pid;
    traverseApp(pid, {
        timeoutMs: 1000,
        maxChars: 5000,
        bundleId: front.bundleId,
        url: front.url,
    })
        .then(result => {
            if (seq !== quickChatCaptureSeq) return;
            lastQuickChatTraversal = result;
            if (quickChatWin && !quickChatWin.isDestroyed() && result) {
                try {
                    quickChatWin.webContents.send('quick-chat:traversed-content', result);
                } catch {
                    /* window gone */
                }
            }
        })
        .catch(err => console.error('[QuickChat] traverseApp failed:', err));
}

export function getQuickChatPrewarmedContext(): {
    front: FrontAppContext | null;
    traversal: TraversalResult | null;
    appIconDataUrl: string | null;
} {
    return {
        front: lastQuickChatFront,
        traversal: lastQuickChatTraversal,
        appIconDataUrl: lastQuickChatAppIconDataUrl,
    };
}

/**
 * Show the QuickChat window with Hummingbird-style pre-warm capture.
 * Critically, we AWAIT the front-app capture before calling show(). Firing
 * it without awaiting was the bug that kept the chip empty — `show()`
 * would steal focus on the same tick and the Swift probe, which reads
 * NSWorkspace.frontmostApplication, would then see Alma itself.
 *
 * The traversal part still runs async inside kickoff so we don't block
 * for more than the ~50-100ms front-app read.
 */
export async function showQuickChatWindow(opts?: { focus?: boolean }): Promise<void> {
    await kickoffQuickChatCapture();

    if (!quickChatWin || quickChatWin.isDestroyed()) {
        createQuickChatWindow();
        return;
    }
    quickChatWin.show();
    if (opts?.focus !== false) {
        quickChatWin.focus();
        quickChatWin.webContents.send('quick-chat-focus-input');
    }
}

// Quick chat window IPC handlers
ipcMain.handle('quick-chat-window-toggle', async () => {
    if (quickChatWin && !quickChatWin.isDestroyed()) {
        if (quickChatWin.isVisible()) {
            quickChatWin.hide();
            return 'hidden';
        } else {
            await showQuickChatWindow();
            return 'shown';
        }
    } else {
        // First-time creation — ready-to-show in createQuickChatWindow
        // handles the pre-warm capture (synchronously, before show()).
        createQuickChatWindow();
        return 'created';
    }
});

// Read-only cache lookup. This is what renderer calls on mount to catch
// up with a capture that fired before it subscribed — re-capturing here
// would be wrong because by now Alma itself is frontmost.
ipcMain.handle('quick-chat:get-cached-context', async () => {
    return {
        front: lastQuickChatFront,
        traversal: lastQuickChatTraversal,
        appIconDataUrl: lastQuickChatAppIconDataUrl,
    };
});

// Explicit re-capture (future "refresh" button). Re-captures NOW and is
// expected to return Alma-as-frontmost results — callers should be aware.
ipcMain.handle('quick-chat:recapture-context', async () => {
    await kickoffQuickChatCapture();
    return {
        front: lastQuickChatFront,
        traversal: lastQuickChatTraversal,
        appIconDataUrl: lastQuickChatAppIconDataUrl,
    };
});

// Renderer-initiated traverseApp (used when the renderer receives an
// updated front-app context from a re-trigger). Returns result via push.
ipcMain.handle('quick-chat:traverse-app', async (_event, pid: number) => {
    if (!Number.isFinite(pid) || pid <= 0) return null;
    // Reuse the last-captured front-app so the parser dispatch picks the
    // right specialized extractor (same pid → same bundleId/url).
    const bundleId = lastQuickChatFront?.pid === pid ? lastQuickChatFront.bundleId : null;
    const url = lastQuickChatFront?.pid === pid ? lastQuickChatFront.url : null;
    const result = await traverseApp(pid, { timeoutMs: 1000, maxChars: 5000, bundleId, url });
    lastQuickChatTraversal = result;
    return result;
});

// Renderer-initiated synchronous front-app capture (fallback path for
// when pre-warm was skipped — shouldn't be needed on the send path).
ipcMain.handle('quick-chat:get-front-app-context', async () => {
    const front = await getFrontAppContext({ timeoutMs: 250 });
    if (isOwnApp(front)) return null;
    return front;
});

ipcMain.handle('quick-chat-window-close', () => {
    if (quickChatWin && !quickChatWin.isDestroyed()) {
        quickChatWin.close();
    }
});

ipcMain.handle('quick-chat-window-hide', () => {
    if (quickChatWin && !quickChatWin.isDestroyed()) {
        quickChatWin.hide();
        return 'hidden';
    }
    return 'not_found';
});

// ── Accessibility permission flow (Permiso-style) ───────────────────────
//
// The whole reason this exists: Electron only triggers macOS's standard
// AX permission prompt when systemPreferences.isTrustedAccessibilityClient
// is called from THIS bundled app's main process — and even then, the
// prompt is generic. Permiso showed there's a much nicer UX: open the
// Settings deeplink, float a small overlay next to the System Settings
// window, and let the user DRAG the app icon directly into the
// Accessibility list. We replicate that.

const PERMISSION_OVERLAY_SIZE = { width: 520, height: 76 };
// Vertical gap between the Settings window's bottom edge and the overlay.
// The overlay card has a 6px transparent inset on every side (shadow room),
// so the visible gap is this + 6.
const PERMISSION_OVERLAY_GAP = 6;

/**
 * The overlay is a single-instance window; the `key` arg tells the renderer
 * (via URL hash query) whether to render the AX drag-row or the SR
 * toggle-arrow guidance. Main doesn't need to remember the key — the
 * renderer is the only place it matters.
 */
async function createPermissionOverlayWindow(sourceFrame?: Electron.Rectangle, key: PermissionKey = 'accessibility'): Promise<BrowserWindow> {
    if (permissionOverlayWin && !permissionOverlayWin.isDestroyed()) {
        permissionOverlayWin.show();
        return permissionOverlayWin;
    }
    await app.whenReady();

    // If we have a source frame, spawn the window AT that frame so the
    // launch animation can grow/move from it. Otherwise spawn at the
    // eventual final size off-screen and the tracker will reposition.
    const initial: Electron.Rectangle = sourceFrame ?? {
        x: 100,
        y: 100,
        width: PERMISSION_OVERLAY_SIZE.width,
        height: PERMISSION_OVERLAY_SIZE.height,
    };

    permissionOverlayWin = new BrowserWindow({
        width: Math.max(40, Math.round(initial.width)),
        height: Math.max(20, Math.round(initial.height)),
        x: Math.round(initial.x),
        y: Math.round(initial.y),
        resizable: false,
        movable: false,
        minimizable: false,
        maximizable: false,
        closable: true,
        alwaysOnTop: true,
        skipTaskbar: true,
        frame: false,
        transparent: true,
        backgroundColor: '#00000000',
        hasShadow: true,
        roundedCorners: true,
        fullscreenable: false,
        focusable: false, // matches Permiso's PassiveOverlayPanel (canBecomeKey=false)
        type: process.platform === 'darwin' ? 'panel' : undefined,
        show: false,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    // Hold opacity at the Permiso initial value until the launch animation
    // promotes it to 1.0. Even without an animation we want a clean fade-in.
    if (sourceFrame) {
        try {
            permissionOverlayWin.setOpacity(0.9);
        } catch {
            /* setOpacity unsupported on some Linux WMs */
        }
    }

    if (process.platform === 'darwin') {
        // Float across all spaces / fullscreen apps so we follow the user
        // even if Settings is on a different Space. 'floating' is enough to
        // stay above System Settings (a normal-level window) — the previous
        // 'screen-saver' level parked the overlay above literally everything
        // on screen, which looked broken whenever positioning failed.
        // `skipTransformProcessType`: see pip/pipStack.ts — the default flips
        // Alma to a UIElement app and leaves ghost Dock tiles behind.
        permissionOverlayWin.setVisibleOnAllWorkspaces(true, { visibleOnFullScreen: true, skipTransformProcessType: true });
        permissionOverlayWin.setAlwaysOnTop(true, 'floating');
    }

    const overlayHash = `#/permission-overlay?key=${encodeURIComponent(key)}`;
    if (VITE_DEV_SERVER_URL) {
        permissionOverlayWin.loadURL(VITE_DEV_SERVER_URL + overlayHash);
    } else {
        permissionOverlayWin.loadFile(path.join(RENDERER_DIST, 'index.html'), { hash: overlayHash });
    }

    permissionOverlayWin.once('ready-to-show', () => {
        if (!permissionOverlayWin || permissionOverlayWin.isDestroyed()) return;
        // Only show immediately when we were spawned at a real source rect
        // (the launch animation needs a visible window to fly). Otherwise
        // stay hidden until the tracker has anchored us to System Settings —
        // flashing the overlay at a bogus position was the old behavior's
        // most visible bug.
        if (sourceFrame) {
            permissionOverlayWin.showInactive(); // don't steal focus from System Settings
        }
    });

    permissionOverlayWin.on('closed', () => {
        permissionOverlayWin = null;
        stopPermissionOverlayTracking();
    });

    // Pipe live status into the overlay so it can swap to a success state
    // and auto-close. Both channels: legacy AX-only stream (the existing
    // overlay already subscribes) + the unified one (which the SR variant
    // and any future variants use).
    const offAx = pipeStatusToWindow(permissionOverlayWin, 'accessibility:status-changed');
    const offAll = pipePermissionsToWindow(permissionOverlayWin);
    permissionOverlayDisposers.push(offAx, offAll);

    return permissionOverlayWin;
}

/**
 * Compute the overlay's eventual anchor frame: hanging just below the
 * System Settings window's bottom edge, horizontally centered on it —
 * "attached" to the settings dialog, covering none of its content (the
 * permission list's +/− buttons live at the bottom of the pane).
 *
 * The locator emits CG top-left-origin global coordinates, which is the
 * same space Electron's setBounds uses — no conversion.
 *
 * Returns null when System Settings isn't locatable (yet).
 */
async function computeOverlayTargetFrame(): Promise<Electron.Rectangle | null> {
    const frame = await findSystemSettingsWindow(250);
    if (!frame) return null;
    const { width: W, height: H } = PERMISSION_OVERLAY_SIZE;
    let x = Math.round(frame.x + (frame.width - W) / 2);
    let y = Math.round(frame.y + frame.height + PERMISSION_OVERLAY_GAP);

    // Keep the overlay on the display Settings lives on. If there's no room
    // below the window (Settings dragged to the screen bottom), tuck the
    // overlay up so it overlaps the window's bottom edge instead of falling
    // off-screen / onto the Dock.
    try {
        const wa = screen.getDisplayMatching({
            x: Math.round(frame.x),
            y: Math.round(frame.y),
            width: Math.max(1, Math.round(frame.width)),
            height: Math.max(1, Math.round(frame.height)),
        }).workArea;
        x = Math.min(Math.max(x, wa.x + 4), wa.x + wa.width - W - 4);
        y = Math.min(y, wa.y + wa.height - H - 4);
    } catch {
        /* screen API unavailable mid-shutdown — use unclamped position */
    }

    return { x, y, width: W, height: H };
}

/**
 * Permiso's launch animation: critically-damped spring on size+opacity,
 * bezier-curved center-point path with a "lift" arc. We tick at 60fps via
 * setInterval (Electron lacks CADisplayLink). Target updates are honoured
 * mid-flight (in case the user drags System Settings).
 */
function animateOverlayLaunch(win: BrowserWindow, source: Electron.Rectangle, initialTarget: Electron.Rectangle): { stop: () => void } {
    // Permiso uses 0.72s for both response and total duration — critically
    // damped spring closed-form approaches the target asymptotically; we
    // hard-cut at 0.72s for crispness.
    const RESPONSE_S = 0.72;
    const omega = (2 * Math.PI) / RESPONSE_S;
    const startMs = Date.now();
    let target = { ...initialTarget };
    let stopped = false;

    const updateTarget = (next: Electron.Rectangle) => {
        target = { ...next };
    };

    const step = () => {
        if (stopped || !win || win.isDestroyed()) return;
        const elapsedSec = (Date.now() - startMs) / 1000;
        if (elapsedSec >= RESPONSE_S) {
            try {
                win.setBounds(target, false);
                win.setOpacity(1);
            } catch {
                /* ignore */
            }
            stop();
            return;
        }

        // Critically-damped spring closed-form: 1 - e^(-ωt)*(1 + ωt)
        const t = elapsedSec;
        let progress = 1 - Math.exp(-omega * t) * (1 + omega * t);
        if (progress < 0) progress = 0;
        if (progress > 1) progress = 1;

        // Size lerp
        const w = source.width + (target.width - source.width) * progress;
        const h = source.height + (target.height - source.height) * progress;

        // Curved bezier path through a midpoint lifted "above" both endpoints.
        // Electron screen coords have origin top-left so "lift up" = SUBTRACT
        // from Y. Permiso uses bottom-left + ADD; we mirror by sign flip.
        const startCenter = { x: source.x + source.width / 2, y: source.y + source.height / 2 };
        const endCenter = { x: target.x + target.width / 2, y: target.y + target.height / 2 };
        const distance = Math.hypot(endCenter.x - startCenter.x, endCenter.y - startCenter.y);
        const lift = Math.min(140, Math.max(44, distance * 0.18));
        const midPoint = {
            x: (startCenter.x + endCenter.x) / 2,
            y: Math.min(startCenter.y, endCenter.y) - lift,
        };
        const inv = 1 - progress;
        const cx = inv * inv * startCenter.x + 2 * inv * progress * midPoint.x + progress * progress * endCenter.x;
        const cy = inv * inv * startCenter.y + 2 * inv * progress * midPoint.y + progress * progress * endCenter.y;

        try {
            win.setBounds(
                {
                    x: Math.round(cx - w / 2),
                    y: Math.round(cy - h / 2),
                    width: Math.round(w),
                    height: Math.round(h),
                },
                false
            );
            win.setOpacity(0.9 + 0.1 * progress);
        } catch {
            /* window may be mid-disposal */
        }
    };

    const timer: NodeJS.Timeout = setInterval(step, 16);
    const stop = () => {
        if (stopped) return;
        stopped = true;
        clearInterval(timer);
        permissionOverlayLaunchActive = false;
    };
    permissionOverlayLaunchActive = true;
    // Kick the first frame immediately so the user sees motion within ~1ms.
    setImmediate(step);

    return Object.assign(
        { stop },
        // Expose updateTarget on the controller so the tracker can hand off
        // late target updates while the animation is still in flight.
        { updateTarget } as unknown as { stop: () => void }
    );
}

function startPermissionOverlayTracking(): void {
    stopPermissionOverlayTracking();
    let lastFrame: { x: number; y: number; width: number; height: number } | null = null;
    let everFound = false;
    let consecutiveMisses = 0;
    let inFlight = false;
    const startedAt = Date.now();
    permissionOverlayTracker = setInterval(async () => {
        if (!permissionOverlayWin || permissionOverlayWin.isDestroyed()) {
            stopPermissionOverlayTracking();
            return;
        }
        // The locator is an external process — don't let slow calls stack.
        if (inFlight) return;
        inFlight = true;
        let target: Electron.Rectangle | null = null;
        try {
            target = await computeOverlayTargetFrame();
        } finally {
            inFlight = false;
        }
        if (!permissionOverlayWin || permissionOverlayWin.isDestroyed()) return;
        if (!target) {
            // System Settings gone (user closed it) → the overlay has no
            // anchor and no purpose; dismiss rather than float over random
            // windows. Grace period covers transient locator hiccups and
            // the app-launch delay right after the deeplink.
            consecutiveMisses += 1;
            const missGraceExceeded = everFound && consecutiveMisses >= 8; // ~2s
            const neverFoundTimeout = !everFound && Date.now() - startedAt > 20_000;
            if (missGraceExceeded || neverFoundTimeout) {
                closePermissionOverlay();
            }
            return;
        }
        consecutiveMisses = 0;
        everFound = true;

        // While the launch animation is still running, hand the new target
        // off to it instead of jumping the window — preserves the curve.
        if (permissionOverlayLaunchActive && permissionOverlayLaunchAnim) {
            (permissionOverlayLaunchAnim as { stop: () => void; updateTarget?: (r: Electron.Rectangle) => void }).updateTarget?.(target);
            return;
        }

        const moved =
            !lastFrame || lastFrame.x !== target.x || lastFrame.y !== target.y || lastFrame.width !== target.width || lastFrame.height !== target.height;
        lastFrame = target;
        try {
            if (moved) permissionOverlayWin.setBounds(target, false);
            // First successful anchor: reveal the (until-now hidden) window.
            if (!permissionOverlayWin.isVisible()) permissionOverlayWin.showInactive();
        } catch {
            /* window may have been disposed mid-call */
        }
    }, 250);
}

function stopPermissionOverlayTracking(): void {
    if (permissionOverlayTracker) {
        clearInterval(permissionOverlayTracker);
        permissionOverlayTracker = null;
    }
    if (permissionOverlayLaunchAnim) {
        try {
            permissionOverlayLaunchAnim.stop();
        } catch {
            /* ignore */
        }
        permissionOverlayLaunchAnim = null;
    }
    permissionOverlayLaunchActive = false;
    for (const d of permissionOverlayDisposers) {
        try {
            d();
        } catch {
            /* ignore */
        }
    }
    permissionOverlayDisposers = [];
}

function closePermissionOverlay(): void {
    stopPermissionOverlayTracking();
    if (permissionOverlayWin && !permissionOverlayWin.isDestroyed()) {
        permissionOverlayWin.close();
    }
    permissionOverlayWin = null;
}

const MORE_MENU_DEFAULT_SIZE = { width: 280, height: 440 };
const MORE_MENU_GAP = 6;
const MORE_MENU_CLOSE_DELAY_MS = 300;
// Must match SHADOW_PAD_BOTTOM and ARROW_HEIGHT in src/pages/MoreMenuWindow.tsx.
// Used to place the arrow tip (not the window bottom) above the trigger.
const MORE_MENU_ARROW_TIP_FROM_WINDOW_BOTTOM = 13 - 8 + 1;
let pendingMoreMenuExternalThreads = false;
let moreMenuFirstShown = false;
let moreMenuLoadPromise: Promise<void> | null = null;
let moreMenuCloseTimer: NodeJS.Timeout | null = null;
// Linux (Wayland) compositors ignore absolute positioning of top-level
// windows, so the separate popover BrowserWindow lands at screen center
// there. Render the menu inside the requesting window instead — same IPC
// surface, but `show-inapp`/`hide-inapp` drive an in-DOM popover.
// ALMA_FORCE_INAPP_MORE_MENU=1 exercises that path on any platform (dev/E2E).
// Windows joins Linux on the in-app path: the detached popover is a
// transparent window shown with showInactive(), and transparent windows
// displayed without activation are notoriously unreliable on Windows — user
// recording: the ··· button flips to its open state (main broadcast fired,
// showInactive() ran) but no menu is anywhere on screen, so Settings was
// unreachable. The in-app menu renders inside the main window and has been
// the Linux path for months.
const USE_INAPP_MORE_MENU = process.platform === 'linux' || process.platform === 'win32' || process.env.ALMA_FORCE_INAPP_MORE_MENU === '1';
let inAppMoreMenuSender: Electron.WebContents | null = null;
// Cache the last size reported by the popover renderer so that prewarm-time
// reports (which arrive before any trigger rect is known) aren't lost.
let moreMenuLastReportedSize: { width: number; height: number } | null = null;
let moreMenuOwnerBounds: Electron.Rectangle | null = null;

function cancelMoreMenuCloseTimer() {
    if (moreMenuCloseTimer) {
        clearTimeout(moreMenuCloseTimer);
        moreMenuCloseTimer = null;
    }
}

function broadcastMoreMenuState(state: 'open' | 'closed') {
    if (win && !win.isDestroyed()) {
        win.webContents.send('more-menu:state', state);
    }
}

function hideMoreMenu() {
    cancelMoreMenuCloseTimer();
    if (USE_INAPP_MORE_MENU) {
        if (inAppMoreMenuSender) {
            if (!inAppMoreMenuSender.isDestroyed()) {
                inAppMoreMenuSender.send('more-menu:hide-inapp');
            }
            inAppMoreMenuSender = null;
            broadcastMoreMenuState('closed');
        }
        return;
    }
    if (moreMenuWin && !moreMenuWin.isDestroyed() && moreMenuWin.isVisible()) {
        moreMenuWin.hide();
        broadcastMoreMenuState('closed');
    }
}

function scheduleMoreMenuClose() {
    cancelMoreMenuCloseTimer();
    moreMenuCloseTimer = setTimeout(() => {
        moreMenuCloseTimer = null;
        hideMoreMenu();
    }, MORE_MENU_CLOSE_DELAY_MS);
}

async function ensureMoreMenuWindow(): Promise<BrowserWindow> {
    await app.whenReady();
    if (moreMenuWin && !moreMenuWin.isDestroyed()) {
        if (moreMenuLoadPromise) await moreMenuLoadPromise;
        return moreMenuWin;
    }

    const isMac = process.platform === 'darwin';
    moreMenuWin = new BrowserWindow({
        width: MORE_MENU_DEFAULT_SIZE.width,
        height: MORE_MENU_DEFAULT_SIZE.height,
        x: -10000,
        y: -10000,
        resizable: false,
        movable: false,
        minimizable: false,
        maximizable: false,
        skipTaskbar: true,
        frame: false,
        transparent: true,
        backgroundColor: '#00000000',
        hasShadow: false,
        roundedCorners: false,
        fullscreenable: false,
        focusable: true,
        type: isMac ? 'panel' : undefined,
        show: false,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    // Elevate the window level to pop-up-menu so it floats above the main
    // window, without using `alwaysOnTop: true` in the constructor (which on
    // macOS panels can interact badly with NSApp activation policy and was
    // observed to make the dock icon + main window disappear).
    moreMenuWin.setAlwaysOnTop(true, 'pop-up-menu');

    moreMenuLoadPromise = new Promise(resolve => {
        moreMenuWin!.webContents.once('did-finish-load', () => resolve());
    });

    if (VITE_DEV_SERVER_URL) {
        moreMenuWin.loadURL(VITE_DEV_SERVER_URL + '#/more-menu');
    } else {
        moreMenuWin.loadFile(path.join(RENDERER_DIST, 'index.html'), { hash: '#/more-menu' });
    }

    moreMenuWin.on('blur', () => {
        if (moreMenuWin && !moreMenuWin.isDestroyed() && moreMenuWin.isVisible()) {
            moreMenuWin.hide();
            broadcastMoreMenuState('closed');
        }
    });

    moreMenuWin.on('closed', () => {
        moreMenuWin = null;
        moreMenuTriggerScreenRect = null;
        moreMenuFirstShown = false;
        moreMenuLoadPromise = null;
        moreMenuLastReportedSize = null;
        moreMenuOwnerBounds = null;
    });

    await moreMenuLoadPromise;
    return moreMenuWin;
}

function placeMoreMenu(triggerRect: Electron.Rectangle, contentSize: { width: number; height: number }) {
    if (!moreMenuWin || moreMenuWin.isDestroyed()) return;

    const triggerCenterX = Math.round(triggerRect.x + triggerRect.width / 2);
    const display = screen.getDisplayMatching({ ...triggerRect, x: Math.round(triggerRect.x), y: Math.round(triggerRect.y) });
    const workArea = display.workArea;

    const x = menuHorizontalPosition(triggerCenterX, contentSize.width, workArea, moreMenuOwnerBounds, moreMenuWin.webContents.getZoomFactor());
    let y = Math.round(triggerRect.y - MORE_MENU_GAP - contentSize.height + MORE_MENU_ARROW_TIP_FROM_WINDOW_BOTTOM * moreMenuWin.webContents.getZoomFactor());
    y = Math.max(workArea.y + 4, y);

    moreMenuWin.setBounds({ x, y, width: contentSize.width, height: contentSize.height });

    const arrowOffsetX = (triggerCenterX - x) / moreMenuWin.webContents.getZoomFactor();
    moreMenuWin.webContents.send('more-menu:set-anchor', {
        arrowOffsetX,
        showExternalThreads: pendingMoreMenuExternalThreads,
    });
}

ipcMain.handle('more-menu:open', async (event, payload: { clientRect: Electron.Rectangle; showExternalThreads?: boolean }) => {
    cancelMoreMenuCloseTimer();
    if (USE_INAPP_MORE_MENU) {
        inAppMoreMenuSender = event.sender;
        event.sender.send('more-menu:show-inapp', {
            clientRect: payload.clientRect,
            showExternalThreads: !!payload.showExternalThreads,
        });
        broadcastMoreMenuState('open');
        return 'opened-inapp';
    }
    const senderWin = BrowserWindow.fromWebContents(event.sender);
    if (!senderWin) return 'no-sender';
    const senderBounds = senderWin.getContentBounds();
    moreMenuOwnerBounds = senderBounds;
    moreMenuTriggerScreenRect = menuTriggerToScreen(payload.clientRect, senderBounds, event.sender.getZoomFactor());
    pendingMoreMenuExternalThreads = !!payload.showExternalThreads;

    const popoverWin = await ensureMoreMenuWindow();
    // Use the size cached from the most recent reportSize (which may have
    // arrived during prewarm before any trigger rect existed). Fall back to
    // the live window bounds if we somehow don't have a cached size yet.
    const size = moreMenuLastReportedSize
        ? menuSizeToScreen(moreMenuLastReportedSize.width, moreMenuLastReportedSize.height, popoverWin.webContents.getZoomFactor())
        : popoverWin.getBounds();
    placeMoreMenu(moreMenuTriggerScreenRect, { width: size.width, height: size.height });
    popoverWin.showInactive();
    if (!app.isPackaged) {
        console.debug('[MoreMenu] open geometry', {
            senderZoom: event.sender.getZoomFactor(),
            popupZoom: popoverWin.webContents.getZoomFactor(),
            trigger: moreMenuTriggerScreenRect,
            bounds: popoverWin.getBounds(),
            visible: popoverWin.isVisible(),
        });
    }
    if (!moreMenuFirstShown) {
        moreMenuFirstShown = true;
    }
    broadcastMoreMenuState('open');
    return 'opened';
});

ipcMain.handle('more-menu:close', () => {
    hideMoreMenu();
});

ipcMain.handle('more-menu:prewarm', async () => {
    if (USE_INAPP_MORE_MENU) return;
    try {
        await ensureMoreMenuWindow();
    } catch (err) {
        console.warn('[MoreMenu] prewarm failed:', err);
    }
});

ipcMain.handle('more-menu:cancel-close', () => {
    cancelMoreMenuCloseTimer();
});

ipcMain.handle('more-menu:schedule-close', () => {
    scheduleMoreMenuClose();
});

ipcMain.handle('more-menu:report-size', (event, width: number, height: number) => {
    if (!moreMenuWin || moreMenuWin.isDestroyed()) return;
    if (event.sender !== moreMenuWin.webContents || !Number.isFinite(width) || !Number.isFinite(height)) return;
    const size = menuSizeToScreen(width, height, event.sender.getZoomFactor());
    // Cache CSS size, not DIP: the popup's zoom can change between opens.
    moreMenuLastReportedSize = { width, height };
    // Only place + show if we already have a trigger rect (i.e. open() has
    // been called). During prewarm we just cache the size for later.
    if (!moreMenuTriggerScreenRect) return;
    placeMoreMenu(moreMenuTriggerScreenRect, size);
    if (!moreMenuFirstShown) {
        moreMenuFirstShown = true;
        moreMenuWin.showInactive();
        broadcastMoreMenuState('open');
    }
});

ipcMain.handle('more-menu:emit', (_event, action: string, payload?: unknown) => {
    if (win && !win.isDestroyed()) {
        win.webContents.send('more-menu:action', { action, payload });
    }
});

ipcMain.handle('accessibility:get-status', () => getAccessibilityStatus());

ipcMain.handle('accessibility:trigger-system-prompt', () => triggerSystemPrompt());

ipcMain.handle('accessibility:open-settings', async () => {
    await openAccessibilitySettings();
});

/**
 * The full Permiso-style flow: open the deeplink, show our drag-to-add
 * overlay, start tracking System Settings position, and auto-close when
 * trust is granted. Idempotent — calling twice just refocuses.
 *
 * Optional sourceFrame (in the calling renderer's window-local coords)
 * drives the launch spring animation: we convert to screen coords using
 * the sender window's bounds and animate the overlay from there to its
 * Settings-anchored target. Without it, the overlay just appears.
 */
ipcMain.handle('accessibility:start-flow', async (event, opts?: { sourceFrame?: { x: number; y: number; width: number; height: number } }) => {
    if (process.platform !== 'darwin') return 'unsupported';
    const current = getAccessibilityStatus();
    if (current === 'granted') return 'already-granted';

    // Convert the sender window's local rect to screen coords so the
    // animation source point is in the same coordinate space as the
    // Settings target frame.
    let sourceScreenFrame: Electron.Rectangle | undefined;
    const senderWin = BrowserWindow.fromWebContents(event.sender);
    if (senderWin && opts?.sourceFrame) {
        const wb = senderWin.getBounds();
        sourceScreenFrame = {
            x: Math.round(wb.x + opts.sourceFrame.x),
            y: Math.round(wb.y + opts.sourceFrame.y),
            width: Math.max(40, Math.round(opts.sourceFrame.width)),
            height: Math.max(20, Math.round(opts.sourceFrame.height)),
        };
    }

    // Trigger Apple's own prompt too — having the system entry registered
    // makes the toggle row visible in Settings even if the user has never
    // granted us before. This is cheap and idempotent.
    triggerSystemPrompt();

    await openAccessibilitySettings();
    await createPermissionOverlayWindow(sourceScreenFrame, 'accessibility');

    // With a source rect the launch animation needs a visible window to
    // mutate — show at the source now. Without one, stay hidden; the
    // tracker reveals the overlay once it's anchored to System Settings.
    if (sourceScreenFrame && permissionOverlayWin && !permissionOverlayWin.isDestroyed()) {
        try {
            permissionOverlayWin.showInactive(); // preserves Settings' frontmost focus
        } catch {
            /* ignore */
        }
    }

    // Spring-launch from sourceFrame → first available Settings target,
    // then start the tracker. Tracker hands late targets to the active
    // animation so the curve stays smooth even if Settings moves.
    if (sourceScreenFrame && permissionOverlayWin) {
        // Best-effort: poll briefly for the Settings window to appear so
        // we can animate to a real target. If nothing shows up in 600ms
        // we just use the source rect's center extruded to overlay size.
        let firstTarget: Electron.Rectangle | null = null;
        const deadline = Date.now() + 600;
        while (Date.now() < deadline) {
            firstTarget = await computeOverlayTargetFrame();
            if (firstTarget) break;
            await new Promise(r => setTimeout(r, 80));
        }
        if (!firstTarget) {
            const cx = sourceScreenFrame.x + sourceScreenFrame.width / 2;
            const cy = sourceScreenFrame.y + sourceScreenFrame.height / 2;
            firstTarget = {
                x: Math.round(cx - PERMISSION_OVERLAY_SIZE.width / 2),
                y: Math.round(cy - PERMISSION_OVERLAY_SIZE.height / 2),
                width: PERMISSION_OVERLAY_SIZE.width,
                height: PERMISSION_OVERLAY_SIZE.height,
            };
        }
        permissionOverlayLaunchAnim = animateOverlayLaunch(permissionOverlayWin, sourceScreenFrame, firstTarget);
    }

    startPermissionOverlayTracking();

    // Auto-close as soon as the user grants. The overlay also gets the
    // change event via pipeStatusToWindow and can show its success state
    // for a beat before main closes it.
    const offGrantWatch = watchAccessibilityStatus(status => {
        if (status === 'granted') {
            // Small delay so the renderer can flash the success animation.
            setTimeout(() => {
                closePermissionOverlay();
                offGrantWatch();
            }, 1200);
        }
    });
    permissionOverlayDisposers.push(offGrantWatch);

    return 'started';
});

ipcMain.handle('accessibility:close-overlay', () => {
    closePermissionOverlay();
});

// ---------------------------------------------------------------------------
// Unified permissions API — used by the onboarding-style PermissionsScreen.
// `accessibility:*` handlers above stay because the Permiso overlay flow is
// AX-specific. This API is the higher-level surface the renderer talks to
// when it just wants "tell me about every permission Alma cares about".
// ---------------------------------------------------------------------------

ipcMain.handle('permissions:get-all', () => getPlatformPermissions());

ipcMain.handle('permissions:open-settings', async (_event, key: PermissionKey) => {
    await openPermissionSettings(key);
});

ipcMain.handle('permissions:request', async (_event, key: PermissionKey) => {
    if (key === 'accessibility') {
        // Already granted — nothing to do.
        if (getAccessibilityStatus() === 'granted') {
            return getPlatformPermissions();
        }

        // Register Alma in TCC so it appears in the list, then deeplink.
        triggerSystemPrompt();
        await openAccessibilitySettings();

        // Show the drag overlay so the user knows to find and toggle Alma
        // in the Accessibility list. No source rect → the tracker reveals
        // it once anchored to the Settings window.
        await createPermissionOverlayWindow(undefined, 'accessibility');

        startPermissionOverlayTracking();

        const offGrantWatch = watchAccessibilityStatus(status => {
            if (status === 'granted') {
                setTimeout(() => {
                    closePermissionOverlay();
                    offGrantWatch();
                }, 1200);
            }
        });
        permissionOverlayDisposers.push(offGrantWatch);

        return getPlatformPermissions();
    }

    if (key === 'screen_recording') {
        // The TCC registration dance below is macOS-only. On Linux the
        // desktopCapturer priming call would open the Wayland portal
        // "Share screen" picker instead of registering anything.
        if (process.platform !== 'darwin') {
            return getPlatformPermissions();
        }
        // Already granted — nothing to do.
        if (systemPreferences.getMediaAccessStatus('screen') === 'granted') {
            return getPlatformPermissions();
        }

        // Register Alma in TCC so it appears in the Screen Recording list
        // with a flippable toggle. macOS only adds an app to that pane
        // after it has at least once attempted to read screen content.
        // desktopCapturer.getSources is the standard "ask politely" path:
        // first call triggers the native prompt; subsequent calls just
        // return [] until the user grants and (typically) relaunches.
        try {
            await desktopCapturer.getSources({ types: ['screen'], thumbnailSize: { width: 1, height: 1 } });
        } catch {
            /* ignored — TCC may have rejected; we still want to deeplink */
        }
        // Best-effort programmatic prompt as a fallback.
        requestScreenRecording();

        await openPermissionSettings('screen_recording');
        await createPermissionOverlayWindow(undefined, 'screen_recording');

        // Position the overlay anchored to the bottom of System Settings,
        // same tracker the AX flow uses — pane is irrelevant, the parent
        // window frame is what matters. The tracker also reveals the
        // window once it's anchored.
        startPermissionOverlayTracking();

        // Auto-close on grant. Use the unified watcher so we observe the
        // SR toggle flip even if the user lands on a different pane.
        const offGrantWatch = watchPlatformPermissions(perms => {
            const sr = perms.items.find(i => i.key === 'screen_recording');
            if (sr?.granted) {
                setTimeout(() => {
                    closePermissionOverlay();
                    offGrantWatch();
                }, 1200);
            }
        });
        permissionOverlayDisposers.push(offGrantWatch);

        return getPlatformPermissions();
    }

    return getPlatformPermissions();
});

/**
 * Resolve the .app bundle that macOS attributes our TCC permissions to.
 * Production: Alma.app. Dev (electron-vite): node_modules' Electron.app —
 * which is exactly the bundle that needs the grant in dev, so dragging /
 * revealing it is still correct.
 */
function resolveOwnBundlePath(): string | null {
    try {
        const exe = app.getPath('exe'); // .../Alma.app/Contents/MacOS/Alma
        const macOSDir = path.dirname(exe);
        const contentsDir = path.dirname(macOSDir);
        const candidate = path.dirname(contentsDir);
        if (candidate.endsWith('.app') && fs.existsSync(candidate)) {
            return candidate;
        }
    } catch {
        /* fall through */
    }
    return null;
}

/**
 * The real Alma icon as a NativeImage, for drag images. Ships as a PNG in
 * extraResources (prod) / public (dev). Falls back to the OS-rendered icon
 * of our own bundle, then to empty (OS substitutes a generic icon).
 */
async function resolveAlmaIconImage(bundlePath: string | null): Promise<Electron.NativeImage> {
    const pngCandidates = [path.join(process.resourcesPath ?? '', 'AppIcons', 'alma.png'), path.join(app.getAppPath(), 'public', 'AppIcons', 'alma.png')];
    for (const p of pngCandidates) {
        try {
            if (p && fs.existsSync(p)) {
                const img = nativeImage.createFromPath(p);
                if (!img.isEmpty()) return img.resize({ width: 64, height: 64, quality: 'best' });
            }
        } catch {
            /* try next */
        }
    }
    if (bundlePath) {
        try {
            const img = await app.getFileIcon(bundlePath, { size: 'large' });
            if (!img.isEmpty()) return img;
        } catch {
            /* fall through */
        }
    }
    return nativeImage.createEmpty();
}

/**
 * Native drag-to-add: the renderer calls this from a dragstart handler to
 * start a real macOS DnD session with the .app bundle as the dragged file.
 * Dropping it on System Settings → Privacy & Security → Accessibility adds
 * Alma to the list automatically — same gesture as dragging the app from
 * Finder, which is the escape hatch Codex documents for its own flow.
 */
ipcMain.on('permission-overlay:start-drag', async event => {
    if (process.platform !== 'darwin') return;
    const bundlePath = resolveOwnBundlePath();
    if (!bundlePath) {
        console.warn('[permission-overlay] no .app bundle found to drag');
        return;
    }
    try {
        const dragIcon = await resolveAlmaIconImage(bundlePath);
        event.sender.startDrag({
            file: bundlePath,
            icon: dragIcon,
        });
    } catch (err) {
        console.error('[permission-overlay] startDrag failed:', err);
    }
});

/**
 * Codex-parity escape hatch: reveal the .app bundle in Finder so the user
 * can drag it into the System Settings list from there (native drag always
 * works from Finder, even if the overlay's synthetic drag doesn't).
 */
ipcMain.handle('permission-overlay:reveal-in-finder', () => {
    if (process.platform !== 'darwin') return false;
    const bundlePath = resolveOwnBundlePath();
    if (!bundlePath) return false;
    try {
        shell.showItemInFolder(bundlePath);
        return true;
    } catch (err) {
        console.error('[permission-overlay] reveal in Finder failed:', err);
        return false;
    }
});

// Click-through ("ambient/peek") mode for QuickChat: window stays visible
// but ignores mouse events, so the user can keep their hands on whatever
// they were doing without the panel grabbing focus or stealing clicks.
// `forward: true` so hover events still get delivered to the renderer —
// that's how we can show a "click me to interact" hint when the cursor
// is over the panel.
let quickChatClickThrough = false;
ipcMain.handle('quick-chat-set-clickthrough', (_, enabled: boolean) => {
    if (!quickChatWin || quickChatWin.isDestroyed()) return false;
    quickChatClickThrough = !!enabled;
    if (process.platform === 'darwin') {
        // panel + ignoreMouseEvents combine cleanly on macOS.
        quickChatWin.setIgnoreMouseEvents(quickChatClickThrough, { forward: true });
    } else {
        quickChatWin.setIgnoreMouseEvents(quickChatClickThrough, { forward: true });
    }
    // Tell the renderer so it can dim the chrome / show an indicator.
    quickChatWin.webContents.send('quick-chat-clickthrough-changed', quickChatClickThrough);
    return quickChatClickThrough;
});
ipcMain.handle('quick-chat-get-clickthrough', () => quickChatClickThrough);

ipcMain.handle('quick-chat-window-expand', (_, threadId?: string, options?: { selectedMCPServers?: string[]; selectedTools?: string[] | '__auto__' }) => {
    // Hide quick chat window first
    if (quickChatWin && !quickChatWin.isDestroyed()) {
        quickChatWin.hide();
    }

    // Show or focus main window, create if needed
    if (!win || win.isDestroyed()) {
        createWindow();
    }

    if (win && !win.isDestroyed()) {
        if (win.isMinimized()) {
            win.restore();
        }
        win.show();
        win.focus();

        // Navigate to the thread if provided, with optional state
        if (threadId) {
            win.webContents.send('navigate-to-thread', threadId, options);
        }

        return 'expanded';
    }

    return 'failed';
});

// Gallery window management IPC handlers
/**
 * Minesweeper gets a real window, not a panel drawn inside the app: it is a
 * program from an era when that is what a program was, and the user has to be
 * able to drag it out onto the desktop and leave it there.
 *
 * It rides the main renderer bundle on a hash route, the way the more-menu
 * window does, so it needs no extra Vite entry. Frameless, because the page
 * paints its own 98 title bar and drags itself with -webkit-app-region.
 */
ipcMain.handle('minesweeper-window-open', async () => {
    await app.whenReady();

    if (minesweeperWin && !minesweeperWin.isDestroyed()) {
        minesweeperWin.focus();
        return 'focused';
    }

    minesweeperWin = new BrowserWindow({
        width: 200,
        height: 296,
        // Beginner is the opening board, but Expert is 30 columns wide, so the
        // page resizes the window when the level changes; a fixed size would
        // crop the field.
        resizable: false,
        frame: false,
        transparent: false,
        backgroundColor: '#c0c0c0',
        // Square corners, like the main and settings windows under this theme.
        // roundedCorners only takes effect at creation, which is why those
        // windows are recreated when the theme changes; this one is opened from
        // the menu that only exists under the theme, so creation is enough.
        roundedCorners: false,
        title: 'Minesweeper',
        autoHideMenuBar: true,
        show: false,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    minesweeperWin.once('ready-to-show', () => {
        if (minesweeperWin && !minesweeperWin.isDestroyed()) minesweeperWin.show();
    });

    minesweeperWin.on('closed', () => {
        minesweeperWin = null;
    });

    if (VITE_DEV_SERVER_URL) {
        minesweeperWin.loadURL(VITE_DEV_SERVER_URL + '#/minesweeper');
    } else {
        minesweeperWin.loadFile(path.join(RENDERER_DIST, 'index.html'), { hash: '#/minesweeper' });
    }

    return 'opened';
});

/** Help was a separate window in the original, and has to be one here too:
 *  the game window is 166px wide and the contents list had nowhere to go. */
ipcMain.handle('minesweeper-help-open', async () => {
    await app.whenReady();
    if (minesweeperHelpWin && !minesweeperHelpWin.isDestroyed()) {
        minesweeperHelpWin.focus();
        return 'focused';
    }
    minesweeperHelpWin = new BrowserWindow({
        width: 420,
        height: 320,
        frame: false,
        roundedCorners: false,
        backgroundColor: '#c0c0c0',
        title: 'Minesweeper Help',
        autoHideMenuBar: true,
        show: false,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });
    minesweeperHelpWin.once('ready-to-show', () => minesweeperHelpWin?.show());
    minesweeperHelpWin.on('closed', () => {
        minesweeperHelpWin = null;
    });
    if (VITE_DEV_SERVER_URL) {
        minesweeperHelpWin.loadURL(VITE_DEV_SERVER_URL + '#/minesweeper-help');
    } else {
        minesweeperHelpWin.loadFile(path.join(RENDERER_DIST, 'index.html'), { hash: '#/minesweeper-help' });
    }
    return 'opened';
});

ipcMain.handle('minesweeper-scores-open', async () => {
    await app.whenReady();
    if (minesweeperScoresWin && !minesweeperScoresWin.isDestroyed()) {
        minesweeperScoresWin.focus();
        return 'focused';
    }
    minesweeperScoresWin = new BrowserWindow({
        width: 260,
        height: 150,
        frame: false,
        roundedCorners: false,
        backgroundColor: '#c0c0c0',
        title: 'Best Times',
        autoHideMenuBar: true,
        show: false,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });
    minesweeperScoresWin.once('ready-to-show', () => minesweeperScoresWin?.show());
    minesweeperScoresWin.on('closed', () => {
        minesweeperScoresWin = null;
    });
    if (VITE_DEV_SERVER_URL) {
        minesweeperScoresWin.loadURL(VITE_DEV_SERVER_URL + '#/minesweeper-scores');
    } else {
        minesweeperScoresWin.loadFile(path.join(RENDERER_DIST, 'index.html'), { hash: '#/minesweeper-scores' });
    }
    return 'opened';
});

ipcMain.handle('minesweeper-record-open', async (_e, level: string, seconds: number) => {
    await app.whenReady();
    if (minesweeperRecordWin && !minesweeperRecordWin.isDestroyed()) minesweeperRecordWin.destroy();
    minesweeperRecordWin = new BrowserWindow({
        width: 280,
        height: 170,
        frame: false,
        roundedCorners: false,
        backgroundColor: '#c0c0c0',
        title: 'Congratulations',
        autoHideMenuBar: true,
        show: false,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });
    minesweeperRecordWin.once('ready-to-show', () => minesweeperRecordWin?.show());
    minesweeperRecordWin.on('closed', () => {
        minesweeperRecordWin = null;
    });
    const hash = `#/minesweeper-record?level=${encodeURIComponent(level)}&seconds=${seconds}`;
    if (VITE_DEV_SERVER_URL) {
        minesweeperRecordWin.loadURL(VITE_DEV_SERVER_URL + hash);
    } else {
        minesweeperRecordWin.loadFile(path.join(RENDERER_DIST, 'index.html'), { hash });
    }
    return 'opened';
});

ipcMain.handle('minesweeper-record-close', () => {
    if (minesweeperRecordWin && !minesweeperRecordWin.isDestroyed()) minesweeperRecordWin.close();
});

ipcMain.handle('minesweeper-record-resize', (_e, w: number, h: number) => fitWindow(minesweeperRecordWin, w, h));

ipcMain.handle('minesweeper-scores-close', () => {
    if (minesweeperScoresWin && !minesweeperScoresWin.isDestroyed()) minesweeperScoresWin.close();
});

/** Both aux windows are sized by the page that fills them. */
const fitWindow = (target: BrowserWindow | null, width: number, height: number) => {
    if (!target || target.isDestroyed()) return;
    target.setContentSize(Math.max(140, Math.min(900, Math.round(width))), Math.max(80, Math.min(800, Math.round(height))));
};

ipcMain.handle('minesweeper-help-resize', (_e, w: number, h: number) => fitWindow(minesweeperHelpWin, w, h));
ipcMain.handle('minesweeper-scores-resize', (_e, w: number, h: number) => fitWindow(minesweeperScoresWin, w, h));

ipcMain.handle('minesweeper-help-close', () => {
    if (minesweeperHelpWin && !minesweeperHelpWin.isDestroyed()) minesweeperHelpWin.close();
});

ipcMain.handle('minesweeper-window-minimize', () => {
    if (minesweeperWin && !minesweeperWin.isDestroyed()) minesweeperWin.minimize();
});

ipcMain.handle('minesweeper-window-close', () => {
    if (minesweeperWin && !minesweeperWin.isDestroyed()) minesweeperWin.close();
});

/** The board changes size with the difficulty; the window follows it. */
ipcMain.handle('minesweeper-window-resize', (_event, width: number, height: number) => {
    if (!minesweeperWin || minesweeperWin.isDestroyed()) return;
    const w = Math.max(160, Math.min(1400, Math.round(width)));
    const h = Math.max(160, Math.min(1000, Math.round(height)));
    minesweeperWin.setContentSize(w, h);
});

ipcMain.handle('gallery-window-open', async (_, imageId?: string) => {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    if (galleryWin && !galleryWin.isDestroyed()) {
        galleryWin.focus();
        // If imageId is specified, send message to navigate to that image
        if (imageId) {
            galleryWin.webContents.send('gallery-navigate-to-image', imageId);
        }
        return 'focused';
    }

    const isMacGallery = process.platform === 'darwin';

    galleryWin = new BrowserWindow({
        width: 1200,
        height: 800,
        minWidth: 800,
        minHeight: 600,
        title: 'Gallery',
        transparent: isMacGallery,
        backgroundColor: isMacGallery ? undefined : '#1a1a2e',
        show: isMacGallery,
        paintWhenInitiallyHidden: !isMacGallery,
        modal: false,
        resizable: true,
        autoHideMenuBar: true,
        titleBarStyle: isMacGallery ? 'hiddenInset' : 'hidden',
        trafficLightPosition: isMacGallery ? { x: -100, y: -100 } : undefined,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    if (!isMacGallery) {
        galleryWin.once('ready-to-show', () => {
            if (galleryWin && !galleryWin.isDestroyed()) galleryWin.show();
        });
    }

    // Load gallery page
    if (VITE_DEV_SERVER_URL) {
        const url = imageId ? `${VITE_DEV_SERVER_URL}/gallery.html?imageId=${imageId}` : `${VITE_DEV_SERVER_URL}/gallery.html`;
        galleryWin.loadURL(url);
    } else {
        galleryWin.loadFile(path.join(RENDERER_DIST, 'gallery.html'), {
            query: imageId ? { imageId } : undefined,
        });
    }

    // Apply liquid glass effect after page loads
    galleryWin.webContents.once('did-finish-load', () => {
        if (galleryWin && !galleryWin.isDestroyed()) {
            applyLiquidGlassEffect(galleryWin);
        }
    });

    // Clean up reference when window is closed
    galleryWin.on('closed', () => {
        galleryWin = null;
    });

    // Setup context menu for text selection
    setupContextMenu(galleryWin);

    return 'opened';
});

ipcMain.handle('gallery-window-close', () => {
    if (galleryWin && !galleryWin.isDestroyed()) {
        galleryWin.close();
    }
});

ipcMain.handle('gallery-navigate-to-thread', (_, threadId: string) => {
    // Close gallery window
    if (galleryWin && !galleryWin.isDestroyed()) {
        galleryWin.close();
    }

    // Show or focus main window and navigate to thread
    if (win && !win.isDestroyed()) {
        if (win.isMinimized()) {
            win.restore();
        }
        win.show();
        win.focus();
        win.webContents.send('navigate-to-thread', threadId);
        return 'navigated';
    }
    return 'failed';
});

// Share window handlers
ipcMain.handle('share-window-open', (_, data: { messages: unknown[]; title?: string; threadId?: string }) => {
    return openShareWindow(data);
});

ipcMain.on('share-window-ready', event => {
    // Send pending share data when the share window is ready
    if (pendingShareData) {
        event.sender.send('share-data', pendingShareData);
    }
});

ipcMain.handle('share-window-close', () => {
    if (shareWin && !shareWin.isDestroyed()) {
        shareWin.close();
    }
});

// Lightbox window management IPC handlers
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
    herdrChat?: string;
}

type LightboxParams = { images: GalleryImageMeta[]; currentIndex: number; totalCount?: number; hasMore?: boolean; annotate?: boolean };

// Keep the latest lightbox data available for renderer remounts/reloads.
let latestLightboxData: LightboxParams | null = null;

ipcMain.handle('lightbox-window-open', async (_, params: LightboxParams) => {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    const { images, currentIndex, totalCount, hasMore, annotate } = params;
    latestLightboxData = { images, currentIndex, totalCount, hasMore, annotate };

    if (lightboxWin && !lightboxWin.isDestroyed()) {
        // Update existing window with new params
        lightboxWin.webContents.send('lightbox-update', latestLightboxData);
        lightboxWin.focus();
        return 'focused';
    }

    const isMacLightbox = process.platform === 'darwin';

    lightboxWin = new BrowserWindow({
        width: 1000,
        height: 700,
        minWidth: 600,
        minHeight: 400,
        title: 'Image Viewer',
        transparent: isMacLightbox,
        backgroundColor: isMacLightbox ? undefined : '#1a1a2e',
        show: isMacLightbox,
        paintWhenInitiallyHidden: !isMacLightbox,
        modal: false,
        resizable: true,
        autoHideMenuBar: true,
        titleBarStyle: isMacLightbox ? 'hiddenInset' : 'hidden',
        trafficLightPosition: isMacLightbox ? { x: -100, y: -100 } : undefined,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
        },
    });

    if (!isMacLightbox) {
        lightboxWin.once('ready-to-show', () => {
            if (lightboxWin && !lightboxWin.isDestroyed()) lightboxWin.show();
        });
    }

    // Load lightbox page without URL params (data sent via IPC after load)
    if (VITE_DEV_SERVER_URL) {
        lightboxWin.loadURL(`${VITE_DEV_SERVER_URL}/lightbox.html`);
    } else {
        lightboxWin.loadFile(path.join(RENDERER_DIST, 'lightbox.html'));
    }

    // Apply liquid glass effect after page loads. Initial data is pulled by the renderer
    // after its IPC listener is registered, so the first update cannot be missed.
    lightboxWin.webContents.once('did-finish-load', () => {
        if (lightboxWin && !lightboxWin.isDestroyed()) {
            applyLiquidGlassEffect(lightboxWin);
        }
    });

    // Clean up reference when window is closed
    lightboxWin.on('closed', () => {
        lightboxWin = null;
        latestLightboxData = null;
    });

    // Setup context menu for text selection
    setupContextMenu(lightboxWin);

    return 'opened';
});

ipcMain.handle('lightbox-window-get-initial-params', event => {
    if (!lightboxWin || lightboxWin.isDestroyed() || event.sender.id !== lightboxWin.webContents.id) {
        return null;
    }

    return latestLightboxData;
});

ipcMain.handle('lightbox-window-close', () => {
    if (lightboxWin && !lightboxWin.isDestroyed()) {
        lightboxWin.close();
    }
});

ipcMain.handle('lightbox-navigate-to-thread', (_, threadId: string) => {
    // Close lightbox window
    if (lightboxWin && !lightboxWin.isDestroyed()) {
        lightboxWin.close();
    }

    // Close gallery window too
    if (galleryWin && !galleryWin.isDestroyed()) {
        galleryWin.close();
    }

    // Show or focus main window and navigate to thread
    if (win && !win.isDestroyed()) {
        if (win.isMinimized()) {
            win.restore();
        }
        win.show();
        win.focus();
        win.webContents.send('navigate-to-thread', threadId);
        return 'navigated';
    }
    return 'failed';
});

// Annotate-to-edit: the lightbox uploaded an annotated image and wants the main window to drop
// it into the thread composer + send it (Agent runs `alma image edit`). Mirror navigate-to-thread.
ipcMain.handle('lightbox-edit-image-in-thread', (_, params: { threadId: string; imageUrl: string; mediaType: string; instruction: string }) => {
    if (galleryWin && !galleryWin.isDestroyed()) {
        galleryWin.close();
    }
    if (win && !win.isDestroyed()) {
        if (win.isMinimized()) {
            win.restore();
        }
        win.show();
        win.focus();
        win.webContents.send('lightbox-edit-image', params);
        return 'sent';
    }
    return 'failed';
});

// A herdr chat image marked up in the lightbox goes back to that chat's composer.
ipcMain.handle('lightbox-herdr-annotated', (_, params: { chat: string; image: string; draft: string }) => {
    if (!win || win.isDestroyed()) return 'failed';
    if (win.isMinimized()) win.restore();
    win.show();
    win.focus();
    win.webContents.send('herdr-annotated', params);
    return 'sent';
});

// Live Coding window management IPC handlers
// Code handed to the window before its renderer has mounted; the renderer
// pulls it via 'livecoding-get-pending-code' once its listener is ready
let liveCodingPendingCode: string | null = null;

ipcMain.handle('livecoding-get-pending-code', () => {
    const code = liveCodingPendingCode;
    liveCodingPendingCode = null;
    return code;
});

ipcMain.handle('livecoding-window-open', async (_, code?: string) => {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    liveCodingPendingCode = code ?? null;

    if (liveCodingWin && !liveCodingWin.isDestroyed()) {
        liveCodingWin.focus();
        // Send code to existing window if provided
        if (code) {
            liveCodingWin.webContents.send('livecoding-code', code);
        }
        return 'focused';
    }

    const isMacLiveCoding = process.platform === 'darwin';

    liveCodingWin = new BrowserWindow({
        width: 900,
        height: 700,
        minWidth: 600,
        minHeight: 500,
        title: 'Live Coding - Alma',
        transparent: isMacLiveCoding,
        backgroundColor: isMacLiveCoding ? undefined : '#1a1a2e',
        show: isMacLiveCoding,
        paintWhenInitiallyHidden: !isMacLiveCoding,
        modal: false,
        resizable: true,
        autoHideMenuBar: true,
        titleBarStyle: 'hidden',
        trafficLightPosition: isMacLiveCoding ? { x: -100, y: -100 } : undefined,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
            devTools: !app.isPackaged,
            // This window IS an audio app: never let Chromium throttle it while
            // hidden/occluded (the window starts show:false on Windows, and a
            // throttled/interrupted WebAudio context played silence while the
            // scheduler kept running).
            backgroundThrottling: false,
        },
    });

    if (!isMacLiveCoding) {
        liveCodingWin.once('ready-to-show', () => {
            if (liveCodingWin && !liveCodingWin.isDestroyed()) liveCodingWin.show();
        });
    }

    // Store code to send after window loads
    const pendingCode = code;

    // Load live coding page
    if (VITE_DEV_SERVER_URL) {
        liveCodingWin.loadURL(VITE_DEV_SERVER_URL + '/livecoding.html');
    } else {
        liveCodingWin.loadFile(path.join(RENDERER_DIST, 'livecoding.html'));
    }

    // Apply liquid glass effect and send code after page loads
    liveCodingWin.webContents.once('did-finish-load', () => {
        if (liveCodingWin && !liveCodingWin.isDestroyed()) {
            applyLiquidGlassEffect(liveCodingWin);
            // Send pending code via IPC
            if (pendingCode) {
                liveCodingWin.webContents.send('livecoding-code', pendingCode);
            }
        }
    });

    // Clean up reference when window is closed
    liveCodingWin.on('closed', () => {
        liveCodingWin = null;
    });

    // Setup context menu for text selection
    setupContextMenu(liveCodingWin);

    return 'opened';
});

ipcMain.handle('livecoding-window-close', () => {
    if (liveCodingWin && !liveCodingWin.isDestroyed()) {
        liveCodingWin.close();
    }
});

ipcMain.handle('livecoding-send-to-chat', (_, code: string) => {
    // Send code to main window's chat
    if (win && !win.isDestroyed()) {
        win.webContents.send('livecoding-share-code', code);
        return 'sent';
    }
    return 'failed';
});

// Quick chat shortcut management
function registerQuickChatShortcut(shortcut: string) {
    // Unregister existing shortcut if any
    if (currentQuickChatShortcut) {
        globalShortcut.unregister(currentQuickChatShortcut);
        currentQuickChatShortcut = null;
    }

    // If shortcut is empty, just unregister and return
    if (!shortcut) {
        console.log('Quick chat shortcut cleared');
        return;
    }

    // Register new shortcut
    try {
        const success = globalShortcut.register(shortcut, () => {
            if (quickChatWin && !quickChatWin.isDestroyed()) {
                // If we're in click-through ("ambient") mode, the user pressing
                // the shortcut clearly means "I want to interact now" — flip
                // click-through OFF and focus, instead of hiding the window.
                if (quickChatClickThrough && quickChatWin.isVisible()) {
                    quickChatClickThrough = false;
                    quickChatWin.setIgnoreMouseEvents(false);
                    quickChatWin.webContents.send('quick-chat-clickthrough-changed', false);
                    quickChatWin.focus();
                    quickChatWin.webContents.send('quick-chat-focus-input');
                    return;
                }
                if (quickChatWin.isVisible()) {
                    quickChatWin.hide();
                } else {
                    void showQuickChatWindow();
                }
            } else {
                // First-time creation — ready-to-show handles the
                // pre-warm capture before show().
                createQuickChatWindow();
            }
        });

        if (success) {
            currentQuickChatShortcut = shortcut;
            console.log(`Registered quick chat shortcut: ${shortcut}`);
        } else {
            console.error(`Failed to register shortcut: ${shortcut}`);
        }
    } catch (error) {
        console.error(`Error registering shortcut ${shortcut}:`, error);
    }
}

function getDefaultQuickChatShortcut(): string {
    return process.platform === 'darwin' ? 'Command+Shift+Space' : 'Ctrl+Shift+Space';
}

// IPC handler for updating quick chat shortcut
ipcMain.handle('update-quick-chat-shortcut', (_, shortcut: string) => {
    registerQuickChatShortcut(shortcut);
    return true;
});

// IPC handler for initializing quick chat shortcut from settings
ipcMain.handle('initialize-quick-chat-shortcut', (_, shortcut?: string) => {
    // Use nullish coalescing to allow empty string (which means no shortcut)
    const actualShortcut = shortcut ?? getDefaultQuickChatShortcut();
    registerQuickChatShortcut(actualShortcut);
    return true;
});

// Prompt app shortcut management
function registerPromptAppShortcut(promptAppId: string, promptAppData: { name: string; shortcut: string }): boolean {
    const { name, shortcut } = promptAppData;

    // Unregister existing shortcut for this prompt app if any
    const existingShortcut = promptAppShortcuts.get(promptAppId);
    if (existingShortcut) {
        try {
            globalShortcut.unregister(existingShortcut);
        } catch (error) {
            console.error(`Error unregistering existing shortcut for prompt app ${promptAppId}:`, error);
        }
        promptAppShortcuts.delete(promptAppId);
    }

    if (!shortcut) {
        return true; // No shortcut to register
    }

    // Register new shortcut
    try {
        const success = globalShortcut.register(shortcut, () => {
            // Open prompt app runner window
            openPromptAppRunnerFromShortcut(promptAppId, name);
        });

        if (success) {
            promptAppShortcuts.set(promptAppId, shortcut);
            console.log(`Registered prompt app shortcut: ${shortcut} for ${name}`);
            return true;
        } else {
            console.error(`Failed to register shortcut ${shortcut} for prompt app ${name}`);
            return false;
        }
    } catch (error) {
        console.error(`Error registering shortcut ${shortcut} for prompt app ${name}:`, error);
        return false;
    }
}

function unregisterPromptAppShortcut(promptAppId: string): boolean {
    const existingShortcut = promptAppShortcuts.get(promptAppId);
    if (existingShortcut) {
        try {
            globalShortcut.unregister(existingShortcut);
            promptAppShortcuts.delete(promptAppId);
            console.log(`Unregistered prompt app shortcut for ${promptAppId}`);
            return true;
        } catch (error) {
            console.error(`Error unregistering shortcut for prompt app ${promptAppId}:`, error);
            return false;
        }
    }
    return true;
}

async function openPromptAppRunnerFromShortcut(promptAppId: string, name: string) {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    // Fetch the full prompt app data from the API server
    const promptApp = apiServer?.getPromptAppById(promptAppId);
    if (!promptApp) {
        console.error(`Prompt app ${promptAppId} not found`);
        return;
    }

    // Generate unique window ID
    const windowId = `${promptAppId}-${Date.now()}`;

    // Use stored window size or defaults
    const windowWidth = promptApp.windowWidth || 520;
    const windowHeight = promptApp.windowHeight || 680;

    const isMacPromptAppShortcut = process.platform === 'darwin';

    const promptAppWin = new BrowserWindow({
        width: windowWidth,
        height: windowHeight,
        minWidth: 400,
        minHeight: 500,
        title: name || 'Prompt App',
        transparent: isMacPromptAppShortcut,
        backgroundColor: isMacPromptAppShortcut ? undefined : '#1a1a2e',
        show: isMacPromptAppShortcut,
        paintWhenInitiallyHidden: !isMacPromptAppShortcut,
        resizable: true,
        autoHideMenuBar: true,
        titleBarStyle: isMacPromptAppShortcut ? 'hiddenInset' : 'hidden',
        trafficLightPosition: isMacPromptAppShortcut ? { x: -100, y: -100 } : undefined,
        webPreferences: {
            preload: path.join(__dirname, '../preload/index.js'),
            nodeIntegration: false,
            contextIsolation: true,
        },
    });

    if (!isMacPromptAppShortcut) {
        promptAppWin.once('ready-to-show', () => {
            if (!promptAppWin.isDestroyed()) promptAppWin.show();
        });
    }

    const webContentsId = promptAppWin.webContents.id;
    pendingPromptApps.set(webContentsId, promptApp);

    promptAppRunnerWindows.set(windowId, promptAppWin);

    // Load prompt app runner page
    if (VITE_DEV_SERVER_URL) {
        promptAppWin.loadURL(VITE_DEV_SERVER_URL + '/prompt-app-runner.html');
    } else {
        promptAppWin.loadFile(path.join(RENDERER_DIST, 'prompt-app-runner.html'));
    }

    // Apply liquid glass effect after page loads
    promptAppWin.webContents.once('did-finish-load', () => {
        if (promptAppWin && !promptAppWin.isDestroyed()) {
            applyLiquidGlassEffect(promptAppWin);
        }
    });

    // Clean up reference when window is closed
    promptAppWin.on('closed', () => {
        promptAppRunnerWindows.delete(windowId);
        pendingPromptApps.delete(webContentsId);
    });

    // Setup context menu for text selection
    setupContextMenu(promptAppWin);
}

async function initializePromptAppShortcuts() {
    // Get all enabled prompt apps with shortcuts from the database
    const promptApps = apiServer?.getAllPromptApps();
    if (!promptApps) {
        console.log('No prompt apps found or API server not ready');
        return;
    }

    for (const app of promptApps) {
        if (app.enabled && app.shortcut) {
            registerPromptAppShortcut(app.id, { name: app.name, shortcut: app.shortcut });
        }
    }
}

// IPC handler for registering prompt app shortcut
ipcMain.handle('register-prompt-app-shortcut', (_, promptAppId: string, promptAppData: { name: string; shortcut: string }) => {
    return registerPromptAppShortcut(promptAppId, promptAppData);
});

// IPC handler for unregistering prompt app shortcut
ipcMain.handle('unregister-prompt-app-shortcut', (_, promptAppId: string) => {
    return unregisterPromptAppShortcut(promptAppId);
});

// IPC handler for setting auto-start (login item)
ipcMain.handle('set-auto-start', (_, enabled: boolean) => {
    try {
        app.setLoginItemSettings({
            openAtLogin: enabled,
            openAsHidden: false,
        });
        console.log(`Auto-start ${enabled ? 'enabled' : 'disabled'}`);
        return true;
    } catch (error) {
        console.error('Failed to set auto-start:', error);
        return false;
    }
});

// IPC handler for getting current auto-start status
ipcMain.handle('get-auto-start', () => {
    try {
        const settings = app.getLoginItemSettings();
        return settings.openAtLogin;
    } catch (error) {
        console.error('Failed to get auto-start status:', error);
        return false;
    }
});

// IPC handler for setting dock visibility (macOS only)
ipcMain.handle('set-dock-visibility', (_, visible: boolean) => {
    if (process.platform !== 'darwin' || !app.dock) {
        return false;
    }
    try {
        if (visible) {
            app.dock.show();
        } else {
            app.dock.hide();
        }
        console.log(`Dock icon ${visible ? 'shown' : 'hidden'}`);
        return true;
    } catch (error) {
        console.error('Failed to set dock visibility:', error);
        return false;
    }
});

// IPC handler for showing/hiding the tray (menu bar) icon. The renderer
// already refuses to hide both the Dock and the menu bar icon on macOS; this
// mirrors that so a stale settings row can never strand the window.
ipcMain.handle('set-tray-visibility', (_, visible: boolean) => {
    try {
        if (visible) {
            createTray();
        } else if (process.platform === 'darwin' && app.dock && !app.dock.isVisible()) {
            console.warn('[Tray] refusing to hide the menu bar icon while the Dock icon is hidden');
            return false;
        } else {
            destroyTray();
        }
        console.log(`Tray icon ${visible ? 'shown' : 'hidden'}`);
        return true;
    } catch (error) {
        console.error('Failed to set tray visibility:', error);
        return false;
    }
});

/**
 * Mirror the chosen app icon onto the .app bundle so Launchpad and Finder
 * match the Dock. Packaged macOS only: in dev the bundle is node_modules' Electron.app.
 */
function syncBundleIcon(force: boolean): void {
    if (process.platform !== 'darwin' || !app.isPackaged) return;
    const bundlePath = getOwnBundlePath();
    if (!bundlePath) return;
    const custom = currentAppIconName !== 'alma';
    // Which icon was last written for which app version. An update can keep the
    // root `Icon\r` marker while Launchpad re-registers the new bundle with the
    // default icon, so the marker alone cannot tell whether a repair is needed.
    const stampPath = path.join(app.getPath('userData'), 'bundle-icon.json');
    const stamp = `${app.getVersion()}:${currentAppIconName}`;
    if (!force) {
        const hasMarker = bundleHasCustomIcon(bundlePath);
        // Default icon on a bundle without a custom one: nothing to repair.
        if (!custom && !hasMarker) return;
        let applied = '';
        try {
            applied = fs.readFileSync(stampPath, 'utf8').trim();
        } catch {
            // No stamp yet (first launch with this check): re-apply once.
        }
        if (applied === stamp && custom === hasMarker) return;
    }
    const apply = () =>
        void setBundleIcon(bundlePath, custom ? getAppIconPath('darwin') : null).then(ok => {
            if (ok) writeBundleIconStamp(stampPath, stamp);
        });
    // Right after an update the installer is still registering the new bundle
    // with LaunchServices; applying later keeps ours from being overwritten.
    if (force) apply();
    else setTimeout(apply, 10_000);
}

/**
 * Linux AppImage: launchers read the icon from the user's .desktop entry for
 * the AppImage, not from the window. A deb/rpm install has no APPIMAGE and
 * keeps its system entry.
 */
function syncDesktopEntryIcon(): void {
    const appImagePath = process.env.APPIMAGE;
    if (process.platform !== 'linux' || !app.isPackaged || !appImagePath) return;
    const iconPath = currentAppIconName === 'alma' ? null : getAppIconPath('linux');
    void syncLinuxDesktopIcon({ appImagePath, iconPath, userDataDir: app.getPath('userData') })
        .then(changed => {
            if (changed > 0) console.log(`[AppIcon] Updated ${changed} desktop entr${changed === 1 ? 'y' : 'ies'}`);
        })
        .catch(error => console.warn('[AppIcon] Could not update desktop entries:', error));
}

function writeBundleIconStamp(stampPath: string, stamp: string): void {
    try {
        fs.writeFileSync(stampPath, stamp);
    } catch (error) {
        // Only costs a redundant re-apply at the next launch.
        console.warn('[AppIcon] Could not record bundle icon stamp:', error);
    }
}

// IPC handler for changing app icon at runtime
ipcMain.handle('set-app-icon', (_, iconKey: string) => {
    try {
        const iconName = iconKey === 'alt1' ? 'alma-alt1' : 'alma';
        currentAppIconName = iconName;

        const iconPath = getAppIconPath();
        const image = nativeImage.createFromPath(iconPath);

        if (image.isEmpty()) {
            console.error('[AppIcon] Failed to load icon:', iconPath);
            return false;
        }

        // Update main window icon
        if (win && !win.isDestroyed()) {
            win.setIcon(image);
        }

        // Update dock icon on macOS
        if (process.platform === 'darwin' && app.dock) {
            app.dock.setIcon(iconPath);
        }
        // ...and the bundle icon Launchpad / Finder show.
        syncBundleIcon(true);
        // ...and the launcher entry of a Linux AppImage.
        syncDesktopEntryIcon();

        // Keep the tray on Alma's canonical logo even when the optional Dock or
        // taskbar portrait is changed in Settings.
        if (tray && !tray.isDestroyed()) {
            tray.setImage(loadTrayIcon());
        }

        console.log(`[AppIcon] Icon changed to: ${iconName}`);
        return true;
    } catch (error) {
        console.error('[AppIcon] Failed to change icon:', error);
        return false;
    }
});

// Open external URL in default browser IPC handler
ipcMain.handle('open-external-url', async (_, url: string) => {
    try {
        await shell.openExternal(url);
        return true;
    } catch (error) {
        console.error('Failed to open external URL:', error);
        return false;
    }
});

// Show file in file manager (Finder on macOS, Explorer on Windows)
ipcMain.handle('show-item-in-folder', (_, filePath: string) => {
    try {
        shell.showItemInFolder(filePath);
        return true;
    } catch (error) {
        console.error('Failed to show item in folder:', error);
        return false;
    }
});

// Read local file and return as base64 data URL (for rendering local images in markdown)
ipcMain.handle('read-file-as-data-url', async (_, fileUrl: string): Promise<{ success: boolean; dataUrl?: string; error?: string }> => {
    try {
        // Parse file:// URL to get the actual file path
        let filePath: string;
        if (fileUrl.startsWith('file://')) {
            // Use URL API to properly parse the file URL
            const url = new URL(fileUrl);
            filePath = decodeURIComponent(url.pathname);
            // On Windows, remove the leading slash from paths like /C:/...
            if (process.platform === 'win32' && filePath.startsWith('/') && filePath[2] === ':') {
                filePath = filePath.slice(1);
            }
        } else {
            filePath = fileUrl;
        }

        // Check if file exists
        const fs = await import('fs/promises');
        const path = await import('path');

        await fs.access(filePath);

        // Read the file
        const buffer = await fs.readFile(filePath);
        const base64 = buffer.toString('base64');

        // Determine MIME type from extension
        const ext = path.extname(filePath).toLowerCase();
        const mimeTypes: Record<string, string> = {
            '.jpg': 'image/jpeg',
            '.jpeg': 'image/jpeg',
            '.png': 'image/png',
            '.gif': 'image/gif',
            '.webp': 'image/webp',
            '.svg': 'image/svg+xml',
            '.bmp': 'image/bmp',
            '.ico': 'image/x-icon',
        };
        const mimeType = mimeTypes[ext] || 'application/octet-stream';

        return {
            success: true,
            dataUrl: `data:${mimeType};base64,${base64}`,
        };
    } catch (error) {
        console.error('Failed to read file as data URL:', error);
        return {
            success: false,
            error: error instanceof Error ? error.message : 'Unknown error',
        };
    }
});

// Clipboard IPC handlers (bypasses Web API permission issues)
ipcMain.handle('clipboard-write-text', (_, text: string) => {
    try {
        clipboard.writeText(text);
        return true;
    } catch (error) {
        console.error('Failed to write to clipboard:', error);
        return false;
    }
});

ipcMain.handle('clipboard-read-text', () => {
    try {
        return clipboard.readText();
    } catch (error) {
        console.error('Failed to read from clipboard:', error);
        return '';
    }
});

ipcMain.handle('clipboard-write-image', (_, dataURL: string) => {
    try {
        const image = nativeImage.createFromDataURL(dataURL);
        clipboard.writeImage(image);
        return true;
    } catch (error) {
        console.error('Failed to write image to clipboard:', error);
        return false;
    }
});

// Clipboard write with multiple formats (for navigator.clipboard.write polyfill)
ipcMain.handle('clipboard-write', (_, data: { text?: string; html?: string; rtf?: string }) => {
    try {
        clipboard.write({
            text: data.text || '',
            html: data.html || '',
            rtf: data.rtf || '',
        });
        return true;
    } catch (error) {
        console.error('Failed to write to clipboard:', error);
        return false;
    }
});

// Playwright browser installation IPC handlers
ipcMain.handle('playwright-get-status', () => {
    return getInstallStatus();
});

ipcMain.handle('playwright-install', async () => {
    try {
        await installPlaywrightBrowsersIfNeeded();
        return { success: true };
    } catch (error) {
        return { success: false, error: error instanceof Error ? error.message : 'Unknown error' };
    }
});

// Directory selection IPC handler
ipcMain.handle('select-directory', async () => {
    const result = await dialog.showOpenDialog({
        properties: ['openDirectory', 'createDirectory'],
    });
    return result.canceled ? null : result.filePaths[0];
});

// File selection and read IPC handler (for importing settings, etc.)
ipcMain.handle('select-and-read-file', async (_, options?: { filters?: { name: string; extensions: string[] }[] }) => {
    const result = await dialog.showOpenDialog({
        properties: ['openFile'],
        filters: options?.filters || [{ name: 'All Files', extensions: ['*'] }],
    });
    if (result.canceled || result.filePaths.length === 0) {
        return null;
    }
    const filePath = result.filePaths[0];

    // Check if file is binary (ZIP, etc.)
    const isBinary = filePath.toLowerCase().endsWith('.zip');

    if (isBinary) {
        // Read as base64 for binary files
        const buffer = fs.readFileSync(filePath);
        return { filePath, content: buffer.toString('base64'), encoding: 'base64' };
    } else {
        // Read as UTF-8 for text files
        const content = fs.readFileSync(filePath, 'utf-8');
        return { filePath, content, encoding: 'utf-8' };
    }
});

// GitHub Copilot OAuth IPC handlers
ipcMain.handle('copilot-get-auth-message', async (_, headers?: Record<string, string>) => {
    return copilotService.getAuthMessage(headers);
});

ipcMain.handle('copilot-get-copilot-token', async (_, deviceCode: string, headers?: Record<string, string>) => {
    return copilotService.getCopilotToken(deviceCode, headers);
});

ipcMain.handle('copilot-save-copilot-token', async (_, accessToken: string) => {
    const result = await copilotService.saveCopilotToken(accessToken);
    // Clear models cache after login so fresh models are fetched
    copilotService.clearModelsCache();
    return result;
});

ipcMain.handle('copilot-get-token', async (_, headers?: Record<string, string>) => {
    return copilotService.getToken(headers);
});

ipcMain.handle('copilot-get-token-for-account', async (_, accountId: string, headers?: Record<string, string>) => {
    return copilotService.getTokenForAccount(accountId, headers);
});

ipcMain.handle('copilot-logout', async (_, accountId?: string) => {
    const result = await copilotService.logout(accountId);
    // Clear models cache after logout
    copilotService.clearModelsCache();
    return result;
});

ipcMain.handle('copilot-get-user', async (_, accessToken: string) => {
    return copilotService.getUser(accessToken);
});

ipcMain.handle('copilot-is-authenticated', async () => {
    return copilotService.isAuthenticated();
});

ipcMain.handle('copilot-list-accounts', async () => {
    return copilotService.listAccounts();
});

ipcMain.handle('copilot-remove-account', async (_, accountId: string) => {
    await copilotService.removeAccount(accountId);
    copilotService.clearModelsCache();
});

// Claude Subscribe (Pro/Max) OAuth IPC handlers
ipcMain.handle('claude-subscription-get-auth-url', async () => {
    return claudeSubscriptionService.getAuthorizationUrl();
});

ipcMain.handle('claude-subscription-start-authorization', async () => {
    return claudeSubscriptionService.startAuthorization();
});

ipcMain.handle('claude-subscription-complete-authorization', async (_, code: string, codeVerifier?: string) => {
    return claudeSubscriptionService.completeAuthorization(code, codeVerifier);
});

ipcMain.handle('claude-subscription-cancel-authorization', async () => {
    return claudeSubscriptionService.cancelAuthorization();
});

ipcMain.handle('claude-subscription-authorize', async () => {
    return claudeSubscriptionService.authorize();
});

ipcMain.handle('claude-subscription-get-access-token', async () => {
    return claudeSubscriptionService.getAccessToken();
});

ipcMain.handle('claude-subscription-refresh-tokens', async () => {
    return claudeSubscriptionService.refreshTokens();
});

ipcMain.handle('claude-subscription-is-authenticated', async () => {
    return claudeSubscriptionService.isAuthenticated();
});

ipcMain.handle('claude-subscription-is-token-valid', async () => {
    return claudeSubscriptionService.isTokenValid();
});

ipcMain.handle('claude-subscription-logout', async () => {
    return claudeSubscriptionService.logout();
});

ipcMain.handle('claude-subscription-get-models', async () => {
    // Dynamically fetch the live catalog (new models appear automatically);
    // fetchAvailableModels() falls back to the static catalog on failure.
    return claudeSubscriptionService.fetchAvailableModels();
});

ipcMain.handle('claude-subscription-get-user-profile', async () => {
    return claudeSubscriptionService.getUserProfile();
});

ipcMain.handle('claude-subscription-get-quota', async () => {
    return claudeSubscriptionService.getUsageQuota();
});

ipcMain.handle('claude-subscription-get-cli-status', async () => {
    return claudeSubscriptionService.getCliStatus();
});

// MCP OAuth IPC handlers
ipcMain.handle('mcp-oauth-get-status', async (_, serverId: string) => {
    return mcpOAuthManager.getOAuthStatus(serverId);
});

ipcMain.handle('mcp-oauth-revoke', async (_, serverId: string) => {
    mcpOAuthManager.revokeOAuth(serverId);
    return { success: true };
});

ipcMain.handle('mcp-oauth-start', async (_, serverId: string, serverUrl: string) => {
    return mcpOAuthManager.startOAuth(serverId, serverUrl);
});

// Microphone permission IPC handlers
ipcMain.handle('get-microphone-status', async () => {
    if (process.platform === 'darwin') {
        const status = systemPreferences.getMediaAccessStatus('microphone');
        console.log('[Permissions] Microphone status:', status);
        return status; // 'not-determined', 'granted', 'denied', 'restricted', 'unknown'
    }
    return 'granted';
});

ipcMain.handle('request-microphone-permission', async () => {
    if (process.platform === 'darwin') {
        const status = systemPreferences.getMediaAccessStatus('microphone');
        console.log('[Permissions] Microphone access status:', status);

        if (status === 'granted') {
            return { granted: true };
        }

        if (status === 'denied' || status === 'restricted') {
            console.log('[Permissions] Microphone access denied/restricted, need to open System Preferences');
            return { granted: false, status };
        }

        // Status is 'not-determined' or 'unknown', request permission
        console.log('[Permissions] Requesting microphone access...');
        const granted = await systemPreferences.askForMediaAccess('microphone');
        console.log('[Permissions] Microphone access granted:', granted);
        return { granted };
    }
    // On other platforms, assume granted (browser will handle it)
    return { granted: true };
});

ipcMain.handle('open-microphone-settings', async () => {
    if (process.platform === 'darwin') {
        await shell.openExternal('x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone');
    } else if (process.platform === 'win32') {
        // Open Windows 10/11 Privacy Settings for microphone
        await shell.openExternal('ms-settings:privacy-microphone');
    } else if (process.platform === 'linux') {
        // On Linux, try to open the default sound settings (GNOME)
        // This may not work on all desktop environments
        try {
            await shell.openExternal('gnome-control-center sound');
        } catch {
            // Fallback: try to open system settings
            console.log('[Permissions] Could not open sound settings on Linux');
        }
    }
});

// Whisper speech-to-text IPC handlers
ipcMain.handle('whisper-get-status', async () => {
    return {
        initialized: whisperService.isInitialized(),
        currentModel: whisperService.getCurrentModel(),
        downloadedModels: whisperService.getDownloadedModels(),
    };
});

ipcMain.handle('whisper-initialize', async (_, modelId: string, language?: string) => {
    try {
        await whisperService.initialize(modelId, language || 'auto');
        return { success: true };
    } catch (error) {
        console.error('Failed to initialize whisper:', error);
        return { success: false, error: error instanceof Error ? error.message : 'Unknown error' };
    }
});

ipcMain.handle('whisper-transcribe', async (_, audioArray: number[], sampleRate: number) => {
    try {
        // Reconstruct Float32Array from the serialized array
        const audioData = new Float32Array(audioArray);
        const text = await whisperService.transcribe(audioData, sampleRate);
        return { text };
    } catch (error) {
        console.error('Failed to transcribe audio:', error);
        return { text: '', error: error instanceof Error ? error.message : 'Unknown error' };
    }
});

ipcMain.handle('whisper-dispose', async () => {
    whisperService.dispose();
});

// ============================================================================
// Snapshot Service IPC Handlers
// ============================================================================

ipcMain.handle('snapshot-create', async (_, workspaceRoot: string, message: string): Promise<Snapshot> => {
    const service = getSnapshotService(workspaceRoot);
    return service.createSnapshot(message);
});

ipcMain.handle('snapshot-file', async (_, workspaceRoot: string, filePath: string): Promise<string | null> => {
    const service = getSnapshotService(workspaceRoot);
    return service.snapshotFile(filePath);
});

ipcMain.handle('snapshot-list', async (_, workspaceRoot: string): Promise<SnapshotMeta[]> => {
    const service = getSnapshotService(workspaceRoot);
    return service.listSnapshots();
});

ipcMain.handle('snapshot-get', async (_, workspaceRoot: string, snapshotId: string): Promise<Snapshot | null> => {
    const service = getSnapshotService(workspaceRoot);
    return service.getSnapshot(snapshotId);
});

ipcMain.handle('snapshot-diff', async (_, workspaceRoot: string, fromSnapshotId?: string, toSnapshotId?: string): Promise<SnapshotDiff> => {
    const service = getSnapshotService(workspaceRoot);
    return service.getDiff(fromSnapshotId, toSnapshotId);
});

ipcMain.handle('snapshot-rollback', async (_, workspaceRoot: string, snapshotId: string, createBackup?: boolean): Promise<RollbackResult> => {
    const service = getSnapshotService(workspaceRoot);
    return service.rollbackToSnapshot(snapshotId, createBackup ?? true);
});

ipcMain.handle('snapshot-rollback-file', async (_, workspaceRoot: string, filePath: string, snapshotId?: string): Promise<RollbackResult> => {
    const service = getSnapshotService(workspaceRoot);
    return service.rollbackFile(filePath, snapshotId);
});

ipcMain.handle('snapshot-cleanup', async (_, workspaceRoot: string, keepCount?: number): Promise<number> => {
    const service = getSnapshotService(workspaceRoot);
    return service.cleanup(keepCount ?? 50);
});

// Helper to sync all cookies from defaultSession (where login debug windows run,
// to avoid UA-spoof interference) into the shared tool partition that
// WebFetch/WebSearch/BrowserManager now use.
const syncAllCookiesToToolSessions = async () => {
    try {
        const targetSessions = [session.fromPartition(TOOL_BROWSER_PARTITION)];

        const cookies = await session.defaultSession.cookies.get({});
        if (cookies.length === 0) {
            console.log('[CookieSync] No cookies found in defaultSession');
            return;
        }

        for (const cookie of cookies) {
            for (const targetSession of targetSessions) {
                try {
                    const protocol = cookie.secure ? 'https' : 'http';
                    const cookieDomain = cookie.domain?.startsWith('.') ? cookie.domain.substring(1) : cookie.domain || '';
                    if (!cookieDomain) continue;
                    const url = `${protocol}://${cookieDomain}${cookie.path || '/'}`;

                    let sameSite: 'unspecified' | 'no_restriction' | 'lax' | 'strict' = 'unspecified';
                    if (cookie.sameSite === 'lax') sameSite = 'lax';
                    else if (cookie.sameSite === 'strict') sameSite = 'strict';
                    else if (cookie.sameSite === 'no_restriction') sameSite = 'no_restriction';

                    await targetSession.cookies.set({
                        url,
                        name: cookie.name,
                        value: cookie.value,
                        domain: cookie.domain,
                        path: cookie.path || '/',
                        secure: cookie.secure ?? false,
                        httpOnly: cookie.httpOnly ?? false,
                        expirationDate: cookie.expirationDate,
                        sameSite,
                    });
                } catch {
                    // Skip individual cookie errors (e.g., invalid domain)
                }
            }
        }

        console.log(`[CookieSync] Synced ${cookies.length} cookies to tool sessions`);
    } catch (error) {
        console.error('[CookieSync] Failed to sync cookies to tool sessions:', error);
    }
};

// WebFetch debug window - opens a browser window for logging into websites
// This allows WebFetch to access content that requires authentication
ipcMain.handle('webfetch-open-debug-window', async (_, url?: string) => {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    const mainWindow = BrowserWindow.getFocusedWindow() || BrowserWindow.getAllWindows()[0];
    const mainBounds = mainWindow?.getBounds();

    const debugWindow = new BrowserWindow({
        width: mainBounds?.width ?? 1280,
        height: mainBounds?.height ?? 800,
        x: mainBounds?.x,
        y: mainBounds?.y,
        show: true,
        title: 'WebFetch Browser',
        webPreferences: {
            nodeIntegration: false,
            contextIsolation: true,
            session: session.defaultSession,
        },
    });

    // Apply proxy settings to the session
    await applyProxyToSession(debugWindow.webContents.session);

    // Note: Don't spoof User-Agent for login windows - sites may detect the mismatch.
    // Keep native Electron UA for login functionality.

    // When the debug window closes, sync cookies to the tool sessions
    // so that WebFetch and WebSearch can access authenticated content
    debugWindow.on('closed', () => {
        syncAllCookiesToToolSessions();
    });

    // Load the URL or a default blank page
    debugWindow.loadURL(url || 'https://www.google.com/');

    return 'opened';
});

// Helper to sync Google cookies from defaultSession into the shared tool partition.
// The login debug window uses defaultSession (to avoid UA spoofing interference with
// Google login), but the search/fetch tools use TOOL_BROWSER_PARTITION. This carries
// auth cookies over after login.
const syncGoogleCookiesToToolSessions = async () => {
    try {
        const targetSessions = [session.fromPartition(TOOL_BROWSER_PARTITION)];

        // Get all Google cookies from defaultSession
        const cookies = await session.defaultSession.cookies.get({ domain: 'google.com' });
        if (cookies.length === 0) {
            console.log('[Google] No Google cookies found in defaultSession');
            return;
        }

        for (const cookie of cookies) {
            for (const targetSession of targetSessions) {
                const protocol = cookie.secure ? 'https' : 'http';
                const cookieDomain = cookie.domain?.startsWith('.') ? cookie.domain.substring(1) : cookie.domain || 'google.com';
                const url = `${protocol}://${cookieDomain}${cookie.path || '/'}`;

                let sameSite: 'unspecified' | 'no_restriction' | 'lax' | 'strict' = 'unspecified';
                if (cookie.sameSite === 'lax') sameSite = 'lax';
                else if (cookie.sameSite === 'strict') sameSite = 'strict';
                else if (cookie.sameSite === 'no_restriction') sameSite = 'no_restriction';

                await targetSession.cookies.set({
                    url,
                    name: cookie.name,
                    value: cookie.value,
                    domain: cookie.domain,
                    path: cookie.path || '/',
                    secure: cookie.secure ?? false,
                    httpOnly: cookie.httpOnly ?? false,
                    expirationDate: cookie.expirationDate,
                    sameSite,
                });
            }
        }

        console.log(`[Google] Synced ${cookies.length} cookies to tool sessions`);
    } catch (error) {
        console.error('[Google] Failed to sync cookies to tool sessions:', error);
    }
};

// WebSearch debug window - opens Google in a browser window for setting search preferences
// Note: We don't spoof User-Agent here because Google detects the mismatch and blocks login.
// The search tool still uses UA spoofing for scraping, but login windows use native Electron UA.

ipcMain.handle('websearch-open-debug-window', async () => {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    const mainWindow = BrowserWindow.getFocusedWindow() || BrowserWindow.getAllWindows()[0];
    const mainBounds = mainWindow?.getBounds();

    const debugWindow = new BrowserWindow({
        width: mainBounds?.width ?? 1280,
        height: mainBounds?.height ?? 800,
        x: mainBounds?.x,
        y: mainBounds?.y,
        show: true,
        title: 'WebSearch Debug - Google',
        webPreferences: {
            nodeIntegration: false,
            contextIsolation: true,
        },
    });

    // Apply proxy settings to the session
    await applyProxyToSession(debugWindow.webContents.session);

    // Note: Don't spoof User-Agent for login windows - Google detects the mismatch
    // and blocks login. Keep native Electron UA which Google allows.

    // When the debug window closes, sync Google cookies to the tool sessions
    // so that WebSearch and WebFetch can access Google with the authenticated session
    debugWindow.on('closed', () => {
        syncGoogleCookiesToToolSessions();
    });

    // Load Google
    debugWindow.loadURL('https://www.google.com/');

    return 'opened';
});

// WebSearch debug window for Xiaohongshu - opens Xiaohongshu in a browser window for login and preferences
ipcMain.handle('websearch-open-xiaohongshu-debug-window', async () => {
    // Ensure app is ready before creating BrowserWindow
    await app.whenReady();

    const mainWindow = BrowserWindow.getFocusedWindow() || BrowserWindow.getAllWindows()[0];
    const mainBounds = mainWindow?.getBounds();

    const debugWindow = new BrowserWindow({
        width: mainBounds?.width ?? 1280,
        height: mainBounds?.height ?? 800,
        x: mainBounds?.x,
        y: mainBounds?.y,
        show: true,
        title: 'WebSearch Debug - Xiaohongshu',
        webPreferences: {
            nodeIntegration: false,
            contextIsolation: true,
        },
    });

    // Apply proxy settings to the session
    await applyProxyToSession(debugWindow.webContents.session);

    // Note: Don't spoof User-Agent for login windows - sites may detect the mismatch.
    // Keep native Electron UA for login functionality.

    // When the debug window closes, sync cookies to the tool sessions
    // so that WebSearch can access Xiaohongshu with the authenticated session
    debugWindow.on('closed', () => {
        syncAllCookiesToToolSessions();
    });

    // Load Xiaohongshu
    debugWindow.loadURL('https://www.xiaohongshu.com/');

    return 'opened';
});

// Helper to get all Xiaohongshu-related sessions
const getXiaohongshuSessions = () => [session.defaultSession, session.fromPartition(TOOL_BROWSER_PARTITION)];

// Export Xiaohongshu cookies - returns cookies in cookie-editor.com compatible JSON format
// Exports from the shared tool partition since that's what WebSearch tool uses
ipcMain.handle('xiaohongshu-export-cookies', async () => {
    try {
        // Export from the shared tool partition since that's what WebSearch uses for Xiaohongshu
        const webSearchSession = session.fromPartition(TOOL_BROWSER_PARTITION);
        const cookies = await webSearchSession.cookies.get({ domain: 'xiaohongshu.com' });
        // Convert to cookie-editor.com compatible format
        const exportedCookies = cookies.map(cookie => ({
            domain: cookie.domain,
            expirationDate: cookie.expirationDate,
            hostOnly: cookie.hostOnly,
            httpOnly: cookie.httpOnly,
            name: cookie.name,
            path: cookie.path,
            sameSite: cookie.sameSite === 'unspecified' ? 'no_restriction' : cookie.sameSite,
            secure: cookie.secure,
            session: cookie.session,
            storeId: '0',
            value: cookie.value,
        }));
        return { success: true, cookies: exportedCookies };
    } catch (error) {
        console.error('[Xiaohongshu] Failed to export cookies:', error);
        return { success: false, error: String(error) };
    }
});

// Import Xiaohongshu cookies - accepts cookies in cookie-editor.com compatible JSON format
// Imports to ALL sessions: defaultSession + the shared tool partition
ipcMain.handle('xiaohongshu-import-cookies', async (_, cookiesJson: string) => {
    try {
        const cookies = JSON.parse(cookiesJson);
        if (!Array.isArray(cookies)) {
            throw new Error('Invalid cookie format: expected an array');
        }

        const sessions = getXiaohongshuSessions();
        let importedCount = 0;

        for (const cookie of cookies) {
            // Validate required fields
            if (!cookie.name || cookie.value === undefined || !cookie.domain) {
                console.warn('[Xiaohongshu] Skipping invalid cookie:', cookie.name);
                continue;
            }

            // Build the URL for the cookie
            const protocol = cookie.secure ? 'https' : 'http';
            const domain = cookie.domain.startsWith('.') ? cookie.domain.substring(1) : cookie.domain;
            const url = `${protocol}://${domain}${cookie.path || '/'}`;

            // Convert sameSite value
            let sameSite: 'unspecified' | 'no_restriction' | 'lax' | 'strict' = 'unspecified';
            if (cookie.sameSite === 'lax') sameSite = 'lax';
            else if (cookie.sameSite === 'strict') sameSite = 'strict';
            else if (cookie.sameSite === 'no_restriction') sameSite = 'no_restriction';

            // Import to ALL sessions
            for (const sess of sessions) {
                await sess.cookies.set({
                    url,
                    name: cookie.name,
                    value: cookie.value,
                    domain: cookie.domain,
                    path: cookie.path || '/',
                    secure: cookie.secure ?? false,
                    httpOnly: cookie.httpOnly ?? false,
                    expirationDate: cookie.expirationDate,
                    sameSite,
                });
            }
            importedCount++;
        }

        return { success: true, importedCount };
    } catch (error) {
        console.error('[Xiaohongshu] Failed to import cookies:', error);
        return { success: false, error: String(error) };
    }
});

// Clear Xiaohongshu cookies from ALL sessions
ipcMain.handle('xiaohongshu-clear-cookies', async () => {
    try {
        const sessions = getXiaohongshuSessions();
        let totalCleared = 0;

        for (const sess of sessions) {
            const cookies = await sess.cookies.get({ domain: 'xiaohongshu.com' });
            for (const cookie of cookies) {
                if (!cookie.domain) continue;
                const protocol = cookie.secure ? 'https' : 'http';
                const domain = cookie.domain.startsWith('.') ? cookie.domain.substring(1) : cookie.domain;
                const url = `${protocol}://${domain}${cookie.path || '/'}`;
                await sess.cookies.remove(url, cookie.name);
            }
            totalCleared += cookies.length;
        }

        return { success: true, clearedCount: totalCleared };
    } catch (error) {
        console.error('[Xiaohongshu] Failed to clear cookies:', error);
        return { success: false, error: String(error) };
    }
});

// Open file in system's default application IPC handler
ipcMain.handle('open-in-system-preview', async (_, filePath: string) => {
    try {
        console.log('Attempting to open:', filePath);

        // Handle base64 data URLs
        if (filePath.startsWith('data:image/')) {
            const matches = filePath.match(/^data:image\/([a-zA-Z]*);base64,(.*)$/);
            if (matches) {
                const extension = matches[1] || 'png';
                const base64Data = matches[2];

                // Create temporary file
                const tempDir = os.tmpdir();
                const tempFileName = `temp_image_${Date.now()}.${extension}`;
                const tempFilePath = path.join(tempDir, tempFileName);

                // Write base64 data to temporary file
                const buffer = Buffer.from(base64Data, 'base64');
                fs.writeFileSync(tempFilePath, buffer);

                // Open the temporary file
                await shell.openPath(tempFilePath);

                console.log('Successfully opened temp file:', tempFilePath);
                return true;
            }
        }

        // If it's a regular URL, open it in the default browser
        if (filePath.startsWith('http://') || filePath.startsWith('https://')) {
            await shell.openExternal(filePath);
        } else {
            // If it's a local file path, open it with the default application
            await shell.openPath(filePath);
        }

        console.log('Successfully opened:', filePath);
        return true;
    } catch (error) {
        console.error('Failed to open file in system preview:', error);
        return false;
    }
});

// Plugin input box IPC handler
let inputBoxWindow: BrowserWindow | null = null;
let inputBoxResolve: ((value: string | undefined) => void) | null = null;

ipcMain.handle(
    'plugin-show-input-box',
    async (
        _,
        options?: {
            title?: string;
            prompt?: string;
            placeholder?: string;
            value?: string;
        }
    ): Promise<string | undefined> => {
        // Ensure app is ready before creating BrowserWindow
        await app.whenReady();

        return new Promise(resolve => {
            inputBoxResolve = resolve;

            const parentWindow = BrowserWindow.getFocusedWindow() || BrowserWindow.getAllWindows()[0];
            const [parentX, parentY] = parentWindow?.getPosition() || [100, 100];
            const [parentWidth, parentHeight] = parentWindow?.getSize() || [800, 600];

            inputBoxWindow = new BrowserWindow({
                width: 500,
                height: 220,
                x: parentX + Math.floor((parentWidth - 500) / 2),
                y: parentY + Math.floor((parentHeight - 220) / 2),
                parent: parentWindow || undefined,
                modal: true,
                show: false,
                resizable: false,
                minimizable: false,
                maximizable: false,
                frame: false,
                transparent: true,
                webPreferences: {
                    nodeIntegration: false,
                    contextIsolation: true,
                    preload: path.join(__dirname, 'preload.mjs'),
                },
            });

            const title = options?.title || 'Input';
            const prompt = options?.prompt || 'Please enter a value:';
            const placeholder = options?.placeholder || '';
            const value = options?.value || '';

            const html = `
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        * { margin: 0; padding: 0; box-sizing: border-box; }
        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
            background: transparent;
            padding: 16px;
        }
        .container {
            background: #1e1e1e;
            border-radius: 12px;
            padding: 20px;
            box-shadow: 0 8px 32px rgba(0,0,0,0.4);
            border: 1px solid #333;
        }
        h2 {
            color: #fff;
            font-size: 16px;
            margin-bottom: 8px;
            font-weight: 600;
        }
        p {
            color: #999;
            font-size: 13px;
            margin-bottom: 16px;
            line-height: 1.4;
        }
        input {
            width: 100%;
            padding: 10px 12px;
            border: 1px solid #444;
            border-radius: 6px;
            background: #2d2d2d;
            color: #fff;
            font-size: 14px;
            margin-bottom: 16px;
            outline: none;
        }
        input:focus {
            border-color: #0078d4;
        }
        input::placeholder {
            color: #666;
        }
        .buttons {
            display: flex;
            justify-content: flex-end;
            gap: 8px;
        }
        button {
            padding: 8px 16px;
            border-radius: 6px;
            font-size: 13px;
            cursor: pointer;
            border: none;
            font-weight: 500;
        }
        .cancel {
            background: #333;
            color: #fff;
        }
        .cancel:hover {
            background: #444;
        }
        .submit {
            background: #0078d4;
            color: #fff;
        }
        .submit:hover {
            background: #006cbd;
        }
    </style>
</head>
<body>
    <div class="container">
        <h2>${title.replace(/</g, '&lt;').replace(/>/g, '&gt;')}</h2>
        <p>${prompt.replace(/</g, '&lt;').replace(/>/g, '&gt;')}</p>
        <input type="text" id="input" placeholder="${placeholder.replace(/"/g, '&quot;')}" value="${value.replace(/"/g, '&quot;')}" autofocus>
        <div class="buttons">
            <button class="cancel" onclick="cancel()">Cancel</button>
            <button class="submit" onclick="submit()">Submit</button>
        </div>
    </div>
    <script>
        const input = document.getElementById('input');
        input.focus();
        input.select();

        input.addEventListener('keydown', (e) => {
            if (e.key === 'Enter') submit();
            if (e.key === 'Escape') cancel();
        });

        function submit() {
            window.electronAPI?.inputBoxSubmit(input.value);
        }

        function cancel() {
            window.electronAPI?.inputBoxCancel();
        }
    </script>
</body>
</html>`;

            inputBoxWindow.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(html)}`);

            inputBoxWindow.once('ready-to-show', () => {
                inputBoxWindow?.show();
            });

            inputBoxWindow.on('closed', () => {
                if (inputBoxResolve) {
                    inputBoxResolve(undefined);
                    inputBoxResolve = null;
                }
                inputBoxWindow = null;
            });
        });
    }
);

ipcMain.handle('plugin-input-box-submit', (_, value: string) => {
    if (inputBoxResolve) {
        inputBoxResolve(value);
        inputBoxResolve = null;
    }
    inputBoxWindow?.close();
});

ipcMain.handle('plugin-input-box-cancel', () => {
    if (inputBoxResolve) {
        inputBoxResolve(undefined);
        inputBoxResolve = null;
    }
    inputBoxWindow?.close();
});

/**
 * Install alma CLI wrapper to /usr/local/bin/alma
 * Uses the bundled Bun runtime so users don't need Node.js installed
 */
/**
 * Get platform-specific CLI wrapper install paths
 * Returns { wrapperPath, wrapperContent } or null if unsupported
 */
function getCliWrapperConfig(): { wrapperPath: string; wrapperContent: string; bunPath: string; cliSource: string } | null {
    const cliSource = path.join(process.resourcesPath, 'cli', 'alma');
    if (!fs.existsSync(cliSource)) return null;

    const isWin = process.platform === 'win32';
    const bunPath = isWin ? path.join(process.resourcesPath, 'bun', 'bun.exe') : path.join(process.resourcesPath, 'bun', 'bun');

    if (isWin) {
        // Windows: install to %LOCALAPPDATA%\Alma\bin\alma.cmd
        const localAppData = process.env.LOCALAPPDATA || path.join(os.homedir(), 'AppData', 'Local');
        const binDir = path.join(localAppData, 'Alma', 'bin');
        fs.mkdirSync(binDir, { recursive: true });

        // Registry commands can take seconds on managed Windows machines. Run
        // this best-effort setup asynchronously so app startup and every window
        // remain responsive.
        void ensureWindowsUserPath(binDir);

        return {
            wrapperPath: path.join(binDir, 'alma.cmd'),
            wrapperContent: `@echo off\r\n"${bunPath}" "${cliSource}" %*\r\n`,
            bunPath,
            cliSource,
        };
    }

    // macOS / Linux: install to ~/.local/bin/alma (user-writable, no sudo needed)
    const binDir = path.join(os.homedir(), '.local', 'bin');
    fs.mkdirSync(binDir, { recursive: true });
    return {
        wrapperPath: path.join(binDir, 'alma'),
        wrapperContent: posixCliWrapperContent(bunPath, cliSource, process.env.APPIMAGE),
        bunPath,
        cliSource,
    };
}

async function ensureWindowsUserPath(binDir: string): Promise<void> {
    try {
        let pathValue = '';
        try {
            const { stdout } = await execFileAsync('reg', ['query', 'HKCU\\Environment', '/v', 'PATH'], {
                encoding: 'utf-8',
                timeout: 10_000,
                windowsHide: true,
            });
            if (stdout.toLowerCase().includes(binDir.toLowerCase())) return;
            pathValue = stdout.match(/PATH\s+REG_(?:EXPAND_)?SZ\s+(.*)/i)?.[1]?.trim() || '';
        } catch {
            // PATH value does not exist yet.
        }
        const newPath = pathValue ? `${pathValue};${binDir}` : binDir;
        await execFileAsync('reg', ['add', 'HKCU\\Environment', '/v', 'PATH', '/t', 'REG_EXPAND_SZ', '/d', newPath, '/f'], {
            timeout: 10_000,
            windowsHide: true,
        });
        await execFileAsync('setx', ['ALMA_PATH_UPDATED', '1'], { timeout: 10_000, windowsHide: true }).catch(() => undefined);
        console.log('[CLI] Added to user PATH:', binDir);
    } catch (err) {
        console.warn('[CLI] Failed to add to PATH:', err instanceof Error ? err.message : err);
    }
}

function installCliWrapper(): void {
    if (!app.isPackaged) return;

    try {
        const config = getCliWrapperConfig();
        if (!config) {
            console.log('[CLI] CLI script not found in resources, skipping');
            return;
        }

        const { wrapperPath, wrapperContent } = config;

        // Check if wrapper already exists with same content
        if (fs.existsSync(wrapperPath)) {
            const existing = fs.readFileSync(wrapperPath, 'utf-8');
            if (existing === wrapperContent) return;
        }

        fs.writeFileSync(wrapperPath, wrapperContent, { mode: 0o755 });
        console.log('[CLI] Installed alma CLI wrapper to', wrapperPath);
    } catch (error: unknown) {
        const msg = error instanceof Error ? error.message : String(error);
        if (!msg.includes('EACCES') && !msg.includes('EPERM')) {
            console.warn('[CLI] Failed to install CLI wrapper:', msg);
        }
    }
}

app.whenReady().then(async () => {
    logStartup('app.whenReady() triggered');

    // Set up permission handler for media access (microphone, camera)
    logStartup('Setting up permission handler...');
    session.defaultSession.setPermissionRequestHandler((_webContents, permission, callback) => {
        const allowedPermissions = ['media', 'microphone', 'audio'];
        if (allowedPermissions.includes(permission)) {
            callback(true);
        } else {
            callback(false);
        }
    });
    logStartup('Permission handler set');

    // Fix PATH before starting API server
    // This is needed for MCP servers and Bash tool to find executables in /opt/homebrew/bin, etc.
    logStartup('Starting PATH fix...');
    ensurePathFixed();
    logStartup('PATH fix completed');

    // Pre-compile the Swift focused-window probe binary so the first
    // QuickChat open doesn't eat the compile cost (~5-10s cold).
    warmProbeBinary();

    // Set up the floating notification manager. The panel window itself is
    // lazy-created on first `notify()` so this is just IPC wiring. We pass
    // the preload path in because the manager runs in the bundled ESM main
    // process where `__dirname` is unavailable.
    initNotificationsManager({
        rendererDist: RENDERER_DIST,
        viteDevServerUrl: VITE_DEV_SERVER_URL,
        preloadPath: path.join(__dirname, '../preload/index.js'),
    });

    // Install CLI wrapper to /usr/local/bin/alma (packaged app only)
    installCliWrapper();

    // Client-only (Settings → Remote Access, or --client-only): this computer
    // runs no Alma backend — no API server, no local database writes, no
    // agents — and goes straight to a remembered host.
    clientOnlyMode = clientOnlyRequested(process.argv, readRemoteLaunch());
    if (clientOnlyMode) {
        logStartup('Client-only mode: not starting the local backend');
        installClientOnlyMenu();
        await openLaunchTarget();
        initializeAutoUpdater();
        return;
    }

    // Start API server. If this fails, the renderer has nothing to talk to —
    // every fetch becomes a connection error, `apiServer.getPort()` falls
    // back to the constructor default of 23001 (nothing is listening there),
    // and the app silently looks "empty / fresh install" to the user. Retry
    // a couple of times, then surface the failure instead of continuing into
    // `createWindow()` with a broken backend.
    logStartup('Creating APIServer...');
    apiServer = new APIServer();
    logStartup('APIServer created, starting...');
    let apiServerStarted = false;
    let lastApiServerError: unknown;
    const API_SERVER_MAX_ATTEMPTS = 3;
    for (let attempt = 1; attempt <= API_SERVER_MAX_ATTEMPTS; attempt++) {
        try {
            const port = await apiServer.start();
            logStartup(`API server started on port ${port} (attempt ${attempt})`);

            // Store server info for renderer process
            process.env.API_SERVER_PORT = port.toString();

            // Set OAuth redirect port to match actual server port
            setOAuthServerPort(port);
            apiServerStarted = true;
            break;
        } catch (error) {
            lastApiServerError = error;
            console.error(`Failed to start API server (attempt ${attempt}/${API_SERVER_MAX_ATTEMPTS}):`, error);
            if (attempt < API_SERVER_MAX_ATTEMPTS) {
                await new Promise(resolve => setTimeout(resolve, 500 * attempt));
            }
        }
    }

    if (!apiServerStarted) {
        const message = lastApiServerError instanceof Error ? lastApiServerError.message : String(lastApiServerError ?? 'unknown error');
        dialog.showErrorBox(
            'Alma failed to start',
            `The local API server could not start after ${API_SERVER_MAX_ATTEMPTS} attempts.\n\n${message}\n\nPlease quit any other Alma instance and try again.`
        );
        noteQuitReason('api-server-failed', { message });
        app.quit();
        return;
    }

    // Load saved icon preference from settings
    try {
        const savedSettings = databaseService.getSettings();
        if (savedSettings) {
            const parsed = JSON.parse(savedSettings.settingsData);
            const iconKey = parsed?.general?.appIcon;
            if (iconKey === 'alt1') {
                currentAppIconName = 'alma-alt1';
            }
        }
    } catch (error) {
        console.warn('[AppIcon] Failed to load saved icon preference:', error);
    }

    // Also covers an entry created after the icon was chosen.
    syncDesktopEntryIcon();

    if (process.platform === 'darwin' && app.dock) {
        const dockIconPath = getAppIconPath('darwin');
        if (fs.existsSync(dockIconPath)) {
            app.dock.setIcon(dockIconPath);
        }
        // An update replaces the bundle and drops a custom Launchpad icon.
        syncBundleIcon(false);

        // Apply hideDockIcon setting on startup
        try {
            const savedSettings = databaseService.getSettings();
            if (savedSettings?.settingsData) {
                const parsed = JSON.parse(savedSettings.settingsData);
                if (parsed?.general?.hideDockIcon) {
                    app.dock.hide();
                    logStartup('Dock icon hidden (menu bar only mode)');
                }
            }
        } catch (error) {
            console.error('Failed to apply hideDockIcon setting on startup:', error);
        }
    }

    apiServerReady = true;
    installApplicationMenu();
    // The local window, or straight into the host the user was last in (no
    // local window flashes first; an unreachable host falls back to it).
    void openLaunchTarget();
    logStartup('Launch window opening');

    // Create system tray (unless the user hid the icon in Settings)
    if (readTrayIconHiddenSetting()) {
        logStartup('Tray icon hidden by setting');
    } else {
        createTray();
        logStartup('Tray created');
    }

    // Register default quick chat shortcut
    const defaultShortcut = getDefaultQuickChatShortcut();
    registerQuickChatShortcut(defaultShortcut);

    // Appshots (1:1 Codex feature). The Swift daemon owns the modifier
    // monitor + ScreenCaptureKit shot. Goal: hotkey is LIVE the moment
    // alma's UI is interactive, not 2-3s later after a daemon cold start.
    //
    // Two parallel kickoffs (both fire-and-forget, both idempotent —
    // ComputerUseManager guards against double-spawn):
    //   (a) prewarm: spawn the AlmaComputerUse helper *immediately*
    //       (no setTimeout, no waiting for window-ready). The daemon
    //       takes ~400ms-1s to bind its Unix socket and become ready;
    //       starting that work right now means it's running by the
    //       time the user's first interaction lands.
    //   (b) restore: as soon as we've read the saved hotkey from
    //       settings, ask the daemon to arm it. If the daemon hasn't
    //       finished spawning yet, `call()` polls every 100ms and the
    //       arm command lands on the first available tick.
    registerAppshotIpc();
    registerWindowCaptureIpc();
    registerSimulatorWindowIpc({
        preload: path.join(__dirname, '../preload/index.js'),
        devServerURL: VITE_DEV_SERVER_URL,
        rendererDist: RENDERER_DIST,
        mainWindow: () => win,
    });
    prewarmShutterSound();
    void appshotService.prewarm().then(r => {
        if (!r.ok) console.warn('[Appshots] prewarm failed:', r.error);
    });
    try {
        const savedSettings = databaseService.getSettings();
        const parsed = savedSettings ? JSON.parse(savedSettings.settingsData) : {};
        const hotkey = (parsed?.appshots?.hotkey as AppshotHotkey | null | undefined) ?? null;
        void appshotService.restore(hotkey).then((s: AppshotState) => {
            logStartup(`Appshots restored: hotkey=${s.configuredHotkey ?? 'none'} supported=${s.supported}`);
        });
    } catch (error) {
        console.warn('[Appshots] failed to restore configured hotkey:', error);
    }

    // Initialize prompt app shortcuts from database
    initializePromptAppShortcuts();

    initializeAutoUpdater();

    // Install Playwright browsers in the background
    // This is needed for webSearch and webFetch tools
    installPlaywrightBrowsersIfNeeded().catch(err => {
        console.error('Background Playwright installation failed:', err);
    });

    // Notify renderer of Playwright install status changes
    onInstallStatusChange((status: PlaywrightInstallStatus) => {
        if (win && !win.isDestroyed()) {
            win.webContents.send('playwright-install-status', status);
        }
    });
});

// Last-resort main-process guards. Since Node 15 an unhandled promise
// rejection CRASHES the process by default, so in a promise-heavy main any
// missed .catch() makes the whole app vanish (user-visible "闪退") with no
// trace. Log to console + a userData crash log + Sentry, and keep running —
// for a long-lived desktop app staying alive beats dying silently.
//
// A dead stdout/stderr (the launching terminal went away) turns this guard into
// a loop: console.error throws EIO/EPIPE as an uncaughtException, which lands
// here and calls console.error again. One dev instance wrote 209,634 "write
// EIO" entries (213 MB) to main-crash.log in a single minute. So a broken
// console is never written to again, repeats of one error are counted instead
// of logged, and the file is capped.
const MAIN_CRASH_LOG_MAX_BYTES = 5 * 1024 * 1024;
let mainGuardConsoleBroken = false;
let lastMainGuardDetail = '';
let lastMainGuardRepeats = 0;
const isBrokenConsoleError = (err: unknown): boolean => {
    const code = (err as { code?: unknown } | null)?.code;
    return (code === 'EIO' || code === 'EPIPE') && err instanceof Error && /stream_base_commons|afterWriteDispatched/.test(err.stack ?? '');
};
const logMainGuard = (kind: string, err: unknown) => {
    const detail = err instanceof Error ? (err.stack ?? err.message) : String(err);
    if (isBrokenConsoleError(err)) mainGuardConsoleBroken = true;
    if (detail === lastMainGuardDetail) {
        lastMainGuardRepeats += 1;
        return;
    }
    const repeats = lastMainGuardRepeats;
    lastMainGuardDetail = detail;
    lastMainGuardRepeats = 0;
    if (!mainGuardConsoleBroken) {
        try {
            console.error(`[MainGuard] ${kind}:`, detail);
        } catch {
            mainGuardConsoleBroken = true;
        }
    }
    try {
        const logPath = path.join(app.getPath('userData'), 'main-crash.log');
        try {
            if (fs.statSync(logPath).size > MAIN_CRASH_LOG_MAX_BYTES) fs.renameSync(logPath, `${logPath}.1`);
        } catch {
            /* no file yet */
        }
        const repeatNote = repeats > 0 ? `${new Date().toISOString()} (previous entry repeated ${repeats} more times)\n` : '';
        fs.appendFileSync(logPath, `${repeatNote}${new Date().toISOString()} ${kind}: ${detail}\n`);
    } catch {
        /* best-effort */
    }
    captureError(err, `[MainGuard] ${kind}`);
};
// Without an 'error' listener a write to a closed terminal surfaces as an
// uncaughtException on every later console call.
for (const stream of [process.stdout, process.stderr]) {
    stream?.on?.('error', (err: NodeJS.ErrnoException) => {
        if (err?.code === 'EIO' || err?.code === 'EPIPE') mainGuardConsoleBroken = true;
    });
}
process.on('unhandledRejection', reason => logMainGuard('unhandledRejection', reason));
process.on('uncaughtException', err => logMainGuard('uncaughtException', err));

// Track intentional quit vs crash
let isIntentionalQuit = false;
// True while a crashed renderer is awaiting its replacement window, so the
// Windows/Linux quit-on-last-window path knows not to shut the app down.
let pendingRendererRecovery = false;

// Repeated Network Service crashes are unrecoverable; a single one is not.
//
// "Repeated" has to mean "in quick succession". This counter only ever went up,
// so three crashes spread across a whole day of use — each one individually
// recovered from without the user noticing — added up to a relaunch, which the
// user experiences as the app quitting on them mid-session for no reason.
let networkServiceCrashes = 0;
let lastNetworkServiceCrashAt = 0;
const NETWORK_SERVICE_CRASH_LIMIT = 3;
const NETWORK_SERVICE_CRASH_WINDOW_MS = 5 * 60 * 1000;

/**
 * A child process going away is not automatically an incident.
 *
 * These handlers borrowed logMainGuard, which exists for uncaught exceptions
 * and therefore reports every call to Sentry as a production error. So the
 * routine SIGTERM that Chromium sends its own GPU process while the app shuts
 * down arrived as `Error: type=GPU reason=killed exitCode=15` — an error report
 * for the app closing normally. That is worse than untidy: this noise is what
 * makes the genuine crashes hard to find in the very reports we go to when a
 * user says the app vanished mid-task.
 *
 * The distinction that matters is the signal. exitCode 15 is SIGTERM, someone
 * asking the process politely to stop, which during shutdown is exactly what
 * should happen. A child killed by SIGKILL (9) was NOT asked — that is the OS
 * reclaiming memory under pressure, which is real evidence and keeps being
 * reported.
 */
// Windows session teardown: when the user logs off / Windows shuts down, the
// window station closes and child processes die with
// STATUS_DLL_INIT_FAILED_LOGOFF (0xC000026B, -1073741205 as a signed int32) —
// reported by Chromium as reason=crashed. That is the Windows analogue of the
// SIGTERM-during-shutdown case above (Sentry ALMA-42J: 8 GPU "crashes" in an
// hour, all one machine logging off), not evidence of anything wrong.
const STATUS_DLL_INIT_FAILED_LOGOFF = -1073741205;
// STATUS_CONTROL_C_EXIT (0xC000013A): the process exited because of a console
// control event — Windows shutdown/logoff/CTRL_CLOSE tearing processes down.
// Chromium reports the renderer as reason=killed with this code (Sentry
// ALMA-4TD). Like the logoff status above, this is Windows ending the session,
// not the app crashing.
const STATUS_CONTROL_C_EXIT = -1073741510;

const isRoutineProcessExit = (reason: string, exitCode: number): boolean =>
    isIntentionalQuit ||
    reason === 'clean-exit' ||
    (reason === 'killed' && exitCode === 15) ||
    exitCode === STATUS_DLL_INIT_FAILED_LOGOFF ||
    exitCode === STATUS_CONTROL_C_EXIT;

const logProcessGone = (kind: string, summary: string, reason: string, exitCode: number): void => {
    if (isRoutineProcessExit(reason, exitCode)) {
        console.log(`[CrashRecovery] ${kind}: ${summary} — routine shutdown, not an incident.`);
        return;
    }
    logMainGuard(kind, summary);
};

// Auto-relaunch on crash (renderer/GPU process gone)
app.on('render-process-gone', (_event, _webContents, details) => {
    logProcessGone('render-process-gone', `reason=${details.reason} exitCode=${details.exitCode}`, details.reason, details.exitCode);
    if (!isIntentionalQuit) {
        // Always try to recreate window, even on clean-exit (network service crash causes clean-exit)
        console.log('[CrashRecovery] Render process lost, recreating window in 2s...');
        // Hold off quit-on-last-window until recovery has run: on Windows/Linux
        // a crash that also tears the window down would otherwise fire
        // window-all-closed → app.quit() BEFORE this 2s timer — turning a
        // recoverable renderer crash into a full app exit.
        pendingRendererRecovery = true;
        setTimeout(() => {
            if (isIntentionalQuit) {
                pendingRendererRecovery = false;
                return;
            }
            const staleWin = win;
            createWindow()
                .then(() => {
                    // Destroy the crashed shell AFTER the replacement exists so
                    // the window count never touches zero mid-recovery.
                    if (staleWin && staleWin !== win && !staleWin.isDestroyed()) {
                        staleWin.destroy();
                    }
                })
                .catch(err => {
                    console.error('[CrashRecovery] Failed to recreate window, relaunching:', err);
                    noteQuitReason('relaunch:renderer-recovery-failed', { error: String(err) });
                    app.relaunch();
                    app.exit(0);
                })
                .finally(() => {
                    pendingRendererRecovery = false;
                });
        }, 2000);
    }
});

app.on('child-process-gone', (_event, details) => {
    // A non-network Utility process (Audio Service, Storage Service…) going
    // away is a non-incident by this handler's own logic below — Chromium
    // restarts it and the app continues. Reporting it to Sentry anyway made
    // the Windows Audio Service's routine idle-kill (reason=killed exitCode=1,
    // 12 events in 6h) an escalating "error" that buries real crashes. Keep
    // those on the console only; everything else still reports.
    const isNonNetworkUtility = details.type === 'Utility' && !/network/i.test(details.name ?? '');
    if (isNonNetworkUtility) {
        console.log(
            `[CrashRecovery] child-process-gone: type=${details.type} name=${details.name ?? ''} reason=${details.reason} exitCode=${details.exitCode}`
        );
    } else {
        logProcessGone(
            'child-process-gone',
            `type=${details.type} name=${details.name ?? ''} reason=${details.reason} exitCode=${details.exitCode}`,
            details.reason,
            details.exitCode
        );
    }
    if (!isIntentionalQuit && (details.reason === 'crashed' || details.reason === 'launch-failed' || details.reason === 'abnormal-exit')) {
        if (details.type === 'Utility') {
            // Utility is a FAMILY, not one process: Network Service, Audio
            // Service, Storage Service… Quitting the app for any of them turned
            // a hiccup Chromium recovers from on its own into the "app went
            // unresponsive and exited mid-task" Windows reports — an audio
            // service crash has nothing to do with whether a task can continue.
            //
            // Chromium restarts these itself. Only a Network Service that keeps
            // dying is genuinely unrecoverable, so relaunch is reserved for
            // that, and only after it has failed repeatedly: a single crash
            // during a task must never cost the user their run.
            const name = details.name ?? '';
            const isNetwork = /network/i.test(name);
            if (!isNetwork) {
                console.log(`[CrashRecovery] ${details.type} "${name}" crashed — Chromium will restart it; app continues.`);
                return;
            }
            const now = Date.now();
            if (now - lastNetworkServiceCrashAt > NETWORK_SERVICE_CRASH_WINDOW_MS) networkServiceCrashes = 0;
            lastNetworkServiceCrashAt = now;
            networkServiceCrashes += 1;
            if (networkServiceCrashes < NETWORK_SERVICE_CRASH_LIMIT) {
                console.log(
                    `[CrashRecovery] Network Service crash ${networkServiceCrashes}/${NETWORK_SERVICE_CRASH_LIMIT} — letting Chromium restart it; app continues.`
                );
                return;
            }
            console.log(
                `[CrashRecovery] Network Service crashed ${networkServiceCrashes}× within ${NETWORK_SERVICE_CRASH_WINDOW_MS / 1000}s — relaunching app.`
            );
            noteQuitReason('relaunch:network-service-crashes', { crashes: networkServiceCrashes });
            app.relaunch();
            app.exit(0);
        }
        // GPU (and other) crashes: Chromium restarts the GPU process itself and
        // falls back to software rendering after repeated crashes. A full app
        // relaunch here turned that recoverable hiccup into a visible app exit.
    }
});

// `app.willQuit` plugin/shell hooks run once per quit attempt. Electron's
// before-quit is synchronous, so the first pass defers the quit, awaits the
// hooks (bounded — a hung plugin must not wedge Cmd+Q or an update install),
// and re-issues app.quit(); the second pass falls through to the cleanup below.
const APP_WILL_QUIT_HOOK_TIMEOUT_MS = 3000;
let willQuitHooksSettled = false;
async function runAppWillQuitHooks(): Promise<{ cancel?: boolean }> {
    const output: { cancel?: boolean } = {};
    let timer: NodeJS.Timeout | undefined;
    try {
        await Promise.race([
            pluginHooks.trigger('app.willQuit', {}, output),
            new Promise<void>(resolve => {
                timer = setTimeout(() => {
                    console.warn(`[Plugins] app.willQuit hooks did not settle within ${APP_WILL_QUIT_HOOK_TIMEOUT_MS}ms; quitting anyway`);
                    resolve();
                }, APP_WILL_QUIT_HOOK_TIMEOUT_MS);
            }),
        ]);
    } catch (error) {
        console.error('[Plugins] app.willQuit hook error:', error);
    } finally {
        if (timer) clearTimeout(timer);
    }
    return output;
}

// Clean up on app quit
app.on('before-quit', event => {
    if (!willQuitHooksSettled && pluginHooks.getHooks('app.willQuit').length > 0) {
        event.preventDefault();
        isIntentionalQuit = true;
        void runAppWillQuitHooks().then(({ cancel }) => {
            if (cancel) {
                console.log('[Plugins] Quit cancelled by an app.willQuit hook');
                isIntentionalQuit = false;
                return;
            }
            willQuitHooksSettled = true;
            app.quit();
        });
        return;
    }
    isIntentionalQuit = true;
    // Unregister all global shortcuts
    globalShortcut.unregisterAll();

    // Flush the activity recorder so the current open session (if any) is
    // closed cleanly with a proper ended_at rather than being recovered by
    // the "close leftover open sessions" path on next startup.
    try {
        apiServer?.getActivityRecorderService?.()?.stop();
    } catch (err) {
        console.error('[ActivityRecorder] stop on before-quit failed:', err);
    }

    // Destroy tray
    destroyTray();

    // Stop periodic OAuth token refresh
    mcpOAuthManager.stopPeriodicRefresh();

    // Clean up all ACP sessions
    acpSessionManager.cleanupAllSessions().catch(error => {
        console.error('[ACP] Error cleaning up sessions on quit:', error);
    });
});
