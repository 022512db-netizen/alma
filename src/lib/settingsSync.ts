import { AppSettings } from '@/types';
import { PluginUpdateInfo } from '@/services/pluginsApiClient';

export interface SettingsUpdatedMessage {
    type: 'settings_updated';
    data: AppSettings;
    timestamp: string;
}

export interface ThemePreviewMessage {
    type: 'theme_preview';
    themeName: string | null;
    timestamp: string;
}

export interface PluginSettingsUpdatedMessage {
    type: 'plugin_settings_updated';
    data: {
        id: string;
        settings: Record<string, unknown>;
    };
}

export interface LabelsUpdatedMessage {
    type: 'labels_updated';
    timestamp: string;
}

export interface PluginUpdatesAvailableMessage {
    type: 'plugin_updates_available';
    data: PluginUpdateInfo[];
}

export type SettingsBroadcastMessage =
    | SettingsUpdatedMessage
    | ThemePreviewMessage
    | PluginSettingsUpdatedMessage
    | LabelsUpdatedMessage
    | PluginUpdatesAvailableMessage;

class SettingsSyncClient {
    private baseURL: string | null = null;
    private settingsSyncWs: WebSocket | null = null;
    private settingsListeners = new Set<(message: SettingsBroadcastMessage) => void>();
    private reconnectTimeout: NodeJS.Timeout | null = null;
    private isConnecting = false;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;

            if (this.baseURL) {
                this.connectSettingsSync();
            }
        }
    }

    private connectSettingsSync() {
        if (!this.baseURL) return;

        // Prevent duplicate connections
        if (this.isConnecting || (this.settingsSyncWs && this.settingsSyncWs.readyState === WebSocket.OPEN)) {
            return;
        }

        this.isConnecting = true;

        const wsURL = this.baseURL.replace('http://', 'ws://').replace('https://', 'wss://');
        this.settingsSyncWs = new WebSocket(`${wsURL}/ws/settings`);

        this.settingsSyncWs.onopen = () => {
            this.isConnecting = false;
            console.log('Settings sync WebSocket connected');
            // Clear any pending reconnection
            if (this.reconnectTimeout) {
                clearTimeout(this.reconnectTimeout);
                this.reconnectTimeout = null;
            }
        };

        this.settingsSyncWs.onmessage = event => {
            try {
                const message = JSON.parse(event.data) as SettingsBroadcastMessage;
                this.handleSettingsSyncMessage(message);
            } catch (error) {
                console.error('Settings sync message error:', error);
            }
        };

        this.settingsSyncWs.onclose = () => {
            this.isConnecting = false;
            console.log('Settings sync WebSocket disconnected');
            // Attempt to reconnect after 3 seconds
            this.scheduleReconnect();
        };

        this.settingsSyncWs.onerror = error => {
            this.isConnecting = false;
            console.error('Settings sync WebSocket error:', error);
        };
    }

    private scheduleReconnect() {
        if (this.reconnectTimeout) return;

        this.reconnectTimeout = setTimeout(() => {
            console.log('Attempting to reconnect settings sync WebSocket...');
            this.connectSettingsSync();
        }, 3000);
    }

    private handleSettingsSyncMessage(message: SettingsBroadcastMessage) {
        // Notify settings listeners about changes
        this.settingsListeners.forEach(listener => {
            try {
                listener(message);
            } catch (error) {
                console.error('Settings listener error:', error);
            }
        });
    }

    // Event listeners for settings changes
    addSettingsListener(callback: (message: SettingsBroadcastMessage) => void): () => void {
        this.settingsListeners.add(callback);
        return () => {
            this.settingsListeners.delete(callback);
        };
    }

    // Send theme preview to other windows
    sendThemePreview(themeName: string | null): void {
        if (!this.settingsSyncWs || this.settingsSyncWs.readyState !== WebSocket.OPEN) {
            return;
        }

        const message: ThemePreviewMessage = {
            type: 'theme_preview',
            themeName,
            timestamp: new Date().toISOString(),
        };

        this.settingsSyncWs.send(JSON.stringify(message));
    }

    // Cleanup
    disconnect() {
        // Close settings sync WebSocket
        if (this.settingsSyncWs) {
            this.settingsSyncWs.close();
            this.settingsSyncWs = null;
        }

        // Clear reconnection timeout
        if (this.reconnectTimeout) {
            clearTimeout(this.reconnectTimeout);
            this.reconnectTimeout = null;
        }

        // Clear listeners
        this.settingsListeners.clear();
    }
}

export const settingsSyncClient = new SettingsSyncClient();
