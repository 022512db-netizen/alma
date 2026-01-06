import * as fs from 'fs';
import * as path from 'path';
import { app, BrowserWindow, ipcMain } from 'electron';
import { z } from 'zod';
import type { Disposable, PluginInfo, PluginPermission } from './types';
import { pluginHooks, type HookName, type HookHandler } from './hooks';
import { themeManager, type PluginTheme, type PluginThemeColors, type PluginThemeInfo } from './themeManager';
import { statusBarManager } from './statusBarManager';
import { providerRegistry } from './providerRegistry';

// ============================================================================
// Global Command Registry
// ============================================================================

// Global registry for all plugin commands
const globalCommandRegistry = new Map<string, (...args: unknown[]) => Promise<unknown> | unknown>();

/**
 * Execute a command by its full ID (e.g., "toolMonitor.showStats")
 */
export async function executeCommand<T = unknown>(commandId: string, ...args: unknown[]): Promise<T> {
    const handler = globalCommandRegistry.get(commandId);
    if (!handler) {
        throw new Error(`Command not found: ${commandId}`);
    }
    return (await handler(...args)) as T;
}

/**
 * Check if a command is registered
 */
export function hasCommand(commandId: string): boolean {
    return globalCommandRegistry.has(commandId);
}

// ============================================================================
// Logger Interface
// ============================================================================

export interface Logger {
    info(message: string, ...args: unknown[]): void;
    warn(message: string, ...args: unknown[]): void;
    error(message: string, ...args: unknown[]): void;
    debug(message: string, ...args: unknown[]): void;
}

// ============================================================================
// Storage Interface
// ============================================================================

export interface Storage {
    get<T>(key: string): Promise<T | undefined>;
    get<T>(key: string, defaultValue: T): Promise<T>;
    set(key: string, value: unknown): Promise<void>;
    delete(key: string): Promise<void>;
    keys(): Promise<string[]>;
    clear(): Promise<void>;
}

export interface SecretStorage {
    get(key: string): Promise<string | undefined>;
    set(key: string, value: string): Promise<void>;
    delete(key: string): Promise<void>;
}

// ============================================================================
// Event Types
// ============================================================================

export type EventCallback<T> = (data: T) => void;

export interface Event<T> {
    (listener: EventCallback<T>): Disposable;
}

// ============================================================================
// UI Types
// ============================================================================

export interface NotificationOptions {
    type?: 'info' | 'success' | 'warning' | 'error';
    duration?: number;
    action?: {
        label: string;
        callback: () => void;
    };
}

export interface QuickPickItem<T = string> {
    label: string;
    description?: string;
    detail?: string;
    value: T;
}

export interface QuickPickOptions {
    title?: string;
    placeholder?: string;
    canSelectMany?: boolean;
}

export interface InputBoxOptions {
    title?: string;
    prompt?: string;
    placeholder?: string;
    value?: string;
    password?: boolean;
    validateInput?: (value: string) => string | undefined;
}

export interface ConfirmOptions {
    title?: string;
    confirmLabel?: string;
    cancelLabel?: string;
    type?: 'info' | 'warning' | 'danger';
}

export interface ProgressOptions {
    title: string;
    cancellable?: boolean;
}

export interface ProgressReport {
    increment?: number;
    message?: string;
}

export type ProgressTask<T> = (progress: { report: (value: ProgressReport) => void }, token: { isCancellationRequested: boolean }) => Promise<T>;

export interface StatusBarItem extends Disposable {
    text: string;
    tooltip?: string;
    command?: string;
    show(): void;
    hide(): void;
}

export interface StatusBarItemOptions {
    id: string;
    alignment: 'left' | 'right';
    priority?: number;
}

export interface Theme {
    id: string;
    name: string;
    type: 'dark' | 'light';
}

export interface ThemeRegistrationOptions {
    name: string;
    displayName: string;
    type: 'dark' | 'light';
    colors: PluginThemeColors;
    description?: string;
}

export { PluginThemeColors, PluginThemeInfo };

// ============================================================================
// Tool Types
// ============================================================================

