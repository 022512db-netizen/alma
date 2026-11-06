/// <reference types="@electron-forge/plugin-vite/forge-vite-env" />

// Vite raw imports (used to embed the remote daemon source as a string)
declare module '*?raw' {
    const content: string;
    export default content;
}

declare namespace NodeJS {
    interface ProcessEnv {
        /**
         * The built directory structure
         *
         * ```tree
         * ├─┬ .vite
         * │ ├─┬ build
         * │ │ ├── main.js
         * │ │ └── preload.js
         * │ └─┬ renderer
         * │   └─┬ main_window
         * │     └── index.html
         * ```
         */
        APP_ROOT: string;
        /** /dist/ or /public/ */
        VITE_PUBLIC: string;
    }
}

// Used in Renderer process, expose in `preload.ts`
interface Window {
    ipcRenderer: import('electron').IpcRenderer;
    windowControls: {
        minimize: () => Promise<void>;
        maximize: () => Promise<boolean>;
        fullscreen: () => Promise<boolean>;
        close: () => Promise<void>;
        isMaximized: () => Promise<boolean>;
        isFullScreen: () => Promise<boolean>;
        isFocused: () => Promise<boolean>;
        /** Grow the window (never past the screen) to at least this width; false when nothing changed. */
        ensureWidth: (requiredWidth: number) => Promise<boolean>;
        /** Undo the last ensureWidth if the window is still exactly as it left it. */
        restoreAutoWidth: () => Promise<boolean>;
        setTrafficLightsVisible: (visible: boolean) => Promise<void>;
        getTrafficLightsMode: () => Promise<'overlay' | 'dom'>;
        showTilingMenu: (x: number, y: number) => Promise<boolean>;
        reportTrafficLightRects: (rects: Array<{ x: number; y: number; width: number; height: number }>) => Promise<boolean>;
        getTrafficLightFrames: () => Promise<Array<{ x: number; y: number; width: number; height: number }>>;
        onTrafficLightsHover: (callback: (hovered: boolean) => void) => () => void;
        syncSquareCorners: () => Promise<void>;
        onFocusChange: (callback: (focused: boolean) => void) => () => void;
    };
    platform: {
        get: () => Promise<string>;
        windowControlsHidden?: () => Promise<boolean>;
    };
    apiServer: {
        getInfo: () => Promise<{ port: number | null; baseURL: string | null }>;
    };
    settingsWindow: {
        open: (initialTab?: string) => Promise<string>;
        close: () => Promise<void>;
        getInitialTab: () => Promise<string | null>;
        onTabChange: (callback: (tab: string) => void) => () => void;
    };
    almaRemoteHandoff: {
        open: (pairingLink: string, options?: { remember?: boolean; label?: string }) => Promise<void>;
        canRemember: () => Promise<boolean>;
        listSaved: () => Promise<import('./remoteHandoffHosts').SavedRemoteHost[]>;
        openSaved: (id: string) => Promise<void>;
        forget: (id: string) => Promise<void>;
    };
    almaRemoteLaunch?: {
        pendingNotice: () => Promise<{ hostId: string; host: string; error: string } | null>;
        onFailed: (callback: (notice: { hostId: string; host: string; error: string }) => void) => () => void;
        retry: (hostId: string) => Promise<void>;
        relaunch: () => Promise<void>;
    };
    almaHerdrRemote: {
        info: () => Promise<{ token: string; canRemember: boolean; hosts: import('./remoteHandoffHosts').SavedRemoteHost[] }>;
        add: (pairingLink: string, label?: string) => Promise<import('./remoteHandoffHosts').SavedRemoteHost>;
        rename: (id: string, label: string) => Promise<void>;
        forget: (id: string) => Promise<void>;
        connect: (id: string) => Promise<void>;
        status: (id: string) => Promise<import('./herdr-remote/tunnel').HostTunnelStatus>;
        reconnect: (id: string) => Promise<void>;
        onStatus: (callback: (event: { id: string; status: import('./herdr-remote/tunnel').HostTunnelStatus }) => void) => () => void;
        alert: (alert: import('./herdr/desktop-alerts').HerdrDesktopAlert) => void;
        badge: (count: number) => void;
    };
    almaDeepLink: {
        pending: () => Promise<string | null>;
        onOpen: (callback: (url: string) => void) => () => void;
    };
    appshots: {
        getState: () => Promise<{
            supported: boolean;
            platform: NodeJS.Platform;
            configuredHotkey: 'DoubleCommand' | 'DoubleOption' | 'DoubleShift' | 'BothCommand' | 'BothOption' | 'BothShift' | null;
            isActive: boolean;
            error?: { code: string; message: string } | null;
        }>;
        setHotkey: (hotkey: 'DoubleCommand' | 'DoubleOption' | 'DoubleShift' | 'BothCommand' | 'BothOption' | 'BothShift' | null) => Promise<{
            supported: boolean;
            platform: NodeJS.Platform;
            configuredHotkey: 'DoubleCommand' | 'DoubleOption' | 'DoubleShift' | 'BothCommand' | 'BothOption' | 'BothShift' | null;
            isActive: boolean;
            error?: { code: string; message: string } | null;
        }>;
        captureNow: () => Promise<boolean>;
        prewarm: () => Promise<{ ok: boolean; error?: string }>;
        onStarting: (callback: (payload: { requestId: string }) => void) => () => void;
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
        ) => () => void;
        onFailed: (callback: (payload: { requestId: string; reason: string; message?: string }) => void) => () => void;
        onContextUpdate: (callback: (payload: { imagePath: string; axText: string }) => void) => () => void;
    };
    windowCapture: {
        begin?: () => Promise<{ ok: boolean }>;
        capturePage: (opts?: { preferNative?: boolean }) => Promise<{ ok: boolean; dataUrl?: string; scaleFactor?: number; native?: boolean; error?: string }>;
        copyImage: (dataUrl: string) => Promise<{ ok: boolean; error?: string }>;
        saveImage: (dataUrl: string, defaultFileName?: string) => Promise<{ ok: boolean; canceled?: boolean; filePath?: string; error?: string }>;
        pickWallpaper: () => Promise<{ ok: boolean; canceled?: boolean; dataUrl?: string; error?: string }>;
        getWallpaper: () => Promise<{ ok: boolean; dataUrl?: string }>;
        clearWallpaper: () => Promise<{ ok: boolean }>;
        onCaptureRequest: (callback: (payload: { requestId: string; options: Record<string, unknown> }) => void) => () => void;
        sendResult: (payload: { requestId: string; ok: boolean; dataUrl?: string; error?: string }) => Promise<void>;
    };
    moreMenu: {
        open: (payload: { clientRect: { x: number; y: number; width: number; height: number }; showExternalThreads?: boolean }) => Promise<string>;
        close: () => Promise<void>;
        cancelClose: () => Promise<void>;
        scheduleClose: () => Promise<void>;
        reportSize: (width: number, height: number) => Promise<void>;
        emit: (action: string, payload?: unknown) => Promise<void>;
        prewarm: () => Promise<void>;
        onSetAnchor: (callback: (data: { arrowOffsetX: number; showExternalThreads: boolean }) => void) => () => void;
        onHide: (callback: () => void) => () => void;
        onShowInApp: (
            callback: (data: { clientRect: { x: number; y: number; width: number; height: number }; showExternalThreads: boolean }) => void
        ) => () => void;
        onHideInApp: (callback: () => void) => () => void;
        onAction: (callback: (data: { action: string; payload?: unknown }) => void) => () => void;
        onState: (callback: (state: 'open' | 'closed') => void) => () => void;
    };
    quickChatWindow: {
        toggle: () => Promise<string>;
        close: () => Promise<void>;
        hide: () => Promise<string>;
        expand: (threadId?: string, options?: { selectedMCPServers?: string[]; selectedTools?: string[] | '__auto__' }) => Promise<string>;
        updateShortcut: (shortcut: string) => Promise<boolean>;
        initializeShortcut: (shortcut?: string) => Promise<boolean>;
        onFocusInput: (callback: () => void) => () => void;
        setClickThrough: (enabled: boolean) => Promise<boolean>;
        getClickThrough: () => Promise<boolean>;
        onClickThroughChanged: (callback: (enabled: boolean) => void) => () => void;
        onNeedsAccessibilityPermission: (callback: () => void) => () => void;
    };
    permissions: {
        getAll: () => Promise<import('./services/platformPermissions').PlatformPermissions>;
        request: (key: import('./services/platformPermissions').PermissionKey) => Promise<import('./services/platformPermissions').PlatformPermissions>;
        openSettings: (key: import('./services/platformPermissions').PermissionKey) => Promise<void>;
        onStatusChanged: (callback: (perms: import('./services/platformPermissions').PlatformPermissions) => void) => () => void;
    };
    accessibility: {
        getStatus: () => Promise<'granted' | 'denied' | 'unsupported'>;
        triggerSystemPrompt: () => Promise<'granted' | 'denied' | 'unsupported'>;
        openSettings: () => Promise<void>;
        startFlow: (opts?: { sourceFrame?: { x: number; y: number; width: number; height: number } }) => Promise<'started' | 'already-granted' | 'unsupported'>;
        closeOverlay: () => Promise<void>;
        onStatusChanged: (callback: (status: 'granted' | 'denied' | 'unsupported') => void) => () => void;
        startDrag: () => void;
        revealInFinder: () => Promise<boolean>;
    };
    systemFile: {
        openInPreview: (filePath: string) => Promise<boolean>;
        openExternal: (url: string) => Promise<boolean>;
        showItemInFolder: (filePath: string) => Promise<boolean>;
        readAsDataUrl: (fileUrl: string) => Promise<{ success: boolean; dataUrl?: string; error?: string }>;
    };
    galleryWindow: {
        open: (imageId?: string) => Promise<string>;
        close: () => Promise<void>;
        navigateToThread: (threadId: string) => Promise<string>;
        onNavigateToImage: (callback: (imageId: string) => void) => () => void;
    };
    lightboxWindow: {
        open: (params: {
            images: Array<{
                id: string;
                mediaType: string;
                filename?: string;
                threadId?: string;
                threadTitle?: string;
                messageId?: string;
                partIndex?: number;
                createdAt?: string;
                url?: string;
                mermaidSource?: string;
                herdrChat?: string;
            }>;
            currentIndex: number;
            totalCount?: number;
            hasMore?: boolean;
            annotate?: boolean;
        }) => Promise<string>;
        getInitialParams: () => Promise<{
            images: Array<{
                id: string;
                mediaType: string;
                filename?: string;
                threadId?: string;
                threadTitle?: string;
                messageId?: string;
                partIndex?: number;
                createdAt?: string;
                url?: string;
                mermaidSource?: string;
                herdrChat?: string;
            }>;
            currentIndex: number;
            totalCount?: number;
            hasMore?: boolean;
        } | null>;
        close: () => Promise<void>;
        navigateToThread: (threadId: string) => Promise<string>;
        editImageInThread: (params: { threadId: string; imageUrl: string; mediaType: string; instruction: string }) => Promise<void>;
        annotateForHerdr: (params: { chat: string; image: string; draft: string }) => Promise<string>;
        onUpdate: (
            callback: (params: {
                images: Array<{
                    id: string;
                    mediaType: string;
                    filename?: string;
                    threadId?: string;
                    threadTitle?: string;
                    messageId?: string;
                    partIndex?: number;
                    createdAt?: string;
                    url?: string;
                    mermaidSource?: string;
                }>;
                currentIndex: number;
                totalCount?: number;
                hasMore?: boolean;
            }) => void
        ) => () => void;
    };
    almaApp: {
        getInfo: () => Promise<import('../src/types/auto-update').AppInfo>;
        checkForUpdates: () => Promise<import('../src/types/auto-update').ManualUpdateResult>;
        getUpdateInfo: () => Promise<import('../src/types/auto-update').UpdateInfoPayload | null>;
        downloadUpdate: () => Promise<{ success: boolean; error?: string }>;
        quitAndInstall: () => Promise<void>;
        onAutoUpdateStatus: (callback: (payload: import('../src/types/auto-update').AutoUpdateStatusPayload) => void) => () => void;
        setAutoStart: (enabled: boolean) => Promise<boolean>;
        getAutoStart: () => Promise<boolean>;
        setDockVisibility: (visible: boolean) => Promise<boolean>;
        setTrayVisibility: (visible: boolean) => Promise<boolean>;
        setAppIcon: (iconKey: string) => Promise<boolean>;
    };
    playwright: {
        getStatus: () => Promise<import('./preload').PlaywrightInstallStatus>;
        install: () => Promise<{ success: boolean; error?: string }>;
        onStatusChange: (callback: (status: import('./preload').PlaywrightInstallStatus) => void) => () => void;
    };
    pluginTheme: {
        onApply: (callback: (event: import('./preload').PluginThemeApplyEvent) => void) => () => void;
        onClear: (callback: () => void) => () => void;
    };
    pluginStatusBar: {
        onUpdate: (callback: (event: import('./preload').PluginStatusBarUpdateEvent) => void) => () => void;
        getState: () => Promise<import('./preload').PluginStatusBarUpdateEvent>;
        executeCommand: (pluginId: string, command: string) => Promise<void>;
    };
    /** Present only inside the iOS Capacitor build. The desktop renderer leaves this `undefined`. */
    almaIOSConfig?: {
        getApiBaseURL: () => Promise<string | null>;
        setApiBaseURL: (url: string | null) => Promise<void>;
        getBackendMode: () => Promise<'local' | 'remote'>;
        setBackendMode: (mode: 'local' | 'remote') => Promise<void>;
        /** True when `link` is an alma://connect pairing link (what the Mac's QR encodes). */
        isPairingLink: (link: string) => boolean;
        /** Persist a pairing link, switch to remote mode and reload. */
        applyPairingLink: (link: string) => Promise<'applied' | 'cancelled' | 'invalid'>;
        /** The Mac this phone is paired with (host + whether the link is end-to-end encrypted), or null. */
        getPairingInfo?: () => Promise<{ host: string; e2e: boolean } | null>;
        /** Drop the stored pairing, return to phone-only mode and reload. */
        forgetPairing?: () => Promise<void>;
    };
    /** iOS-only: Camera / Photo Library access via Capacitor. */
    almaCamera?: {
        pickImage: () => Promise<{ dataUrl: string; format: string; width?: number; height?: number } | null>;
        takePhoto: () => Promise<{ dataUrl: string; format: string; width?: number; height?: number } | null>;
        pickMany: (maxCount?: number) => Promise<Array<{ dataUrl: string; format: string }>>;
    };
    /** iOS-only: UIKit haptic feedback. */
    almaHaptics?: {
        impact: (intensity?: 'light' | 'medium' | 'heavy') => Promise<void>;
        selection: () => Promise<void>;
        notify: (kind?: 'success' | 'warning' | 'error') => Promise<void>;
    };
    /** iOS-only: APNs registration. */
    almaPush?: {
        register: () => Promise<{ ok: boolean; token?: string; error?: string }>;
    };
}
