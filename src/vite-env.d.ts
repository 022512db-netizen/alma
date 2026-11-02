/// <reference types="vite/client" />
/// <reference types="unplugin-icons/types/react" />

declare module '*.ttf' {
    const src: string;
    export default src;
}

declare module '*.woff' {
    const src: string;
    export default src;
}

declare module '*.woff2' {
    const src: string;
    export default src;
}

interface CopilotAuthResponse {
    device_code: string;
    user_code: string;
    verification_uri: string;
    expires_in: number;
    interval: number;
}

interface CopilotTokenResponse {
    access_token?: string;
    token_type?: string;
    scope?: string;
    error?: string;
    error_description?: string;
}

interface CopilotApiTokenResponse {
    token: string;
    expires_at: number;
    refresh_in?: number;
    error?: string;
}

interface CopilotUserResponse {
    login: string;
    avatar: string;
}

interface CopilotAccountInfo {
    id: string;
    username: string;
    avatar: string;
}

interface ClaudeSubscriptionAuthUrl {
    authUrl: string;
    codeVerifier: string;
    state: string;
}

interface ClaudeSubscriptionTokens {
    access_token: string;
    refresh_token: string;
    expires_in: number;
    expires_at: number;
    token_type: string;
    scope?: string;
}

interface ClaudeSubscriptionModel {
    id: string;
    name: string;
    maxInputTokens?: number;
    maxOutputTokens?: number;
}

interface ClaudeSubscriptionQuotaWindow {
    utilization: number;
    resetsAt: string | null;
}