export interface ToolDefinition<TParams extends z.ZodType = z.ZodType> {
    description: string;
    parameters: TParams;
    execute: (params: z.infer<TParams>, context: ToolContext) => Promise<unknown>;
}

export interface ToolContext {
    threadId: string;
    messageId: string;
    abortSignal?: AbortSignal;
}

// ============================================================================
// Chat Types
// ============================================================================

export interface Message {
    id: string;
    threadId: string;
    role: 'user' | 'assistant' | 'system';
    content: unknown; // Can be string or UIMessage with parts
    createdAt: string;
}

export interface Thread {
    id: string;
    title?: string;
    model?: string;
    createdAt: string;
    updatedAt: string;
}

export interface StreamOptions {
    model: string;
    messages: Message[];
    temperature?: number;
    maxTokens?: number;
}

export interface ResponseChunk {
    type: 'text' | 'tool-call' | 'done';
    content?: string;
    toolCallId?: string;
    toolName?: string;
}

// ============================================================================
// Provider Types
// ============================================================================

export interface Provider {
    id: string;
    name: string;
    type: string;
    enabled: boolean;
}

export interface ProviderModelInfo {
    id: string;
    name: string;
    description?: string;
    contextWindow?: number;
    maxOutputTokens?: number;
    capabilities?: {
        vision?: boolean;
        functionCalling?: boolean;
        streaming?: boolean;
        reasoning?: boolean;
    };
    /** Provider-specific options (e.g., reasoning effort level) */
    providerOptions?: Record<string, unknown>;
}

export interface ProviderChatRequest {
    model: string;
    messages: Array<{
        role: 'user' | 'assistant' | 'system';
        content: string | Array<{ type: string; text?: string; image_url?: { url: string } }>;
    }>;
    stream?: boolean;
    tools?: Array<{
        type: 'function';
        function: {
            name: string;
            description?: string;
            parameters?: Record<string, unknown>;
        };
    }>;
    temperature?: number;
    maxTokens?: number;
    /** Provider-specific options */
    providerOptions?: Record<string, unknown>;
}

export interface ProviderChatResponse {
    content: string;
    usage?: {
        inputTokens: number;
        outputTokens: number;
    };
    finishReason?: 'stop' | 'length' | 'tool_calls' | 'content_filter';
}

export interface ProviderAuthResult {
    success: boolean;
    error?: string;
}

export interface ProviderDefinition {
    /** Unique identifier for this provider */
    id: string;
    /** Display name */
    name: string;
    /** Icon URL or data URI */
    icon?: string;
    /** Description of the provider */
    description?: string;

    // =========================================================================
    // Authentication
    // =========================================================================

    /** Authentication type required by this provider */
    authType: 'none' | 'api-key' | 'oauth';

    /** Check if the provider is currently authenticated */
    isAuthenticated(): Promise<boolean>;

    /**
     * Start the authentication flow.
     * For OAuth: Opens browser, shows input dialog for code, etc.
     * For API key: Shows input dialog for API key.
     */
    authenticate?(): Promise<ProviderAuthResult>;

    /** Clear authentication credentials */
    logout?(): Promise<void>;

    // =========================================================================
    // Lifecycle
    // =========================================================================

    /**
     * Called when the provider is registered.
     * Use this to initialize token stores, load cached credentials, etc.
     */
    initialize?(context: ProviderInitContext): Promise<void>;

    /**
     * Called when the provider is unregistered.
     * Use this to clean up resources.
     */
    dispose?(): Promise<void>;

    // =========================================================================
    // Models
    // =========================================================================

    /** Get available models from this provider */
    getModels(): Promise<ProviderModelInfo[]>;

    // =========================================================================
    // Chat Completion
    // =========================================================================

    /**
     * Create a chat completion.
     * @returns A ReadableStream for streaming responses, or ProviderChatResponse for non-streaming.
     */
    createChatCompletion(request: ProviderChatRequest): Promise<ReadableStream<Uint8Array> | ProviderChatResponse>;
}

/** Context passed to provider's initialize method */
export interface ProviderInitContext {
    /** Secret storage for tokens and credentials */
    secrets: SecretStorage;
    /** Logger for this provider */
    logger: Logger;
    /** Storage for non-sensitive data */
    storage: Storage;
}

