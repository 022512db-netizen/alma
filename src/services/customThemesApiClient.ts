import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

// Types for custom theme API
export interface CustomThemeBase30 {
    white: string;
    darker_black: string;
    black: string;
    black2: string;
    one_bg: string;
    one_bg2: string;
    one_bg3: string;
    grey: string;
    grey_fg: string;
    grey_fg2: string;
    light_grey: string;
    red: string;
    baby_pink: string;
    pink: string;
    line: string;
    green: string;
    vibrant_green: string;
    nord_blue: string;
    blue: string;
    yellow: string;
    sun: string;
    purple: string;
    dark_purple: string;
    teal: string;
    orange: string;
    cyan: string;
    statusline_bg: string;
    lightbg: string;
    pmenu_bg: string;
    folder_bg: string;
}

export interface CustomThemeBase16 {
    base00?: string;
    base01?: string;
    base02?: string;
    base03?: string;
    base04?: string;
    base05?: string;
    base06?: string;
    base07?: string;
    base08?: string;
    base09?: string;
    base0A?: string;
    base0B?: string;
    base0C?: string;
    base0D?: string;
    base0E?: string;
    base0F?: string;
}

export interface CustomTheme {
    id: string;
    name: string;
    displayName: string;
    type: 'dark' | 'light';
    base30: CustomThemeBase30;
    base16: CustomThemeBase16;
    basedOn: string | null;
    createdAt: string;
    updatedAt: string;
}

export interface CreateCustomThemeInput {
    name: string;
    displayName: string;
    type: 'dark' | 'light';
    base30: CustomThemeBase30;
    base16: CustomThemeBase16;
    basedOn?: string;
}

export interface UpdateCustomThemeInput {
    name?: string;
    displayName?: string;
    type?: 'dark' | 'light';
    base30?: CustomThemeBase30;
    base16?: CustomThemeBase16;
    basedOn?: string | null;
}

class CustomThemesAPIClient {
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

    // Custom Themes CRUD
    async getCustomThemes(): Promise<CustomTheme[]> {
        return this.request<CustomTheme[]>('/api/custom-themes');
    }

    async getCustomTheme(id: string): Promise<CustomTheme> {
        return this.request<CustomTheme>(`/api/custom-themes/${id}`);
    }

    async createCustomTheme(data: CreateCustomThemeInput): Promise<CustomTheme> {
        return this.request<CustomTheme>('/api/custom-themes', {
            method: 'POST',
            body: JSON.stringify(data),
        });
    }

    async updateCustomTheme(id: string, data: UpdateCustomThemeInput): Promise<CustomTheme> {
        return this.request<CustomTheme>(`/api/custom-themes/${id}`, {
            method: 'PUT',
            body: JSON.stringify(data),
        });
    }

    async deleteCustomTheme(id: string): Promise<void> {
        await this.request(`/api/custom-themes/${id}`, {
            method: 'DELETE',
        });
    }
}

export const customThemesApiClient = new CustomThemesAPIClient();
