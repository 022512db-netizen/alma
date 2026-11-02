import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

/** Settings → Remote Access actions on the phones paired with this computer. */
class MobileRelayAPIClient {
    private baseURL: string | null = null;

    private async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, init?: RequestInit): Promise<T> {
        if (!this.baseURL) await this.initialize();
        if (!this.baseURL) throw new Error('API server not available');
        const response = await fetchWithTimeout(`${this.baseURL}${endpoint}`, {
            ...init,
            headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
        });
        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error((error as { error?: string }).error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    /**
     * Unpair a phone: it stops getting notifications, and a current app build
     * is refused on its next request and forgets this computer.
     */
    async removePairedPhone(id: string): Promise<{ revocable: boolean }> {
        return this.request<{ ok: true; revocable: boolean }>(`/api/mobile-relay/phones/${encodeURIComponent(id)}`, { method: 'DELETE' });
    }
}

export const mobileRelayApiClient = new MobileRelayAPIClient();