/** Registered provider with metadata */
export interface RegisteredProvider {
    /** The provider definition */
    definition: ProviderDefinition;
    /** ID of the plugin that registered this provider */
    pluginId: string;
    /** When the provider was registered */
    registeredAt: Date;
}

// ============================================================================
// Settings Types
// ============================================================================

export interface SettingsChangeEvent {
    key: string;
    oldValue: unknown;
    newValue: unknown;
}

// ============================================================================
// File Types
// ============================================================================

export interface FileStat {
    type: 'file' | 'directory' | 'symlink';
    size: number;
    mtime: number;
    ctime: number;
}

export type FileType = 'file' | 'directory' | 'symlink' | 'unknown';

export interface WorkspaceFolder {
    id: string;
    path: string;
    name: string;
}

export interface FileSystemWatcher extends Disposable {
    onDidCreate: Event<string>;
    onDidChange: Event<string>;
    onDidDelete: Event<string>;
}

// ============================================================================
// Terminal Types
// ============================================================================

export interface Terminal extends Disposable {
    name: string;
    show(): void;
    hide(): void;
    sendText(text: string): void;
    onDidClose: Event<void>;
}

export interface TerminalOptions {
    name?: string;
    cwd?: string;
    env?: Record<string, string>;
}

// ============================================================================
// Auth Types
// ============================================================================

export interface AuthSession {
    id: string;
    accessToken: string;
    scopes: string[];
    account: {
        id: string;
        label: string;
    };
}

// ============================================================================
// Plugin Context Interface
// ============================================================================

export interface PluginContext {
    // Plugin info
    readonly id: string;
    readonly extensionPath: string;
    readonly storagePath: string;
    readonly globalStoragePath: string;

    // Logging
    readonly logger: Logger;

    // Storage APIs
    readonly storage: {
        local: Storage;
        workspace: Storage;
        secrets: SecretStorage;
    };

    // Tool registration
    readonly tools: {
        register<TParams extends z.ZodType>(id: string, definition: ToolDefinition<TParams>): Disposable;
        unregister(id: string): void;
    };

    // Command registration
    readonly commands: {
        register(id: string, handler: (...args: unknown[]) => Promise<unknown> | unknown): Disposable;
        execute<T>(id: string, ...args: unknown[]): Promise<T>;
    };

    // Event system (hooks)
    readonly events: {
        on<T extends HookName>(hookName: T, handler: HookHandler<T>, options?: { priority?: number }): Disposable;
        once<T extends HookName>(hookName: T, handler: HookHandler<T>): Disposable;
    };

    // UI APIs
    readonly ui: {
        showNotification(message: string, options?: NotificationOptions): void;
        showError(message: string): void;
        showWarning(message: string): void;
        showQuickPick<T>(items: QuickPickItem<T>[], options?: QuickPickOptions): Promise<T | undefined>;
        showInputBox(options?: InputBoxOptions): Promise<string | undefined>;
        showConfirmDialog(message: string, options?: ConfirmOptions): Promise<boolean>;
        withProgress<T>(options: ProgressOptions, task: ProgressTask<T>): Promise<T>;
        createStatusBarItem(options: StatusBarItemOptions): StatusBarItem;
        readonly theme: {
            current: Theme;
            onChange: Event<Theme>;
            register(options: ThemeRegistrationOptions): Disposable;
            list(): PluginThemeInfo[];
            getDarkThemes(): PluginThemeInfo[];
            getLightThemes(): PluginThemeInfo[];
        };
    };

    // Chat APIs
    readonly chat: {
        listThreads(): Promise<Thread[]>;
        getThread(id: string): Promise<Thread | undefined>;
        getActiveThread(): Promise<Thread | undefined>;
        createThread(options?: { title?: string; model?: string }): Promise<Thread>;
        getMessages(threadId: string): Promise<Message[]>;
    };

    // Provider APIs
    readonly providers: {
        list(): Promise<Provider[]>;
        get(id: string): Promise<Provider | undefined>;
        register(provider: ProviderDefinition): Disposable;
    };

