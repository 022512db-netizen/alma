// Application settings type definitions
export interface AppSettings {
    // General settings
    general: {
        language: 'zh-CN' | 'en-US';
        theme: 'light' | 'dark' | 'system';
        autoStart: boolean;
        minimizeToTray: boolean;
        closeToTray: boolean;
        startMinimized: boolean;
    };

    // Chat settings
    chat: {
        defaultModel: string;
        temperature: number;
        maxTokens: number;
        streamResponse: boolean;
        autoSaveHistory: boolean;
        historyRetentionDays: number;
        showTokenUsage: boolean;
        enableMarkdown: boolean;
        modelUsageHistory: Record<string, number>; // modelId -> last used timestamp
    };

    // UI settings
    ui: {
        fontSize: 'small' | 'medium' | 'large';
        density: 'compact' | 'comfortable' | 'spacious';
        sidebarWidth: number;
        showLineNumbers: boolean;
        wordWrap: boolean;
        showMinimap: boolean;
    };

    // Network settings
    network: {
        proxy: {
            enabled: boolean;
            type: 'http' | 'https' | 'socks5';
            host: string;
            port: number;
            username?: string;
            password?: string;
        };
        timeout: number;
        retryAttempts: number;
        userAgent?: string;
    };

    // Data settings
    data: {
        dataPath: string;
        enableBackup: boolean;
        backupInterval: 'daily' | 'weekly' | 'monthly';
        maxBackups: number;
        enableSync: boolean;
        syncProvider?: 'icloud' | 'dropbox' | 'google-drive';
    };

    // Security settings
    security: {
        encryptApiKeys: boolean;
        requirePassword: boolean;
        sessionTimeout: number; // minutes
        enableLogging: boolean;
        logLevel: 'error' | 'warn' | 'info' | 'debug';
    };

    // Advanced settings
    advanced: {
        enableExperimentalFeatures: boolean;
        debugMode: boolean;
        developerMode: boolean;
        customCss?: string;
        customJs?: string;
    };

    // Keybinding settings
    keybindings: {
        newChatThread: string;
    };
}

// Default settings
export const defaultSettings: AppSettings = {
    general: {
        language: 'zh-CN',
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
        newChatThread: 'Ctrl+N', // Default, will be updated based on platform at runtime
    },
};

// Utility function to get platform-aware default keybindings
export const getPlatformDefaultKeybindings = (platform?: string): AppSettings['keybindings'] => {
    const isMac = platform === 'darwin';
    return {
        newChatThread: isMac ? 'Cmd+N' : 'Ctrl+N',
    };
};

// Re-export the API-based settings manager
export { apiSettingsManager as settingsManager } from './settings-api';
