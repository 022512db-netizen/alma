// No-op implementations of multi-window bridges. iOS is single-window, so
// "open settings window", "expand quick-chat", etc. instead transition the
// in-app SPA route. Until the UI is platform-conditional (M4 milestone),
// these silently succeed so existing call sites do not throw.

const noopFn = () => {};
const noopUnsub = () => noopFn;
const noopAsync =
    <T = void>(value?: T) =>
    () =>
        Promise.resolve(value as T);

export const windowControlsNoop = {
    minimize: noopAsync<void>(),
    maximize: noopAsync<boolean>(false),
    fullscreen: noopAsync<boolean>(false),
    close: noopAsync<void>(),
    isMaximized: noopAsync<boolean>(false),
    isFullScreen: noopAsync<boolean>(false),
    isFocused: noopAsync<boolean>(true),
    onFocusChange: (_cb: (focused: boolean) => void) => noopFn,
};

// iOS is single-window: "open the settings window" becomes an in-app route
// change. The requested tab is stashed so SettingsWindow's getInitialTab()
// picks it up on mount (same contract as the desktop bridge) — this is what
// makes entry points like "Configure Provider" actually do something.
let pendingSettingsTab: string | null = null;
export const settingsWindowNoop = {
    open: (initialTab?: string) => {
        pendingSettingsTab = initialTab || null;
        window.location.hash = '#/settings';
        return Promise.resolve('opened');
    },
    close: () => {
        window.location.hash = '#/';
        return Promise.resolve();
    },
    getInitialTab: () => {
        const tab = pendingSettingsTab;
        pendingSettingsTab = null;
        return Promise.resolve(tab);
    },
    onTabChange: noopUnsub,
    navigateToThread: (_id: string) => Promise.resolve('ok'),
};

export const promptAppRunnerNoop = {
    open: (_app: unknown) => Promise.resolve('opened'),
    close: noopAsync<void>(),
    getPromptApp: () => Promise.resolve(null),
    navigateToThread: (_id: string) => Promise.resolve('ok'),
    saveWindowSize: (_id: string, _w: number, _h: number) => Promise.resolve(true),
    registerShortcut: (_id: string, _data: { name: string; shortcut: string }) => Promise.resolve(false),
    unregisterShortcut: (_id: string) => Promise.resolve(false),
};

export const quickChatWindowNoop = {
    toggle: () => Promise.resolve('noop'),
    close: noopAsync<void>(),
    hide: () => Promise.resolve('noop'),
    expand: (_threadId?: string, _options?: { selectedMCPServers?: string[]; selectedTools?: string[] | '__auto__' }) => Promise.resolve('noop'),
    updateShortcut: (_v: string) => Promise.resolve(false),
    initializeShortcut: (_v?: string) => Promise.resolve(false),
    onFocusInput: noopUnsub,
    setClickThrough: (_enabled: boolean) => Promise.resolve(false),
    getClickThrough: () => Promise.resolve(false),
    onClickThroughChanged: noopUnsub,
    onNeedsAccessibilityPermission: noopUnsub,
    onFrontAppContext: noopUnsub,
    onTraversedContent: noopUnsub,
    onAppIcon: noopUnsub,
};

export const moreMenuNoop = {
    open: (_payload: unknown) => Promise.resolve('opened'),
    close: noopAsync<void>(),
    cancelClose: noopAsync<void>(),
    scheduleClose: noopAsync<void>(),
    reportSize: (_w: number, _h: number) => Promise.resolve(undefined),
    emit: (_action: string, _payload?: unknown) => Promise.resolve(undefined),
    prewarm: noopAsync<void>(),
    onSetAnchor: noopUnsub,
    onHide: noopUnsub,
    onAction: noopUnsub,
    onState: noopUnsub,
};

export const galleryWindowNoop = {
    open: (_imageId?: string) => Promise.resolve('opened'),
    close: noopAsync<void>(),
    navigateToThread: (_id: string) => Promise.resolve('ok'),
    onNavigateToImage: noopUnsub,
};

export const lightboxWindowNoop = {
    open: (_params: unknown) => Promise.resolve('opened'),
    close: noopAsync<void>(),
    getInitialParams: () => Promise.resolve(null),
    navigateToThread: (_id: string) => Promise.resolve('ok'),
    onNavigate: noopUnsub,
    onUpdate: noopUnsub,
};

export const liveCodingWindowNoop = {
    open: () => Promise.resolve('opened'),
    close: noopAsync<void>(),
    onSnippet: noopUnsub,
    onCodeReceived: noopUnsub,
    onShareCodeReceived: noopUnsub,
    sendToChat: (_code: string) => Promise.resolve(''),
};

export const notificationWindowNoop = {
    show: (_payload: unknown) => Promise.resolve('shown'),
    hide: noopAsync<void>(),
    dismiss: (_id: string) => Promise.resolve(undefined),
    onAction: noopUnsub,
    onClick: noopUnsub,
    onDismiss: noopUnsub,
};
