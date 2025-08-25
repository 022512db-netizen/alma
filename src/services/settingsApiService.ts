import { AppSettings } from '@/lib/settings';

// Default settings - defined here to avoid circular dependency
const defaultSettings: AppSettings = {
    general: {
        language: 'en-US',
        theme: 'system',
        autoStart: false,
        minimizeToTray: true,
        closeToTray: false,
        startMinimized: false,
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
        modelUsageHistory: {},
    },
    ui: {
        fontSize: 'medium',
        density: 'comfortable',
        sidebarWidth: 256,
        showLineNumbers: false,
        wordWrap: true,
        showMinimap: false,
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
    },
    data: {
        dataPath: '',
        enableBackup: true,
        backupInterval: 'daily',
        maxBackups: 7,
        enableSync: false,
    },
    security: {
        encryptApiKeys: true,
        requirePassword: false,
        sessionTimeout: 60,
        enableLogging: true,
        logLevel: 'info',
    },
    advanced: {
        enableExperimentalFeatures: false,
        debugMode: false,
        developerMode: false,
    },
    keybindings: {
        newChatThread: 'Ctrl+N',
    },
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

    // Load settings from backend
    async loadSettings(): Promise<AppSettings> {
        try {
            await this.ensureInitialized();
            const response = await fetch(`${this.baseURL}/api/settings`);
            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }
            const settings = await response.json();

            // If empty response, return default settings
            if (Object.keys(settings).length === 0) {
                return { ...defaultSettings };
            }

            // Merge with default settings to ensure all fields exist
            return this.deepMerge(defaultSettings, settings);
        } catch (error) {
            console.error('Failed to load settings from API:', error);
            // Return default settings on error
            return { ...defaultSettings };
        }
    }

    // Save settings to backend
    async saveSettings(settings: AppSettings): Promise<AppSettings> {
        try {
            await this.ensureInitialized();
            const response = await fetch(`${this.baseURL}/api/settings`, {
                method: 'PUT',
                headers: {
                    'Content-Type': 'application/json',
                },
                body: JSON.stringify(settings),
            });

            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }

            const savedSettings = await response.json();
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
            const response = await fetch(`${this.baseURL}/api/settings/reset`, {
                method: 'POST',
            });

            if (!response.ok) {
                throw new Error(`HTTP error! status: ${response.status}`);
            }

            // Return default settings after reset
            return { ...defaultSettings };
        } catch (error) {
            console.error('Failed to reset settings via API:', error);
            throw error;
        }
    }

    // Deep merge utility method (same as the original SettingsManager)
    private deepMerge(target: AppSettings, source: Partial<AppSettings>): AppSettings {
        const result = JSON.parse(JSON.stringify(target)) as AppSettings;

        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const merge = (obj1: any, obj2: any): any => {
            for (const key in obj2) {
                if (obj2[key] && typeof obj2[key] === 'object' && !Array.isArray(obj2[key])) {
                    obj1[key] = merge(obj1[key] || {}, obj2[key]);
                } else {
                    obj1[key] = obj2[key];
                }
            }
            return obj1;
        };

        return merge(result, source);
    }
}

// New settings manager class that uses the API
export class APISettingsManager {
    private settings: AppSettings | undefined;
    private listeners: Array<(settings: AppSettings) => void> = [];
    private apiService: SettingsAPIService;

    constructor() {
        this.apiService = new SettingsAPIService();
        this.loadSettings();

        // Initialize settings sync client
        if (typeof window !== 'undefined') {
            import('@/lib/settingsSync').then(({ settingsSyncClient }) => {
                settingsSyncClient.initialize();

                // Listen for settings changes from other windows
                settingsSyncClient.addSettingsListener(message => {
                    if (message.type === 'settings_updated') {
                        this.settings = message.data;
                        this.notifyListeners();
                    }
                });
            });
        }
    }

    // Load settings from API
    async loadSettings(): Promise<AppSettings> {
        this.settings = await this.apiService.loadSettings();
        this.notifyListeners();
        return this.settings!;
    }

    // Save settings to API
    async saveSettings(): Promise<void> {
        try {
            const savedSettings = await this.apiService.saveSettings(await this.getSettings());
            this.settings = savedSettings;
            this.notifyListeners();
        } catch (error) {
            console.error('Failed to save settings:', error);
            throw error;
        }
    }

    // Get current settings
    async getSettings(): Promise<AppSettings> {
        if (!this.settings) {
            return await this.loadSettings();
        }
        return this.settings;
    }

    // Update settings and save
    async updateSettings(updates: Partial<AppSettings>): Promise<void> {
        this.settings = this.deepMerge(await this.getSettings(), updates);
        await this.saveSettings();
    }

    // Reset settings
    async resetSettings(): Promise<void> {
        try {
            this.settings = await this.apiService.resetSettings();
            this.notifyListeners();
        } catch (error) {
            console.error('Failed to reset settings:', error);
            throw error;
        }
    }

    // Export settings
    exportSettings(): string {
        return JSON.stringify(this.settings, null, 2);
    }

    // Import settings
    async importSettings(settingsJson: string): Promise<void> {
        try {
            const importedSettings = JSON.parse(settingsJson);
            // Validate settings structure
            const validatedSettings = this.validateSettings(importedSettings);
            this.settings = validatedSettings;
            await this.saveSettings();
        } catch (error) {
            console.error('Failed to import settings:', error);
            throw new Error('Invalid settings file format');
        }
    }

    // Add settings change listener
    addListener(callback: (settings: AppSettings) => void): () => void {
        this.listeners.push(callback);
        return () => {
            const index = this.listeners.indexOf(callback);
            if (index > -1) {
                this.listeners.splice(index, 1);
            }
        };
    }

    // Notify listeners
    private notifyListeners(): void {
        this.getSettings().then(settings => {
            this.listeners.forEach(callback => {
                try {
                    callback(settings);
                } catch (error) {
                    console.error('Settings listener error:', error);
                }
            });
        });
    }

    // Deep merge utility
    private deepMerge(target: AppSettings, source: Partial<AppSettings>): AppSettings {
        const result = JSON.parse(JSON.stringify(target)) as AppSettings;

        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const merge = (obj1: Record<string, any>, obj2: Record<string, any>): Record<string, any> => {
            for (const key in obj2) {
                if (obj2[key] && typeof obj2[key] === 'object' && !Array.isArray(obj2[key])) {
                    obj1[key] = merge(obj1[key] || {}, obj2[key]);
                } else {
                    obj1[key] = obj2[key];
                }
            }
            return obj1;
        };

        return merge(result, source) as AppSettings;
    }

    // Validate settings format (same as original)
    private validateSettings(settings: unknown): AppSettings {
        if (!settings || typeof settings !== 'object') {
            return { ...defaultSettings };
        }

        const validated = this.deepMerge(defaultSettings, settings as Partial<AppSettings>);

        // Ensure critical fields have correct types
        if (typeof validated.general.language !== 'string') {
            validated.general.language = defaultSettings.general.language;
        }

        if (typeof validated.chat.temperature !== 'number' || validated.chat.temperature < 0 || validated.chat.temperature > 2) {
            validated.chat.temperature = defaultSettings.chat.temperature;
        }

        return validated;
    }
}

export const settingsApiService = new SettingsAPIService();

// Export the new API-based settings manager instance
export const apiSettingsManager = new APISettingsManager();
