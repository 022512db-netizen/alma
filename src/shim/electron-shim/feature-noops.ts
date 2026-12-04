// No-op implementations of feature bridges that have no iOS analogue
// (or whose iOS implementation is deferred to a later milestone).
//
// Components in src/ check for the presence of these bridges and should
// gracefully render a fallback when their calls return null / fail.
// PlatformContext.isIOS lets components hide entry points entirely.

const noopFn = () => {};
const noopUnsub = () => noopFn;

export const permissionsNoop = {
    getAll: () => Promise.resolve({} as never),
    request: (_key: never) => Promise.resolve({} as never),
    openSettings: (_key: never) => Promise.resolve(undefined),
    onStatusChanged: noopUnsub,
};

export const accessibilityNoop = {
    getStatus: () => Promise.resolve('unsupported' as const),
    triggerSystemPrompt: () => Promise.resolve('unsupported' as const),
    openSettings: () => Promise.resolve(undefined),
    startFlow: () => Promise.resolve('unsupported' as const),
    closeOverlay: () => Promise.resolve(undefined),
    onStatusChanged: noopUnsub,
    startDrag: () => undefined,
};

export const playwrightNoop = {
    install: () => Promise.resolve({ ok: false, reason: 'unsupported-on-ios' }),
    status: () => Promise.resolve({ installed: false, browsers: [] as string[] }),
    onProgress: noopUnsub,
};

export const copilotNoop = {
    startAuth: () => Promise.resolve(null),
    pollAuth: () => Promise.resolve(null),
    cancelAuth: () => Promise.resolve(undefined),
    getAccount: () => Promise.resolve(null),
    signOut: () => Promise.resolve(undefined),
    onAuthStateChanged: noopUnsub,
};

export const claudeSubscriptionNoop = {
    buildAuthUrl: () => Promise.resolve(null),
    exchangeCode: (_code: string, _verifier: string) => Promise.resolve(null),
    getTokens: () => Promise.resolve(null),
    refresh: () => Promise.resolve(null),
    signOut: () => Promise.resolve(undefined),
    getQuota: () => Promise.resolve(null),
    onAuthStateChanged: noopUnsub,
};

export const mcpOAuthNoop = {
    startAuth: () => Promise.resolve(null),
    getStatus: () => Promise.resolve({ isAuthorized: false, needsReauth: false }),
    revoke: () => Promise.resolve(undefined),
    onStatusChanged: noopUnsub,
    onAuthCallback: noopUnsub,
};

export const webSearchNoop = {
    search: (_query: string) => Promise.resolve([]),
};

export const webFetchNoop = {
    fetch: (_url: string) => Promise.resolve({ ok: false, status: 0, body: '' }),
};

export const snapshotNoop = {
    list: () => Promise.resolve([]),
    create: () => Promise.resolve(null),
    restore: () => Promise.resolve(false),
    delete: () => Promise.resolve(false),
    onUpdate: noopUnsub,
};

export const pluginCommandsNoop = {
    register: () => Promise.resolve(undefined),
    unregister: () => Promise.resolve(undefined),
    execute: () => Promise.resolve(undefined),
    list: () => Promise.resolve([]),
    getAll: () => Promise.resolve([]),
    onCommand: noopUnsub,
};

// Must mirror the desktop preload bridge (electron/preload.ts): the renderer's
// ThemeContext calls onApply()/onClear() and expects an unsubscribe function.
// A mismatched surface here crashes the whole app on first paint.
export const pluginThemeNoop = {
    onApply: noopUnsub,
    onClear: noopUnsub,
};

// Must mirror the desktop preload bridge: usePluginStatusBar calls
// getState().then(e => setItems(e.items)) at mount and executeCommand() on tap.
export const pluginStatusBarNoop = {
    onUpdate: noopUnsub,
    getState: () => Promise.resolve({ items: [] as unknown[] }),
    executeCommand: (_pluginId: string, _command: string) => Promise.resolve(undefined),
};

// The plugin dialog bridges are publish/subscribe + respond — desktop fires
// onShow with a request payload, the modal renders, then calls respond with
// the user's answer. On iOS no plugin host fires these events, so onShow /
// onDismiss subscribe to nothing (return unsub) and respond is a noop.
export const pluginInputBoxNoop = {
    onShow: noopUnsub,
    onDismiss: noopUnsub,
    respond: (_id: string, _value: string | null) => Promise.resolve(undefined),
};

export const pluginQuickPickNoop = {
    onShow: noopUnsub,
    onDismiss: noopUnsub,
    respond: (_id: string, _value: unknown) => Promise.resolve(undefined),
};

export const pluginConfirmDialogNoop = {
    onShow: noopUnsub,
    onDismiss: noopUnsub,
    respond: (_id: string, _value: boolean) => Promise.resolve(undefined),
};

export const pluginNotificationNoop = {
    onShow: noopUnsub,
};

// Must mirror the desktop preload bridge: the renderer subscribes with
// onShow()/onResolved() at startup and calls respond() when the user decides.
export const toolApprovalDialogNoop = {
    onShow: noopUnsub,
    onResolved: noopUnsub,
    respond: (_requestId: string, _response: unknown) => Promise.resolve(undefined),
};

// Screenshot/appshot bridge (macOS-only capture). iOS has no analogue; the
// renderer's recorder store subscribes to these at mount.
export const appshotsNoop = {
    start: () => Promise.resolve(undefined),
    stop: () => Promise.resolve(undefined),
    getStatus: () => Promise.resolve({ running: false }),
    getState: () => Promise.resolve({ supported: false, platform: 'ios' as unknown as NodeJS.Platform, configuredHotkey: null, isActive: false }),
    setHotkey: (_hotkey: string | null) => Promise.resolve(undefined),
    onStarting: noopUnsub,
    onFired: noopUnsub,
    onDataURL: noopUnsub,
    onFailed: noopUnsub,
    onContextUpdate: noopUnsub,
};
