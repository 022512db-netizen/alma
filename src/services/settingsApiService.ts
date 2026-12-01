import { AppSettings } from '@/types';
import { createDefaultManagedAgentsSettings, normalizeManagedAgentsSettings } from '@/lib/managedAgents';
import { UI_FONT_SIZE_DEFAULT, UI_DENSITY_DEFAULT, UI_SIDEBAR_WIDTH_DEFAULT, clampUIFontSize } from '@/lib/ui-appearance-defaults';
import { AUTO_COMPACT_DEFAULTS } from '@/lib/autoCompactDefaults';
import { fetchWithTimeout } from './fetchWithTimeout';

export interface FeishuConnectState {
    phase: 'idle' | 'installing' | 'pending_scan' | 'finalizing' | 'connected' | 'error';
    brand: 'feishu' | 'lark';
    verificationUrl: string | null;
    qrDataUrl: string | null;
    /** 'app' = registering the app (chat); 'user' = granting Drive/docs scopes. */
    scanPurpose?: 'app' | 'user';
    error: string | null;
    configured: boolean;
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    appInfo: any | null;
    cliVersion: string | null;
    cliPath: string | null;
}

export interface ProxyTestResult {
    ok: boolean;
    status?: number;
    latencyMs?: number;
    ip?: string;
    countryCode?: string;
    countryFlag?: string;
    error?: string;
}

// The app language a fresh install starts in: the system's, when Alma has it
// (zh / ja), else English. A hard-coded 'en' default overrode i18next's own
// detection on first launch, so a Chinese Mac opened in English (X report).
export function systemDefaultLanguage(languages?: readonly string[]): 'en' | 'zh' | 'ja' {
    const list = languages ?? (typeof navigator !== 'undefined' ? (navigator.languages?.length ? navigator.languages : [navigator.language]) : []);
    for (const raw of list) {
        const lng = (raw ?? '').toLowerCase();
        if (lng.startsWith('zh')) return 'zh';
        if (lng.startsWith('ja')) return 'ja';
        if (lng.startsWith('en')) return 'en';
    }
    return 'en';
}