    // Workspace APIs
    readonly workspace: {
        readonly rootPath: string | undefined;
        readonly workspaceFolders: WorkspaceFolder[];
        readFile(filePath: string): Promise<Uint8Array>;
        writeFile(filePath: string, content: Uint8Array): Promise<void>;
        stat(filePath: string): Promise<FileStat>;
        readDirectory(dirPath: string): Promise<[string, FileType][]>;
        createFileSystemWatcher(pattern: string): FileSystemWatcher;
    };

    // Settings APIs
    readonly settings: {
        get<T>(key: string): T | undefined;
        get<T>(key: string, defaultValue: T): T;
        update(key: string, value: unknown): Promise<void>;
        onDidChange: Event<SettingsChangeEvent>;
    };

    // i18n
    readonly i18n: {
        t(key: string, params?: Record<string, unknown>): string;
        locale: string;
        onDidChangeLocale: Event<string>;
    };
}

// ============================================================================
// Plugin Context Implementation
// ============================================================================

interface PluginContextOptions {
    plugin: PluginInfo;
    checkPermission: (permission: PluginPermission) => boolean;
    requestPermission?: (permission: PluginPermission) => Promise<boolean>;
    getSettings: () => Record<string, unknown>;
    saveSettings: (settings: Record<string, unknown>) => Promise<void>;
    // Callbacks for integration with main app
    showNotification?: (message: string, options?: NotificationOptions) => void;
    listThreads?: () => Promise<Thread[]>;
    getThread?: (id: string) => Promise<Thread | undefined>;
    getMessages?: (threadId: string) => Promise<Message[]>;
    createThread?: (options?: { title?: string; model?: string }) => Promise<Thread>;
    getProviders?: () => Promise<Provider[]>;
}

