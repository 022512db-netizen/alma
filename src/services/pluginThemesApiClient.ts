import { fetchWithTimeout } from './fetchWithTimeout';

/**
 * Plugin Themes API Client
 *
 * Provides access to plugin-provided themes.
 */

export interface PluginThemeInfo {
    id: string;
    pluginId: string;
    name: string;
    displayName: string;
    type: 'dark' | 'light';
    description?: string;
    author?: string;
    previewColors: string[];
}

export interface PluginThemeColors {
    background: string;
    foreground: string;
    card: string;
    cardForeground: string;
    popover: string;
    popoverForeground: string;
    primary: string;
    primaryForeground: string;
    secondary: string;
    secondaryForeground: string;
    muted: string;
    mutedForeground: string;
    accent: string;
    accentForeground: string;
    destructive: string;
    destructiveForeground: string;
    border: string;
    input: string;
    ring: string;
    // Optional colors
    chart1?: string;
    chart2?: string;
    chart3?: string;
    chart4?: string;
    chart5?: string;
    sidebar?: string;
    sidebarForeground?: string;
    sidebarPrimary?: string;
    sidebarPrimaryForeground?: string;
    sidebarAccent?: string;
    sidebarAccentForeground?: string;
    sidebarBorder?: string;
    sidebarRing?: string;
    chatUserBg?: string;
    chatUserForeground?: string;
    syntaxBg?: string;
    syntaxFg?: string;
    syntaxComment?: string;
    syntaxVariable?: string;
    syntaxConstant?: string;
    syntaxString?: string;
    syntaxRegex?: string;
    syntaxFunction?: string;
    syntaxKeyword?: string;
    syntaxClass?: string;
    syntaxTag?: string;
    syntaxAttribute?: string;
    syntaxSelection?: string;
}

export interface PluginTheme extends PluginThemeInfo {
    colors: PluginThemeColors;
}

export interface PluginThemesResponse {
    themes: PluginThemeInfo[];
    darkThemes: PluginThemeInfo[];
    lightThemes: PluginThemeInfo[];
    currentThemeId: string | null;
}

class PluginThemesApiClient {
    private baseURL: string | null = null;

    private async ensureInitialized(): Promise<void> {
        if (!this.baseURL && typeof window !== 'undefined' && window.apiServer) {
            const info = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        await this.ensureInitialized();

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
            const errorData = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(errorData.error || `HTTP ${response.status}`);
        }

        if (response.status === 204) {
            return null as T;
        }

        return response.json();
    }

    /**
     * Get all plugin themes
     */
    async getThemes(): Promise<PluginThemesResponse> {
        return this.request<PluginThemesResponse>('/api/plugin-themes');
    }

    /**
     * Get a specific theme by ID
     */
    async getTheme(id: string): Promise<PluginTheme> {
        return this.request<PluginTheme>(`/api/plugin-themes/${encodeURIComponent(id)}`);
    }

    /**
     * Apply a plugin theme
     */
    async applyTheme(id: string): Promise<{ success: boolean; themeId: string }> {
        return this.request<{ success: boolean; themeId: string }>(`/api/plugin-themes/${encodeURIComponent(id)}/apply`, {
            method: 'POST',
        });
    }

    /**
     * Clear the current plugin theme
     */
    async clearTheme(): Promise<{ success: boolean }> {
        return this.request<{ success: boolean }>('/api/plugin-themes/clear', {
            method: 'POST',
        });
    }
}

export const pluginThemesApiClient = new PluginThemesApiClient();
