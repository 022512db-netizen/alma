import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

// Plugin types (matching electron/plugins/types.ts)
export type PluginType = 'tool' | 'ui' | 'theme' | 'provider' | 'transform' | 'integration' | 'composite';
export type PluginSource = 'local' | 'global' | 'npm' | 'url' | 'marketplace';
export type PluginStatus = 'installed' | 'enabled' | 'disabled' | 'error' | 'updating';
export type PermissionStatus = 'granted' | 'denied' | 'pending';

export interface PluginAuthor {
    name: string;
    email?: string;
    url?: string;
}

export interface PluginPermissionRecord {
    pluginId: string;
    permission: string;
    status: PermissionStatus;
    grantedAt?: string;
}

export interface ConfigurationProperty {
    type: 'string' | 'number' | 'boolean' | 'array' | 'object';
    default?: unknown;
    description?: string;
    enum?: string[];
    minimum?: number;
    maximum?: number;
}

export interface ConfigurationSchema {
    title: string;
    properties: Record<string, ConfigurationProperty>;
}

export interface PluginContributes {
    tools?: Array<{ id: string; name: string; description: string }>;
    themes?: Array<{ id: string; label: string; type: 'dark' | 'light' }>;
    providers?: Array<{ id: string; name: string; icon?: string }>;
    configuration?: ConfigurationSchema;
    // Other contribution types can be added as needed
}

export interface PluginManifest {
    id: string;
    name: string;
    version: string;
    description: string;
    author: string | PluginAuthor;
    main: string;
    icon?: string;
    homepage?: string;
    repository?: string;
    license?: string;
    keywords?: string[];
    engines: {
        alma: string;
        node?: string;
    };
    type: PluginType | PluginType[];
    permissions?: string[];
    contributes?: PluginContributes;
    dependencies?: Record<string, string>;
    activationEvents?: string[];
}

export interface PluginInfo {
    id: string;
    name: string;
    version: string;
    description: string;
    author: string | PluginAuthor;
    icon?: string;
    type: PluginType | PluginType[];
    source: PluginSource;
    sourcePath: string;
    installUrl?: string;
    manifest: PluginManifest;
    status: PluginStatus;
    enabled: boolean;
    permissions: PluginPermissionRecord[];
    settings: Record<string, unknown>;
    installedAt: string;
    updatedAt: string;
    error?: string;
}

export interface PluginUpdateInfo {
    pluginId: string;
    currentVersion: string;
    latestVersion: string;
    updateSource: string;
}

export interface InstallPluginInput {
    sourcePath: string;
    source?: PluginSource;
}

export interface UpdatePermissionInput {
    permission: string;
    status: 'granted' | 'denied';
}

export interface PluginsPathResponse {
    globalPath: string;
}

export interface PluginsRefreshResponse {
    plugins: PluginInfo[];
}

export interface PluginUpdatesResponse {
    updates: PluginUpdateInfo[];
}

class PluginsAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        if (!this.baseURL) {
            await this.initialize();
        }

        if (!this.baseURL) {
            throw new Error('API server not available');
        }

        const url = `${this.baseURL}${endpoint}`;
        const response = await fetchWithTimeout(url, {
            headers: {
                'Content-Type': 'application/json',
                ...options.headers,
            },
            ...options,
        });

        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }

        const contentType = response.headers.get('content-type');
        if (response.status === 204 || !contentType?.includes('application/json')) {
            return null as T;
        }

        return response.json();
    }

    // Plugin CRUD
    async getPlugins(): Promise<PluginInfo[]> {
        return this.request<PluginInfo[]>('/api/plugins');
    }

    async getPlugin(id: string): Promise<PluginInfo> {
        return this.request<PluginInfo>(`/api/plugins/${encodeURIComponent(id)}`);
    }

    async installPlugin(data: InstallPluginInput): Promise<PluginInfo> {
        return this.request<PluginInfo>('/api/plugins', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async uninstallPlugin(id: string): Promise<void> {
        await this.request(`/api/plugins/${encodeURIComponent(id)}`, {
            method: 'DELETE',
        });
    }

    async enablePlugin(id: string): Promise<PluginInfo> {
        return this.request<PluginInfo>(`/api/plugins/${encodeURIComponent(id)}/enable`, {
            method: 'POST',
        });
    }

    async disablePlugin(id: string): Promise<PluginInfo> {
        return this.request<PluginInfo>(`/api/plugins/${encodeURIComponent(id)}/disable`, {
            method: 'POST',
        });
    }

    // Plugin settings
    async getPluginSettings(id: string): Promise<Record<string, unknown>> {
        return this.request<Record<string, unknown>>(`/api/plugins/${encodeURIComponent(id)}/settings`);
    }

    async updatePluginSettings(id: string, settings: Record<string, unknown>): Promise<Record<string, unknown>> {
        return this.request<Record<string, unknown>>(`/api/plugins/${encodeURIComponent(id)}/settings`, {
            method: 'PUT',
            body: JSON.stringify(settings),
        });
    }

    // Plugin permissions
    async getPluginPermissions(id: string): Promise<PluginPermissionRecord[]> {
        return this.request<PluginPermissionRecord[]>(`/api/plugins/${encodeURIComponent(id)}/permissions`);
    }

    async updatePluginPermission(id: string, data: UpdatePermissionInput): Promise<PluginPermissionRecord[]> {
        return this.request<PluginPermissionRecord[]>(`/api/plugins/${encodeURIComponent(id)}/permissions`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    // Refresh and paths
    async refreshPlugins(): Promise<PluginInfo[]> {
        const response = await this.request<PluginsRefreshResponse>('/api/plugins/refresh', {
            method: 'POST',
        });
        return response.plugins;
    }

    async getPluginsPath(): Promise<string> {
        const response = await this.request<PluginsPathResponse>('/api/plugins-path');
        return response.globalPath;
    }

    // Plugin updates
    async checkForUpdates(): Promise<PluginUpdateInfo[]> {
        const response = await this.request<PluginUpdatesResponse>('/api/plugins/updates');
        return response.updates;
    }

    // Last known updates snapshot — no network fetch to plugin registries,
    // safe to call from every window on mount
    async getKnownUpdates(): Promise<PluginUpdateInfo[]> {
        const response = await this.request<PluginUpdatesResponse>('/api/plugins/updates/known');
        return response.updates;
    }

    async updatePlugin(id: string): Promise<PluginInfo> {
        return this.request<PluginInfo>(`/api/plugins/${encodeURIComponent(id)}/update`, {
            method: 'POST',
        });
    }
}

export const pluginsApiClient = new PluginsAPIClient();
