/**
 * 线索摘要 / 项目建议 API client. Same base-URL discipline as the other
 * clients (never a hard-coded port — the API server's port auto-increments
 * on conflict).
 */

export interface ThreadBriefConfig {
    enabled: boolean;
    autoTodo: boolean;
    projectSuggestions: boolean;
    minUserTurns: number;
    minNewChars: number;
    cluster: { threads: number; spread: number };
}

export interface ThreadBrief {
    topic: string;
    goal: string;
    objects: string[];
    conclusions: string[];
    followUp: { what: string; quote: string } | null;
}

export interface DraftThread {
    id: string;
    title: string;
    topic: string;
}

export interface ProjectDraft {
    name: string;
    brief: string;
    focus: string;
    threads: DraftThread[];
    conclusions: string[];
    location: string;
    workspaceName?: string;
    revisions?: Array<{ at: string; feedback: string }>;
}

export interface ProjectSuggestion {
    id: string;
    kind: 'create' | 'link';
    workspaceId: string | null;
    threadIds: string[];
    draft: ProjectDraft;
    reason: string;
    status: 'open' | 'dismissed' | 'rejected' | 'accepted';
    createdAt: string;
    updatedAt: string;
}

class ThreadBriefApiClient {
    private baseURL: string | null = null;

    private async request<T>(endpoint: string, options: RequestInit = {}): Promise<T> {
        if (!this.baseURL) {
            const info = await window.apiServer?.getInfo();
            this.baseURL = info?.baseURL ?? `http://localhost:${import.meta.env.VITE_API_PORT || 23001}`;
        }
        const response = await fetch(`${this.baseURL}${endpoint}`, {
            headers: { 'Content-Type': 'application/json' },
            ...options,
        });
        if (!response.ok) {
            const data = (await response.json().catch(() => ({}))) as { error?: string };
            throw new Error(data.error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    getConfig(): Promise<{ config: ThreadBriefConfig; defaults: ThreadBriefConfig; enabledAt: string | null }> {
        return this.request('/api/thread-briefs/config');
    }

    setConfig(config: ThreadBriefConfig): Promise<{ config: ThreadBriefConfig }> {
        return this.request('/api/thread-briefs/config', { method: 'PUT', body: JSON.stringify(config) });
    }

    getBrief(threadId: string): Promise<{ brief: ThreadBrief | null; updatedAt: string | null }> {
        return this.request(`/api/thread-briefs/${threadId}`);
    }

    /** Explicit history backfill — the user picks which old threads to read. */
    backfill(threadIds: string[]): Promise<{ queued: string[]; skipped: Array<{ threadId: string; reason: string }> }> {
        return this.request('/api/thread-briefs/backfill', { method: 'POST', body: JSON.stringify({ threadIds }) });
    }

    listSuggestions(): Promise<{ suggestions: ProjectSuggestion[] }> {
        return this.request('/api/project-suggestions');
    }

    getSuggestion(id: string): Promise<ProjectSuggestion> {
        return this.request(`/api/project-suggestions/${id}`);
    }

    /** The user telling the card what it got wrong, in their own words. */
    revise(id: string, feedback: string): Promise<ProjectSuggestion> {
        return this.request(`/api/project-suggestions/${id}/revise`, { method: 'POST', body: JSON.stringify({ feedback }) });
    }

    dismiss(id: string): Promise<ProjectSuggestion> {
        return this.request(`/api/project-suggestions/${id}/dismiss`, { method: 'POST' });
    }

    accept(
        id: string,
        edits?: { name?: string; location?: string; brief?: string; focus?: string; threadIds?: string[] }
    ): Promise<{ workspaceId: string; linkedThreadIds: string[] }> {
        return this.request(`/api/project-suggestions/${id}/accept`, { method: 'POST', body: JSON.stringify(edits ?? {}) });
    }
}

export const threadBriefApiClient = new ThreadBriefApiClient();