interface ClaudeSubscriptionQuota {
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

interface ClaudeSubscriptionCliStatus {
    installed: boolean;
    binaryPath: string | null;
    loggedIn: boolean;
    version: string | null;
}

interface WhisperStatus {
    initialized: boolean;
    currentModel: string | null;
    downloadedModels: string[];
}

interface WhisperTranscribeResult {
    text: string;
    error?: string;
}

interface MCPOAuthStatus {
    isAuthorized: boolean;
    needsReauth: boolean;
    expiresAt?: number;
    scope?: string;
    error?: string;
}

// Snapshot Service Types
interface SnapshotMeta {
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

interface Snapshot extends SnapshotMeta {
    index: { [filePath: string]: string };
}

interface SnapshotDiff {
    added: string[];
    modified: string[];
    deleted: string[];
}

interface RollbackResult {
    success: boolean;
    restoredFiles: string[];
    backupPath?: string;
    error?: string;
}

interface Window {
    haptics?: {
        // sequence: comma-separated pulse names and ms delays, e.g. "weak,30,strong"
        tick: (sequence?: string) => void;
    };
    promptAppRunner?: {
        open: (promptApp: unknown) => Promise<string>;
        close: () => Promise<void>;
        getPromptApp: () => Promise<unknown>;
        navigateToThread: (threadId: string) => Promise<string>;
        saveWindowSize: (promptAppId: string, width: number, height: number) => Promise<boolean>;
        registerShortcut: (promptAppId: string, promptAppData: { name: string; shortcut: string }) => Promise<boolean>;
        unregisterShortcut: (promptAppId: string) => Promise<boolean>;
    };
    settingsWindow?: {
        open: (initialTab?: string) => Promise<string>;
        close: () => Promise<void>;
        getInitialTab: () => Promise<string | null>;
        onTabChange: (callback: (tab: string) => void) => () => void;
        navigateToThread: (threadId: string) => Promise<string>;
        isOpen?: () => Promise<boolean>;
        onOpenChange?: (callback: (open: boolean) => void) => () => void;
    };
    selectDirectory?: () => Promise<string | null>;
    getPathForFile?: (file: File) => string;
    selectAndReadFile?: (options?: {
        filters?: { name: string; extensions: string[] }[];
    }) => Promise<{ filePath: string; content: string; encoding?: 'utf-8' | 'base64' } | null>;
    copilot?: {
        getAuthMessage: (headers?: Record<string, string>) => Promise<CopilotAuthResponse>;
        getCopilotToken: (deviceCode: string, headers?: Record<string, string>) => Promise<CopilotTokenResponse>;
        saveCopilotToken: (accessToken: string) => Promise<CopilotAccountInfo>;
        getToken: (headers?: Record<string, string>) => Promise<CopilotApiTokenResponse>;
        getTokenForAccount: (accountId: string, headers?: Record<string, string>) => Promise<CopilotApiTokenResponse>;
        logout: (accountId?: string) => Promise<void>;
        getUser: (accessToken: string) => Promise<CopilotUserResponse>;
        isAuthenticated: () => Promise<boolean>;
        listAccounts: () => Promise<CopilotAccountInfo[]>;
        removeAccount: (accountId: string) => Promise<void>;
    };
    claudeSubscription?: {
        getAuthUrl: () => Promise<ClaudeSubscriptionAuthUrl>;
        startAuthorization: () => Promise<{ codeVerifier: string }>;
        completeAuthorization: (code: string, codeVerifier?: string) => Promise<ClaudeSubscriptionTokens>;
        cancelAuthorization: () => Promise<void>;
        authorize: () => Promise<ClaudeSubscriptionTokens>;
        getAccessToken: () => Promise<string>;
        refreshTokens: () => Promise<ClaudeSubscriptionTokens>;
        isAuthenticated: () => Promise<boolean>;
        isTokenValid: () => Promise<boolean>;
        logout: () => Promise<void>;
        getModels: () => Promise<ClaudeSubscriptionModel[]>;
        getUserProfile: () => Promise<{ email?: string; name?: string }>;
        getQuota: () => Promise<ClaudeSubscriptionQuota>;
        getCliStatus: () => Promise<ClaudeSubscriptionCliStatus>;
    };
    whisper?: {
        getStatus: () => Promise<WhisperStatus>;
        initialize: (modelId: string, language?: string) => Promise<{ success: boolean; error?: string }>;
        transcribe: (audioData: Float32Array, sampleRate: number) => Promise<WhisperTranscribeResult>;
        dispose: () => Promise<void>;
        getMicrophoneStatus: () => Promise<string>;
        requestMicrophonePermission: () => Promise<{ granted: boolean; status?: string }>;
        openMicrophoneSettings: () => Promise<void>;
    };
    electronClipboard?: {
        writeText: (text: string) => Promise<boolean>;
        readText: () => Promise<string>;
        writeImage: (dataURL: string) => Promise<boolean>;
        write: (data: { text?: string; html?: string; rtf?: string }) => Promise<boolean>;
    };
    webSearch?: {
        openDebugWindow: () => Promise<string>;
        openXiaohongshuDebugWindow: () => Promise<string>;
        exportXiaohongshuCookies: () => Promise<{
            success: boolean;
            cookies?: Array<{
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
            }>;
            error?: string;
        }>;
        importXiaohongshuCookies: (cookiesJson: string) => Promise<{
            success: boolean;
            importedCount?: number;
            error?: string;
        }>;
        clearXiaohongshuCookies: () => Promise<{
            success: boolean;
            clearedCount?: number;
            error?: string;
        }>;
    };
    webFetch?: {
        openBrowser: (url?: string) => Promise<string>;
    };
    mcpOAuth?: {
        getStatus: (serverId: string) => Promise<MCPOAuthStatus>;
        startAuth: (serverId: string, serverUrl: string) => Promise<{ success: boolean; error?: string }>;
        revoke: (serverId: string) => Promise<{ success: boolean }>;
        onAuthCallback: (callback: (serverId: string, result: { success: boolean; error?: string }) => void) => () => void;
        onNeedsReauth: (callback: (serverId: string, serverName: string) => void) => () => void;
    };
    pluginInputBox?: {
        onShow: (
            callback: (request: { requestId: string; title?: string; prompt?: string; placeholder?: string; value?: string; password?: boolean }) => void
        ) => () => void;
        onDismiss: (callback: (requestId: string) => void) => () => void;
        respond: (requestId: string, value: string | null) => Promise<void>;
    };
    pluginQuickPick?: {
        onShow: (
            callback: (request: {
                requestId: string;
                items: { label: string; description?: string; detail?: string; value: unknown }[];
                title?: string;
                placeholder?: string;
                canSelectMany?: boolean;
            }) => void
        ) => () => void;
        onDismiss: (callback: (requestId: string) => void) => () => void;
        respond: (requestId: string, value: unknown | null) => Promise<void>;
    };
    pluginConfirmDialog?: {
        onShow: (
            callback: (request: {
                requestId: string;
                message: string;
                title?: string;
                confirmLabel?: string;
                cancelLabel?: string;
                type?: 'info' | 'warning' | 'danger';
            }) => void
        ) => () => void;
        onDismiss: (callback: (requestId: string) => void) => () => void;
        respond: (requestId: string, confirmed: boolean) => Promise<void>;
    };
    toolApprovalDialog?: {
        /** Complete host snapshot after an encrypted handoff reconnect. */
        onPending?: (callback: (requests: import('./lib/handoffApprovals').HandoffApprovalRequest[]) => void) => () => void;
        onShow: (
            callback: (request: {
                requestId: string;
                source: 'bash' | 'acp' | 'ptc';
                title: string;
                message: string;
                confirmLabel?: string;
                cancelLabel?: string;
                type?: 'info' | 'warning' | 'danger';
                threadId?: string;
                metadata?: Record<string, unknown>;
            }) => void
        ) => () => void;
        onResolved: (
            callback: (resolution: {
                requestId: string;
                approved: boolean;
                reason: 'approved' | 'rejected' | 'timeout' | 'no-window' | 'aborted';
                action?: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
                denyReason?: string;
            }) => void
        ) => () => void;
        respond: (
            requestId: string,
            response:
                | boolean
                | {
                      action: 'allow_once' | 'allow_always' | 'deny' | 'deny_with_reason';
                      reason?: string;
                  }
        ) => Promise<{ ok: boolean }>;
        getPending?: () => Promise<
            {
                requestId: string;
                source: 'bash' | 'acp' | 'ptc';
                title: string;
                message: string;
                confirmLabel?: string;
                cancelLabel?: string;
                type?: 'info' | 'warning' | 'danger';
                threadId?: string;
                metadata?: Record<string, unknown>;
            }[]
        >;
    };
    userQuestionDialog?: {
        getPending?: () => Promise<import('./lib/handoffQuestions').HandoffQuestionRequest[]>;
        onPending?: (callback: (requests: import('./lib/handoffQuestions').HandoffQuestionRequest[]) => void) => () => void;
        onShow: (
            callback: (request: {
                requestId: string;
                source: 'claude' | 'codex';
                questions: {
                    header: string;
                    question: string;
                    multiSelect: boolean;
                    allowCustomAnswer: boolean;
                    isSecret?: boolean;
                    options: { label: string; description?: string; preview?: string }[];
                }[];
                threadId?: string;
                metadata?: Record<string, unknown>;
            }) => void
        ) => () => void;
        onResolved: (
            callback: (resolution: {
                requestId: string;
                action: 'accept' | 'decline' | 'cancel';
                reason: 'answered' | 'declined' | 'cancelled' | 'timeout' | 'no-window';
            }) => void
        ) => () => void;
        respond: (
            requestId: string,
            response: {
                action: 'accept' | 'decline' | 'cancel';
                answers?: { selected: string[]; custom?: string }[];
            }
        ) => Promise<{ ok: boolean }>;
    };
    pluginNotification?: {
        onShow: (callback: (request: { message: string; type: 'info' | 'success' | 'warning' | 'error'; duration?: number }) => void) => () => void;
    };
    almaNotifications?: {
        notify: (input: {
            id?: string;
            title: string;
            message: string;
            cta?: string;
            actions?: { id: string; label: string; variant?: 'default' | 'destructive' }[];
            autoDismissMs?: number | false;
            iconDataUrl?: string;
        }) => Promise<string>;
        clearAll: () => Promise<void>;
        test: () => Promise<string>;
        setTheme: (snapshot: {
            mode: 'light' | 'dark';
            themeSource?: 'system' | 'light' | 'dark';
            cssVars?: Record<string, string>;
            fontFamily?: string;
            fontSize?: number;
        }) => Promise<void>;
    };
    notificationWindow?: {
        onShow: (callback: (notification: unknown) => void) => () => void;
        onQueueChanged: (callback: (count: number) => void) => () => void;
        sendDismiss: () => void;
        sendClearAll: () => void;
        sendClick: (id: string) => void;
        sendAction: (id: string, actionId: string) => void;
        sendPresented: (id: string) => void;
        setClickThrough: (enabled: boolean) => void;
        setCardRect: (rect: { x: number; y: number; width: number; height: number } | null) => void;
        onTheme: (callback: (snapshot: unknown) => void) => () => void;
        getTheme: () => Promise<unknown>;
    };
    pluginCommands?: {
        getAll: () => Promise<{ id: string; pluginId: string; title?: string; description?: string }[]>;
        execute: (commandId: string, ...args: unknown[]) => Promise<unknown>;
    };
    almaSimulator?: {
        popOut: (target: { host: string; udid: string; name?: string }) => Promise<boolean>;
        dock: (target: { host: string; udid: string; name?: string }) => Promise<boolean>;
        pin: (onTop: boolean) => Promise<boolean>;
        shape: (width: number, height: number) => Promise<boolean>;
        resizeStart: () => Promise<boolean>;
        resize: (edge: string, dx: number, dy: number) => Promise<boolean>;
        openLocal: () => Promise<boolean>;
        saveScreenshot: (dataUrl: string, name?: string) => Promise<string | null>;
        onDock: (callback: (target: { host: string; udid: string; name?: string }) => void) => () => void;
    };
    minesweeperWindow?: {
        open: () => Promise<string>;
        minimize: () => Promise<void>;
        openHelp: () => Promise<string>;
        closeHelp: () => Promise<void>;
        openScores: () => Promise<string>;
        closeScores: () => Promise<void>;
        resizeHelp: (width: number, height: number) => Promise<void>;
        resizeScores: (width: number, height: number) => Promise<void>;
        openRecord: (level: string, seconds: number) => Promise<string>;
        closeRecord: () => Promise<void>;
        resizeRecord: (width: number, height: number) => Promise<void>;
        close: () => Promise<void>;
        /** The board grows with the difficulty; the window is told to follow. */
        resize: (width: number, height: number) => Promise<void>;
    };
    liveCodingWindow?: {
        open: (code?: string) => Promise<string>;
        close: () => Promise<void>;
        getPendingCode: () => Promise<string | null>;
        sendToChat: (code: string) => Promise<string>;
        onCodeReceived: (callback: (code: string) => void) => () => void;
        onShareCodeReceived: (callback: (code: string) => void) => () => void;
    };
    // Snapshot Service API for file rollback functionality
    snapshot?: {
        // Create a full workspace snapshot
        create: (workspaceRoot: string, message: string) => Promise<Snapshot>;
        // Snapshot a single file before modification
        snapshotFile: (workspaceRoot: string, filePath: string) => Promise<string | null>;
        // List all snapshots
        list: (workspaceRoot: string) => Promise<SnapshotMeta[]>;
        // Get a specific snapshot by ID
        get: (workspaceRoot: string, snapshotId: string) => Promise<Snapshot | null>;
        // Get diff between snapshots or current state
        diff: (workspaceRoot: string, fromSnapshotId?: string, toSnapshotId?: string) => Promise<SnapshotDiff>;
        // Rollback to a specific snapshot
        rollback: (workspaceRoot: string, snapshotId: string, createBackup?: boolean) => Promise<RollbackResult>;
        // Rollback a single file
        rollbackFile: (workspaceRoot: string, filePath: string, snapshotId?: string) => Promise<RollbackResult>;
        // Clean up old snapshots (keep last N)
        cleanup: (workspaceRoot: string, keepCount?: number) => Promise<number>;
    };
}

// lucide-react ships each icon's stroke data next to its component; the phase
// avatar sprite (activity-segment.tsx) reads it to define <symbol>s once.
declare module 'lucide-react/dist/esm/icons/*' {
    export const __iconNode: import('lucide-react').IconNode;
}