// Default settings - defined here to avoid circular dependency
const defaultSettings: AppSettings = {
    general: {
        language: systemDefaultLanguage(),
        theme: 'system',
        autoStart: false,
        minimizeToTray: false,
        closeToTray: false,
        startMinimized: false,
        hideDockIcon: false,
        hideTrayIcon: false,
        quickChatHideOnBlur: false,
        quickChatInjectScreenContext: true,
        quickChatClickThroughDefault: false,
        appIcon: 'default',
        analyticsEnabled: true,
    },
    chat: {
        defaultModel: '',
        temperature: 0.7,
        maxTokens: 2048,
        streamResponse: true,
        autoSaveHistory: true,
        historyRetentionDays: 30,
        showTokenUsage: true,
        enableMarkdown: true,
        singleDollarTextMath: false,
        infographicEnabled: true,
        autoCollapseReasoning: false,
        modelUsageHistory: {},
        defaultToolSelection: 'auto',
        defaultSkillSelection: 'auto',
        coderAgentProviderId: '__auto__',
        soundEffects: {
            enabled: false,
            volume: 1.0,
            synthPreset: 'classic',
        },
        autoCompact: { ...AUTO_COMPACT_DEFAULTS },
        autoSuggestions: {
            enabled: true,
        },
    },
    ui: {
        fontFamily: undefined,
        fontSize: UI_FONT_SIZE_DEFAULT,
        density: UI_DENSITY_DEFAULT,
        sidebarWidth: UI_SIDEBAR_WIDTH_DEFAULT,
        showLineNumbers: false,
        wordWrap: true,
        showMinimap: false,
        useSystemCaret: false,
        sidebarMode: 'simple',
        gtdSidebarSections: {
            favorites: false,
            inbox: false,
            todo: false,
            in_progress: false,
            done: false,
            archived: false,
            labels: {},
        },
        projectSidebarSections: {},
        projectSidebarOrder: [],
        toolCardDefaultExpand: 'auto',
        haptics: {
            enabled: true,
            style: 'edc',
            strength: 'strong',
        },
    },
    network: {
        proxy: {
            enabled: false,
            type: 'http',
            host: '',
            port: 8080,
        },
        timeout: 30000,
        retryAttempts: 3,
        llmTimeout: 300000,
        streamIdleTimeout: 0,
        requestLog: false,
        preferIpv4: false,
    },
    data: {
        dataPath: '',
        enableBackup: true,
        backupInterval: 'daily',
        maxBackups: 7,
        enableSync: false,
    },
    tools: {
        hashlineEdit: false,
    },
    security: {
        encryptApiKeys: true,
        requirePassword: false,
        sessionTimeout: 60,
        enableLogging: true,
        logLevel: 'info',
        autoApproveToolRequests: true,
    },
    advanced: {
        enableExperimentalFeatures: false,
        debugMode: false,
        developerMode: false,
    },
    keybindings: {
        newChatThread: 'Ctrl+N',
        quickChat: 'Ctrl+Shift+Space',
        searchThreads: 'Ctrl+F',
        sendMessage: 'Enter',
        openSettings: 'Ctrl+,',
        toggleSidebar: 'Ctrl+B',
        toggleWhisper: 'Ctrl+Shift+V',
        nextThread: 'Ctrl+Tab',
        previousThread: 'Ctrl+Shift+Tab',
        goBack: 'Ctrl+[',
        goForward: 'Ctrl+]',
    },
    memory: {
        enabled: true,
        autoSummarize: true,
        autoRetrieve: true,
        maxRetrievedMemories: 5,
        similarityThreshold: 0.1,
    },
    skillExtraction: {
        enabled: true,
        minToolCalls: 5,
    },
    toolModel: {},
    visionModel: {},
    onboarding: {
        dismissed: false,
    },
    whisper: {
        enabled: false,
        model: 'base',
        language: 'auto',
    },
    tts: {
        provider: 'elevenlabs',
        apiKey: '',
        voiceId: '',
        autoReadReplies: false,
        readNotifications: false,
    },
    telegram: {
        enabled: false,
        botToken: '',
        allowedUserIds: [],
    },
    mobileRelay: {
        enabled: false,
        serverUrl: '',
        connectCode: '',
        e2eEncryption: true,
    },
    remoteLaunch: {
        openOnLaunch: 'lastRemote',
        clientOnly: false,
    },
    team: {
        host: {
            enabled: false,
            port: 23111,
            name: '',
        },
    },
    webSearch: {
        engine: 'google',
    },
    imageGen: {
        model: '',
        aspectRatio: 'auto',
    },
    terminal: {
        fontFamily: 'Menlo, Monaco, "Courier New", monospace',
        fontSize: 13,
        persistTerminals: true,
        cursorBlink: true,
    },
    themeConfig: {
        darkTheme: null,
        lightTheme: null,
        pluginThemeId: null,
        nvchad: {
            enabled: false,
            configPath: null,
            autoSync: false,
        },
    },
    agents: createDefaultManagedAgentsSettings(),
};

export class SettingsAPIService {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async ensureInitialized(): Promise<void> {
        if (!this.baseURL) {
            await this.initialize();
        }
        if (!this.baseURL) {
            throw new Error('API server not available');
        }
    }

    // Load settings from backend. Retries transient transport failures so the
    // renderer can't race a slow-to-listen API server and silently fall back
    // to defaults — which used to make the app re-play onboarding and hide
    // the sidebar for returning users (see PersistentSidebar + RevealContext).
    // We only return defaults on the *positive* signal that the DB has no
    // saved settings (HTTP 200 with `{}`). Network/HTTP failures throw so the
    // caller can decide what to do (App.tsx treats throw as "returning user").
    async loadSettings(): Promise<AppSettings> {
        const MAX_ATTEMPTS = 5;
        const RETRY_DELAY_MS = 200;

        let lastError: unknown;
        for (let attempt = 0; attempt < MAX_ATTEMPTS; attempt++) {
            try {
                await this.ensureInitialized();
                const response = await fetchWithTimeout(`${this.baseURL}/api/settings`);
                if (!response.ok) {
                    throw new Error(`HTTP error! status: ${response.status}`);
                }
                const settings = await response.json();

                // Empty body is the server's "no row in app_settings" signal —
                // a genuine first launch, not a transient failure. Safe to
                // hand back defaults (with onboarding.dismissed=false).
                if (Object.keys(settings).length === 0) {
                    return this.migrateFromLocalStorage({ ...defaultSettings });
                }

                // Merge with defaults + normalize every field to its canonical type.
                const mergedSettings = this.applyDefaultsAndNormalize(settings);
                return this.migrateFromLocalStorage(mergedSettings);
            } catch (error) {
                lastError = error;
                if (attempt < MAX_ATTEMPTS - 1) {
                    await new Promise(resolve => setTimeout(resolve, RETRY_DELAY_MS));
                }
            }
        }

        console.error('Failed to load settings from API after retries:', lastError);
        throw lastError instanceof Error ? lastError : new Error('Failed to load settings');
    }

