import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';

/** A person record: `~/.config/alma/people/<name>.md` with its frontmatter. */
export interface PersonRecord {
    name: string;
    content: string;
    frontmatter: Record<string, string>;
    hasAvatar: boolean;
}

class PeopleAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, init?: RequestInit, timeoutMs?: number): Promise<T> {
        if (!this.baseURL) await this.initialize();
        if (!this.baseURL) throw new Error('API server not available');
        const response = await fetchWithTimeout(
            `${this.baseURL}${endpoint}`,
            { ...init, headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) } },
            timeoutMs
        );
        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    list(): Promise<PersonRecord[]> {
        return this.request('/api/people');
    }

    /** Turn a team member into a local person record (kept if one of that name already exists). */
    fromTeamMember(memberId: string): Promise<{ person: PersonRecord; created: boolean }> {
        // The avatar fetch behind this can take a moment.
        return this.request('/api/people/from-team', { method: 'POST', body: JSON.stringify({ memberId }) }, 15_000);
    }
}

export const peopleApiClient = new PeopleAPIClient();