export function createPluginContext(options: PluginContextOptions): PluginContext {
    const { plugin, checkPermission, getSettings, saveSettings } = options;

    const pluginStoragePath = path.join(app.getPath('userData'), 'plugin-storage', plugin.id);
    const globalStoragePath = path.join(app.getPath('userData'), 'plugin-global-storage', plugin.id);

    // Ensure storage directories exist
    fs.mkdirSync(pluginStoragePath, { recursive: true });
    fs.mkdirSync(globalStoragePath, { recursive: true });

    // Create logger
    const logger: Logger = {
        info: (message, ...args) => console.log(`[Plugin:${plugin.id}]`, message, ...args),
        warn: (message, ...args) => console.warn(`[Plugin:${plugin.id}]`, message, ...args),
        error: (message, ...args) => console.error(`[Plugin:${plugin.id}]`, message, ...args),
        debug: (message, ...args) => console.debug(`[Plugin:${plugin.id}]`, message, ...args),
    };

    // Create file-based storage
    const createFileStorage = (basePath: string): Storage => {
        const dataFile = path.join(basePath, 'storage.json');
        let cache: Record<string, unknown> = {};

        // Load existing data
        if (fs.existsSync(dataFile)) {
            try {
                cache = JSON.parse(fs.readFileSync(dataFile, 'utf-8'));
            } catch {
                cache = {};
            }
        }

        const save = () => {
            fs.writeFileSync(dataFile, JSON.stringify(cache, null, 2));
        };

        return {
            async get<T>(key: string, defaultValue?: T): Promise<T | undefined> {
                const value = cache[key];
                return (value !== undefined ? value : defaultValue) as T;
            },
            async set(key: string, value: unknown): Promise<void> {
                cache[key] = value;
                save();
            },
            async delete(key: string): Promise<void> {
                delete cache[key];
                save();
            },
            async keys(): Promise<string[]> {
                return Object.keys(cache);
            },
            async clear(): Promise<void> {
                cache = {};
                save();
            },
        };
    };

    // Create secret storage (using Electron's safeStorage would be ideal)
    const createSecretStorage = (basePath: string): SecretStorage => {
        const secretsFile = path.join(basePath, 'secrets.json');
        let secrets: Record<string, string> = {};

        if (fs.existsSync(secretsFile)) {
            try {
                secrets = JSON.parse(fs.readFileSync(secretsFile, 'utf-8'));
            } catch {
                secrets = {};
            }
        }

        const save = () => {
            fs.writeFileSync(secretsFile, JSON.stringify(secrets, null, 2));
        };

        return {
            async get(key: string): Promise<string | undefined> {
                return secrets[key];
            },
            async set(key: string, value: string): Promise<void> {
                secrets[key] = value;
                save();
            },
            async delete(key: string): Promise<void> {
                delete secrets[key];
                save();
            },
        };
    };

    // Tool registry
    const registeredTools = new Map<string, ToolDefinition>();

    // Command registry
    const registeredCommands = new Map<string, (...args: unknown[]) => Promise<unknown> | unknown>();

    // Event listeners for cleanup
    const eventListeners: Disposable[] = [];

    // Theme change listeners
    const themeChangeListeners: EventCallback<Theme>[] = [];

    // Settings change listeners
    const settingsChangeListeners: EventCallback<SettingsChangeEvent>[] = [];

    // Locale change listeners
    const localeChangeListeners: EventCallback<string>[] = [];

    const context: PluginContext = {
        id: plugin.id,
        extensionPath: plugin.sourcePath,
        storagePath: pluginStoragePath,
        globalStoragePath,

        logger,

        storage: {
            local: createFileStorage(pluginStoragePath),
            workspace: createFileStorage(path.join(pluginStoragePath, 'workspace')),
            secrets: createSecretStorage(pluginStoragePath),
        },

        tools: {
            register<TParams extends z.ZodType>(id: string, definition: ToolDefinition<TParams>): Disposable {
                if (!checkPermission('tools:register')) {
                    throw new Error(`Plugin ${plugin.id} does not have permission to register tools`);
                }

                const fullId = `${plugin.id}.${id}`;
                registeredTools.set(fullId, definition as unknown as ToolDefinition);
                logger.info(`Registered tool: ${fullId}`);

                return {
                    dispose: () => {
                        registeredTools.delete(fullId);
                        logger.info(`Unregistered tool: ${fullId}`);
                    },
                };
            },
            unregister(id: string): void {
                const fullId = `${plugin.id}.${id}`;
                registeredTools.delete(fullId);
            },
        },

        commands: {
            register(id: string, handler: (...args: unknown[]) => Promise<unknown> | unknown): Disposable {
                const fullId = `${plugin.id}.${id}`;
                registeredCommands.set(fullId, handler);
                globalCommandRegistry.set(fullId, handler); // Also register globally
                logger.info(`Registered command: ${fullId}`);

                return {
                    dispose: () => {
                        registeredCommands.delete(fullId);
                        globalCommandRegistry.delete(fullId); // Also remove from global
                        logger.info(`Unregistered command: ${fullId}`);
                    },
                };
            },
            async execute<T>(id: string, ...args: unknown[]): Promise<T> {
                // First check local registry, then global
                const handler = registeredCommands.get(id) || globalCommandRegistry.get(id);
                if (!handler) {
                    throw new Error(`Command not found: ${id}`);
                }
                return (await handler(...args)) as T;
            },
        },

        events: {
            on<T extends HookName>(hookName: T, handler: HookHandler<T>, opts?: { priority?: number }): Disposable {
                const disposable = pluginHooks.register(plugin.id, hookName, handler, opts);
                eventListeners.push(disposable);
                return disposable;
            },
            once<T extends HookName>(hookName: T, handler: HookHandler<T>): Disposable {
                const wrapper: HookHandler<T> = async (input, output) => {
                    disposable.dispose();
                    return handler(input, output);
                };
                const disposable = pluginHooks.register(plugin.id, hookName, wrapper);
                eventListeners.push(disposable);
                return disposable;
            },
        },

        ui: {
            showNotification(message: string, notificationOptions?: NotificationOptions): void {
                if (!checkPermission('notifications')) {
                    logger.warn('Missing notification permission');
                    return;
                }
                options.showNotification?.(message, notificationOptions);
            },
            showError(message: string): void {
                this.showNotification(message, { type: 'error' });
            },
            showWarning(message: string): void {
                this.showNotification(message, { type: 'warning' });
            },
            async showQuickPick<T>(items: QuickPickItem<T>[], quickPickOptions?: QuickPickOptions): Promise<T | undefined> {
                void items;
                void quickPickOptions;
                // TODO: Implement via IPC to renderer
                logger.warn('showQuickPick not yet implemented');
                return undefined;
            },
            async showInputBox(inputBoxOptions?: InputBoxOptions): Promise<string | undefined> {
                return new Promise(resolve => {
                    const parentWindow = BrowserWindow.getFocusedWindow();
                    const [parentX, parentY] = parentWindow?.getPosition() || [100, 100];
                    const [parentWidth, parentHeight] = parentWindow?.getSize() || [800, 600];

                    const inputBoxWindow = new BrowserWindow({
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
                            preload: path.join(app.getAppPath(), 'out/main/preload.mjs'),
                        },
                    });

                    const title = inputBoxOptions?.title || 'Input';
                    const prompt = inputBoxOptions?.prompt || 'Please enter a value:';
                    const placeholder = inputBoxOptions?.placeholder || '';
                    const value = inputBoxOptions?.value || '';

                    // Generate unique IDs for IPC handlers
                    const submitChannel = `plugin-input-box-submit-${Date.now()}`;
                    const cancelChannel = `plugin-input-box-cancel-${Date.now()}`;

                    const cleanup = () => {
                        ipcMain.removeHandler(submitChannel);
                        ipcMain.removeHandler(cancelChannel);
                    };

                    ipcMain.handleOnce(submitChannel, (_, val: string) => {
                        cleanup();
                        resolve(val);
                        inputBoxWindow.close();
                    });

                    ipcMain.handleOnce(cancelChannel, () => {
                        cleanup();
                        resolve(undefined);
                        inputBoxWindow.close();
                    });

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
            window.ipcRenderer?.invoke('${submitChannel}', input.value);
        }

        function cancel() {
            window.ipcRenderer?.invoke('${cancelChannel}');
        }
    </script>
</body>
</html>`;

                    inputBoxWindow.loadURL(`data:text/html;charset=utf-8,${encodeURIComponent(html)}`);

                    inputBoxWindow.once('ready-to-show', () => {
                        inputBoxWindow.show();
                    });

                    inputBoxWindow.on('closed', () => {
                        cleanup();
                        resolve(undefined);
                    });
                });
            },
            async showConfirmDialog(message: string, confirmOptions?: ConfirmOptions): Promise<boolean> {
                void message;
                void confirmOptions;
                // TODO: Implement via IPC to renderer
                logger.warn('showConfirmDialog not yet implemented');
                return false;
            },
            async withProgress<T>(progressOptions: ProgressOptions, task: ProgressTask<T>): Promise<T> {
                logger.info(`Progress: ${progressOptions.title}`);
                const progress = {
                    report: (value: ProgressReport) => {
                        logger.info(`Progress update: ${value.message || ''} ${value.increment || ''}%`);
                    },
                };
                const token = { isCancellationRequested: false };
                return task(progress, token);
            },
            createStatusBarItem(statusBarOptions: StatusBarItemOptions): StatusBarItem {
                return statusBarManager.createItem(plugin.id, statusBarOptions);
            },
            theme: {
                current: { id: 'default', name: 'Default', type: 'dark' },
                onChange: (listener: EventCallback<Theme>): Disposable => {
                    themeChangeListeners.push(listener);
                    return {
                        dispose: () => {
                            const idx = themeChangeListeners.indexOf(listener);
                            if (idx !== -1) themeChangeListeners.splice(idx, 1);
                        },
                    };
                },
                register(themeOptions: ThemeRegistrationOptions): Disposable {
                    const themeId = `${plugin.id}:${themeOptions.name}`;
                    const fullTheme: PluginTheme = {
                        id: themeId,
                        pluginId: plugin.id,
                        name: themeOptions.name,
                        displayName: themeOptions.displayName,
                        type: themeOptions.type,
                        colors: themeOptions.colors,
                        description: themeOptions.description,
                        author: typeof plugin.author === 'string' ? plugin.author : plugin.author.name,
                    };
                    themeManager.registerTheme(fullTheme);
                    logger.info(`Registered theme: ${themeOptions.displayName}`);

                    return {
                        dispose: () => {
                            themeManager.unregisterTheme(themeId);
                            logger.info(`Unregistered theme: ${themeOptions.displayName}`);
                        },
                    };
                },
                list(): PluginThemeInfo[] {
                    return themeManager.getThemeInfoList();
                },
                getDarkThemes(): PluginThemeInfo[] {
                    return themeManager.getDarkThemes();
                },
                getLightThemes(): PluginThemeInfo[] {
                    return themeManager.getLightThemes();
                },
            },
        },

        chat: {
            async listThreads(): Promise<Thread[]> {
                if (!checkPermission('chat:read')) {
                    throw new Error('Missing chat:read permission');
                }
                return (await options.listThreads?.()) || [];
            },
            async getThread(id: string): Promise<Thread | undefined> {
                if (!checkPermission('chat:read')) {
                    throw new Error('Missing chat:read permission');
                }
                return options.getThread?.(id);
            },
            async getActiveThread(): Promise<Thread | undefined> {
                // TODO: Implement
                return undefined;
            },
            async createThread(threadOptions?: { title?: string; model?: string }): Promise<Thread> {
                if (!checkPermission('chat:write')) {
                    throw new Error('Missing chat:write permission');
                }
                const thread = await options.createThread?.(threadOptions);
                if (!thread) {
                    throw new Error('Failed to create thread');
                }
                return thread;
            },
            async getMessages(threadId: string): Promise<Message[]> {
                if (!checkPermission('chat:read')) {
                    throw new Error('Missing chat:read permission');
                }
                return (await options.getMessages?.(threadId)) || [];
            },
        },

        providers: {
            async list(): Promise<Provider[]> {
                return (await options.getProviders?.()) || [];
            },
            async get(id: string): Promise<Provider | undefined> {
                const providers = await this.list();
                return providers.find(p => p.id === id);
            },
            register(provider: ProviderDefinition): Disposable {
                if (!checkPermission('providers:manage')) {
                    throw new Error('Missing providers:manage permission');
                }

                // Create init context for the provider
                const providerStoragePath = path.join(pluginStoragePath, 'providers', provider.id);
                fs.mkdirSync(providerStoragePath, { recursive: true });

                const initContext: ProviderInitContext = {
                    secrets: createSecretStorage(providerStoragePath),
                    logger: {
                        info: (message, ...args) => console.log(`[Provider:${provider.id}]`, message, ...args),
                        warn: (message, ...args) => console.warn(`[Provider:${provider.id}]`, message, ...args),
                        error: (message, ...args) => console.error(`[Provider:${provider.id}]`, message, ...args),
                        debug: (message, ...args) => console.debug(`[Provider:${provider.id}]`, message, ...args),
                    },
                    storage: createFileStorage(providerStoragePath),
                };

                // Register asynchronously but return synchronous Disposable
                let disposeFunc: (() => Promise<void>) | null = null;

                // Start registration (async)
                providerRegistry
                    .register(plugin.id, provider, initContext)
                    .then(disposable => {
                        disposeFunc = disposable.dispose as () => Promise<void>;
                        logger.info(`Provider '${provider.name}' registered successfully`);
                    })
                    .catch(error => {
                        logger.error(`Failed to register provider '${provider.name}':`, error);
                    });

                return {
                    dispose: () => {
                        if (disposeFunc) {
                            disposeFunc().catch(error => {
                                logger.error(`Error disposing provider '${provider.id}':`, error);
                            });
                        } else {
                            // If registration hasn't completed yet, unregister by ID
                            const providerId = `plugin:${plugin.id}:${provider.id}`;
                            providerRegistry.unregister(providerId).catch(error => {
                                logger.error(`Error unregistering provider '${provider.id}':`, error);
                            });
                        }
                    },
                };
            },
        },

        workspace: {
            rootPath: undefined,
            workspaceFolders: [],
            async readFile(filePath: string): Promise<Uint8Array> {
                if (!checkPermission('filesystem:read')) {
                    throw new Error('Missing filesystem:read permission');
                }
                return fs.promises.readFile(filePath);
            },
            async writeFile(filePath: string, content: Uint8Array): Promise<void> {
                if (!checkPermission('filesystem:write')) {
                    throw new Error('Missing filesystem:write permission');
                }
                await fs.promises.writeFile(filePath, content);
            },
            async stat(filePath: string): Promise<FileStat> {
                if (!checkPermission('filesystem:read')) {
                    throw new Error('Missing filesystem:read permission');
                }
                const stats = await fs.promises.stat(filePath);
                return {
                    type: stats.isDirectory() ? 'directory' : stats.isSymbolicLink() ? 'symlink' : 'file',
                    size: stats.size,
                    mtime: stats.mtimeMs,
                    ctime: stats.ctimeMs,
                };
            },
            async readDirectory(dirPath: string): Promise<[string, FileType][]> {
                if (!checkPermission('filesystem:read')) {
                    throw new Error('Missing filesystem:read permission');
                }
                const entries = await fs.promises.readdir(dirPath, { withFileTypes: true });
                return entries.map(entry => [entry.name, entry.isDirectory() ? 'directory' : entry.isSymbolicLink() ? 'symlink' : 'file']);
            },
            createFileSystemWatcher(pattern: string): FileSystemWatcher {
                void pattern;
                // TODO: Implement file watcher
                const listeners = {
                    create: [] as EventCallback<string>[],
                    change: [] as EventCallback<string>[],
                    delete: [] as EventCallback<string>[],
                };
                return {
                    onDidCreate: (listener: EventCallback<string>) => {
                        listeners.create.push(listener);
                        return {
                            dispose: () => {
                                const idx = listeners.create.indexOf(listener);
                                if (idx !== -1) listeners.create.splice(idx, 1);
                            },
                        };
                    },
                    onDidChange: (listener: EventCallback<string>) => {
                        listeners.change.push(listener);
                        return {
                            dispose: () => {
                                const idx = listeners.change.indexOf(listener);
                                if (idx !== -1) listeners.change.splice(idx, 1);
                            },
                        };
                    },
                    onDidDelete: (listener: EventCallback<string>) => {
                        listeners.delete.push(listener);
                        return {
                            dispose: () => {
                                const idx = listeners.delete.indexOf(listener);
                                if (idx !== -1) listeners.delete.splice(idx, 1);
                            },
                        };
                    },
                    dispose: () => {
                        listeners.create = [];
                        listeners.change = [];
                        listeners.delete = [];
                    },
                };
            },
        },

        settings: {
            get<T>(key: string, defaultValue?: T): T | undefined {
                // Plugin's own settings don't require permission
                // settings:read permission is only for accessing app-wide settings
                const settings = getSettings();
                const value = settings[key];
                return (value !== undefined ? value : defaultValue) as T;
            },
            async update(key: string, value: unknown): Promise<void> {
                if (!checkPermission('settings:write')) {
                    throw new Error('Missing settings:write permission');
                }
                const settings = getSettings();
                const oldValue = settings[key];
                settings[key] = value;
                await saveSettings(settings);
                // Notify listeners
                settingsChangeListeners.forEach(listener => {
                    listener({ key, oldValue, newValue: value });
                });
            },
            onDidChange: (listener: EventCallback<SettingsChangeEvent>): Disposable => {
                settingsChangeListeners.push(listener);
                return {
                    dispose: () => {
                        const idx = settingsChangeListeners.indexOf(listener);
                        if (idx !== -1) settingsChangeListeners.splice(idx, 1);
                    },
                };
            },
        },

        i18n: {
            t(key: string, params?: Record<string, unknown>): string {
                void params;
                // TODO: Implement i18n
                return key;
            },
            locale: 'en',
            onDidChangeLocale: (listener: EventCallback<string>): Disposable => {
                localeChangeListeners.push(listener);
                return {
                    dispose: () => {
                        const idx = localeChangeListeners.indexOf(listener);
                        if (idx !== -1) localeChangeListeners.splice(idx, 1);
                    },
                };
            },
        },
    };

    return context;
}