    async testTelegram(
        botToken: string,
        chatId?: string,
        autoDiscover?: boolean
    ): Promise<{ ok: boolean; bot?: { username: string; first_name: string }; messageSent?: boolean; sendError?: string; error?: string }> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/settings/test-telegram`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ botToken, chatId, autoDiscover }),
        });
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return await response.json();
    }

    /** Font families installed on this computer. */
    async getSystemFonts(): Promise<string[]> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/system/fonts`);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        const data = await response.json();
        return Array.isArray(data?.fonts) ? data.fonts.filter((f: unknown): f is string => typeof f === 'string') : [];
    }

    async detectTelegramUsers(botToken: string): Promise<{ ok: boolean; users?: Array<{ id: string; firstName: string; username?: string }>; error?: string }> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/settings/detect-telegram-users`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ botToken }),
        });
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return await response.json();
    }

    async getFeishuStatus(brand: 'feishu' | 'lark' = 'feishu'): Promise<{
        running: boolean;
        startedAt: number | null;
        lastEventTime: number | null;
        logFile: string;
        bridgeLogFile: string;
    }> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/feishu/status?brand=${brand}`);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return await response.json();
    }

    async getFeishuConnectState(brand: 'feishu' | 'lark' = 'feishu'): Promise<FeishuConnectState> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/feishu/connect/state?brand=${brand}`);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return await response.json();
    }

    async startFeishuConnect(brand: 'feishu' | 'lark'): Promise<FeishuConnectState> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/feishu/connect/start`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ brand }),
        });
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return await response.json();
    }

    async cancelFeishuConnect(brand: 'feishu' | 'lark' = 'feishu'): Promise<void> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/feishu/connect/cancel`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ brand }),
        });
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
    }

    async disconnectFeishu(brand: 'feishu' | 'lark' = 'feishu'): Promise<void> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/feishu/disconnect`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ brand }),
        });
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
    }

    async getWeixinStatus(): Promise<{
        running: boolean;
        loggedIn: boolean;
        startedAt: number | null;
        lastEventTime: number | null;
        logFile: string;
        bridgeLogFile: string;
    }> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/weixin/status`);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return await response.json();
    }

    async getWeixinQRCode(): Promise<{
        qrcode: string | null;
        expired: boolean;
        loggedIn: boolean;
    }> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/weixin/qrcode`);
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return await response.json();
    }

    async logoutWeixin(): Promise<void> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/weixin/logout`, { method: 'POST' });
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
    }

    async testProxy(proxy: AppSettings['network']['proxy']): Promise<ProxyTestResult> {
        await this.ensureInitialized();
        const response = await fetchWithTimeout(`${this.baseURL}/api/settings/test-proxy`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify({ proxy }),
        });
        if (!response.ok) {
            throw new Error(`HTTP error! status: ${response.status}`);
        }
        return (await response.json()) as ProxyTestResult;
    }

    // Save settings to backend
    async saveSettings(settings: AppSettings): Promise<AppSettings> {
        try {
            await this.ensureInitialized();
            const payload = JSON.parse(JSON.stringify(settings)) as AppSettings;
            this.normalizeUIFontSize(payload);
            payload.agents = normalizeManagedAgentsSettings(payload.agents);
            const response = await fetchWithTimeout(`${this.baseURL}/api/settings`, {
                method: 'PUT',
                headers: {
                    'Content-Type': 'application/json',
                },
                body: JSON.stringify(payload),
            });

            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }

            const savedSettings = (await response.json()) as AppSettings;
            this.normalizeUIFontSize(savedSettings);
            savedSettings.agents = normalizeManagedAgentsSettings(savedSettings.agents);
            return savedSettings;
        } catch (error) {
            console.error('Failed to save settings to API:', error);
            throw error;
        }
    }

    // Reset settings (delete from backend)
    async resetSettings(): Promise<AppSettings> {
        try {
            await this.ensureInitialized();
            const response = await fetchWithTimeout(`${this.baseURL}/api/settings/reset`, {
                method: 'POST',
            });

            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }

            // Return default settings after reset
            return { ...defaultSettings, agents: createDefaultManagedAgentsSettings() };
        } catch (error) {
            console.error('Failed to reset settings via API:', error);
            throw error;
        }
    }

    // Deep merge utility method (same as the original SettingsManager)
    /**
     * Apply default settings + normalize the result so every field has its
     * canonical type. This is the single entry point that ALL settings must pass
     * through before reaching the UI — both the GET load path and the WebSocket
     * `settings_updated` broadcast path (which previously bypassed normalization
     * entirely and could deliver corrupted values straight into the renderer,
     * e.g. an object where a number was expected → React error #31 "Objects are
     * not valid as a React child", crashing a settings tab).
     */
    applyDefaultsAndNormalize(rawSettings: Partial<AppSettings>): AppSettings {
        const merged = this.deepMerge(defaultSettings, rawSettings ?? {});
        this.normalizeUIFontSize(merged);
        merged.agents = normalizeManagedAgentsSettings(merged.agents);
        // Sanitize deprecated sound presets to supported ones
        const preset = merged.chat?.soundEffects?.synthPreset;
        const allowedPresets = ['classic', 'ethereal', 'digital', 'retro', 'off'];
        if (!allowedPresets.includes(preset)) {
            merged.chat.soundEffects.synthPreset = 'classic';
        }
        return merged;
    }

    private deepMerge(target: AppSettings, source: Partial<AppSettings>): AppSettings {
        const result = JSON.parse(JSON.stringify(target)) as AppSettings;

        const isPlainObject = (v: unknown): v is Record<string, unknown> => v !== null && typeof v === 'object' && !Array.isArray(v);

        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const merge = (obj1: any, obj2: any): any => {
            for (const key in obj2) {
                const sv = obj2[key];
                const tv = obj1[key];
                if (isPlainObject(sv)) {
                    if (isPlainObject(tv)) {
                        // Both are objects — deep-merge.
                        obj1[key] = merge(tv, sv);
                    } else if (tv === undefined || tv === null) {
                        // No canonical type from defaults — accept the stored object (deep clone).
                        obj1[key] = merge({}, sv);
                    }
                    // else: default is a primitive but the stored value is an object —
                    // corrupted data. Keep the canonical default. This avoids both
                    // (a) a TypeError from assigning properties onto a primitive during
                    // merge, and (b) an object reaching the UI as a React child (#31).
                } else if (isPlainObject(tv) && sv !== undefined && sv !== null) {
                    // Default is an object but the stored value is a non-null primitive/array —
                    // corrupted data (older builds / bad imports). Keep the default object so
                    // downstream code that expects an object (e.g. soundEffects.synthPreset)
                    // doesn't crash.
                } else {
                    obj1[key] = sv;
                }
            }
            return obj1;
        };

        return merge(result, source);
    }

    private normalizeUIFontSize(settings: AppSettings): void {
        if (!settings.ui) {
            settings.ui = { ...defaultSettings.ui };
            return;
        }

        const legacyMap: Record<string, number> = {
            small: 12,
            medium: 14,
            large: 16,
        };

        const rawFontSize = settings.ui.fontSize;

        if (typeof rawFontSize === 'number' && Number.isFinite(rawFontSize)) {
            settings.ui.fontSize = this.clampFontSize(rawFontSize);
            return;
        }

        if (typeof rawFontSize === 'string') {
            const mappedSize = legacyMap[rawFontSize];
            settings.ui.fontSize = mappedSize ?? defaultSettings.ui.fontSize;
            return;
        }

        settings.ui.fontSize = defaultSettings.ui.fontSize;
    }

    private clampFontSize(value: number): number {
        return clampUIFontSize(value);
    }

    // Migrate sound settings from localStorage to AppSettings
    private migrateFromLocalStorage(settings: AppSettings): AppSettings {
        try {
            const storedConfig = localStorage.getItem('typing-sound-config');
            if (storedConfig) {
                const soundConfig = JSON.parse(storedConfig);

                // Migrate old localStorage sound config to new synth-based settings
                // Old style values are mapped to new presets
                const styleToPresetMap: Record<string, string> = {
                    animalese: 'classic',
                    soft: 'ethereal',
                };
                const migratedPreset = styleToPresetMap[soundConfig.style] || 'classic';

                settings.chat.soundEffects = {
                    enabled: soundConfig.enabled ?? defaultSettings.chat.soundEffects.enabled,
                    volume: soundConfig.volume ?? defaultSettings.chat.soundEffects.volume,
                    synthPreset: migratedPreset as 'classic' | 'ethereal' | 'digital' | 'retro' | 'off',
                };

                // Remove old localStorage entry
                localStorage.removeItem('typing-sound-config');

                console.log('Migrated sound effects settings from localStorage to AppSettings');
            }
        } catch (error) {
            console.warn('Failed to migrate sound settings from localStorage:', error);
        }

        return settings;
    }
}

export const settingsApiService = new SettingsAPIService();
